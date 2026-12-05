// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agentreleasebinding

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	utilyaml "k8s.io/apimachinery/pkg/util/yaml"
	"sigs.k8s.io/yaml"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/agentrelease"
	componentpipeline "github.com/openchoreo/openchoreo/internal/pipeline/component"
	pipelinecontext "github.com/openchoreo/openchoreo/internal/pipeline/component/context"
)

// The conformance test renders the Agents of the AgentType design through this
// controller's render path and compares the objects with the ones that the design's
// prototype rendered (rendered-release/ of the phase-4 folder). The prototype ran
// OpenChoreo's component pipeline with a patch that merged an agent context, and
// played the controllers itself. This test replaces the prototype's harness with
// the real release builder, metadata, context builder and render input.
//
// It needs the phase-4 folder, so it runs only when AGENT_DESIGN_DIR points at it.
// Dependency resolution needs a cluster, so the resolved dependencies are read from
// the context that the prototype wrote, decoded strictly into this controller's types.

const (
	designNamespace   = "acme"
	designEnvironment = "development"
	designEnvUID      = "33333333-cccc-4ccc-8ccc-333333333333"
	designDataPlaneID = "44444444-dddd-4ddd-8ddd-444444444444"
)

type conformanceRun struct {
	group     string // folder in rendered-release/
	agentFile string
	agentName string
	typeFile  string
	typeName  string
	kagent    bool // the workload is the one the prototype used for kagent
}

var conformanceRuns = []conformanceRun{
	{group: "agent-service", agentFile: "02-agent-support-triage.yaml", agentName: "support-triage",
		typeFile: "01-clusteragenttype-agent-service.yaml", typeName: "agent-service"},
	{group: "agent-service-spiffe", agentFile: "02-agent-support-triage.yaml", agentName: "support-triage",
		typeFile: "06-clusteragenttype-agent-spiffe.yaml", typeName: "agent-service-spiffe"},
	{group: "agent-kagent", agentFile: "02-agent-support-triage.yaml", agentName: "support-triage",
		typeFile: "04-clusteragenttype-agent-kagent.yaml", typeName: "agent-kagent", kagent: true},
	{group: "agent-sandbox", agentFile: "08-agent-revenue-analyst.yaml", agentName: "revenue-analyst",
		typeFile: "07-clusteragenttype-agent-sandbox.yaml", typeName: "agent-sandbox"},
}

// clusterValues are the values of the cluster that the prototype rendered for.
type clusterValues struct {
	ServiceAccountIssuer string                        `json:"serviceAccountIssuer"`
	Images               map[string]string             `json:"images"`
	KagentWorkload       *openchoreov1alpha1.Container `json:"kagentWorkload"`
}

func TestDesignConformance(t *testing.T) {
	dir := os.Getenv("AGENT_DESIGN_DIR")
	if dir == "" {
		t.Skip("set AGENT_DESIGN_DIR to the phase-4 folder of the agent design")
	}
	out := filepath.Join(dir, "rendered-release")
	var cluster clusterValues
	readJSON(t, filepath.Join(out, "cluster", "cluster.json"), &cluster)

	traits := map[string]openchoreov1alpha1.ClusterTraitSpec{}
	for _, f := range []string{
		filepath.Join(dir, "03-callee-side.yaml"),
		filepath.Join(dir, "06-clusteragenttype-agent-spiffe.yaml"),
		filepath.Join(out, "render", "inputs", "stand-in-traits.yaml"),
	} {
		for _, doc := range docsOfKind(t, f, "ClusterTrait") {
			ct := &openchoreov1alpha1.ClusterTrait{}
			require.NoError(t, yaml.UnmarshalStrict(doc, ct), f)
			traits[ct.Name] = ct.Spec
		}
	}

	for _, run := range conformanceRuns {
		t.Run(run.group, func(t *testing.T) {
			conformance(t, dir, out, run, cluster, traits)
		})
	}
}

func conformance(t *testing.T, dir, out string, run conformanceRun, cluster clusterValues,
	traits map[string]openchoreov1alpha1.ClusterTraitSpec) {
	prototypeObjects := readObjects(t, filepath.Join(out, run.group, run.agentName+"-"+designEnvironment+".objects.yaml"))
	var prototypeContext struct {
		AgentContext map[string]any `json:"agentContext"`
	}
	readYAML(t, filepath.Join(out, run.group, run.agentName+"-"+designEnvironment+".context.yaml"), &prototypeContext)

	// The Agent, as the developer wrote it, created with the run's type.
	agent := &openchoreov1alpha1.Agent{}
	require.NoError(t, yaml.UnmarshalStrict(docsOfKind(t, filepath.Join(dir, run.agentFile), "Agent")[0], agent),
		"the Agent of the design decodes into the Agent kind")
	agent.UID = types.UID(designUID("Agent", agent.Name))
	agent.Spec.AgentType.Name = run.typeName
	agent.Spec.Workload.Container.Image = pinImage(agent.Spec.Workload.Container.Image, cluster.Images)
	if run.kagent {
		agent.Spec.Workload.Container = *cluster.KagentWorkload
	}

	// The type, frozen by the release builder as the Agent controller freezes it.
	cat := &openchoreov1alpha1.ClusterAgentType{}
	require.NoError(t, yaml.UnmarshalStrict(docsOfKind(t, filepath.Join(dir, run.typeFile), "ClusterAgentType")[0], cat))
	clusterTraits := map[string]openchoreov1alpha1.ClusterTraitSpec{}
	for _, et := range cat.Spec.Traits {
		spec, ok := traits[et.Name]
		require.True(t, ok, "no definition of the embedded trait %s", et.Name)
		clusterTraits[et.Name] = spec
	}
	spec, err := agentrelease.BuildSpec(agentrelease.BuildInput{
		Agent:              agent,
		AgentType:          openchoreov1alpha1.AgentReleaseAgentType{Kind: openchoreov1alpha1.AgentTypeRefKindClusterAgentType, Name: cat.Name, Spec: cat.Spec.ToAgentTypeSpec()},
		ClusterTraits:      clusterTraits,
		ModelResourceTypes: modelResourceTypes(prototypeContext.AgentContext),
	})
	require.NoError(t, err)
	release := &openchoreov1alpha1.AgentRelease{
		ObjectMeta: metav1.ObjectMeta{Name: agentrelease.ReleaseName(agent.Name, agentrelease.ComputeHash(spec)), Namespace: designNamespace},
		Spec:       *spec,
	}

	// The binding of the design, with its settings for the environment.
	binding := &openchoreov1alpha1.AgentReleaseBinding{}
	bindingDoc := findBinding(t, dir, run.agentName)
	require.NoError(t, yaml.UnmarshalStrict(bindingDoc, binding), "the binding of the design decodes into AgentReleaseBinding")

	environment := &openchoreov1alpha1.Environment{ObjectMeta: metav1.ObjectMeta{
		Name: designEnvironment, Namespace: designNamespace, UID: designEnvUID}}
	dataPlane := designDataPlane(t, dir, prototypeObjects, cluster)
	project := &openchoreov1alpha1.Project{ObjectMeta: metav1.ObjectMeta{
		Name: agent.Spec.Owner.ProjectName, Namespace: designNamespace, UID: types.UID(designUID("Project", agent.Spec.Owner.ProjectName))}}

	// The dependencies, as the prototype resolved them.
	deps, resources := prototypeDependencies(t, prototypeContext.AgentContext["dependencies"], binding, release)

	metadata := buildMetadataContext(metadataInput{release: release, agent: agent, project: project, dataPlane: dataPlane, environment: environment})
	input := buildRenderInput(renderSource{
		binding: binding, release: release, environment: environment, dataPlane: dataPlane,
		metadata: metadata, deps: deps, resources: resources,
	})

	// The context this controller adds is the context the prototype added.
	got := input.AgentContext.ToMap()
	want := prototypeContext.AgentContext
	delete(want, "workload") // the prototype added appProtocol here, which the Workload API does not have
	if !reflect.DeepEqual(normalize(t, got), normalize(t, want)) {
		t.Errorf("the agent context differs from the prototype's:\n%s", diff(t, want, got))
	}

	output, err := componentpipeline.NewPipeline().Render(t.Context(), input)
	require.NoError(t, err, "the design's type renders the design's agent")
	objects, _, _ := dataPlaneObjectsOf(output, metadata, release, dataPlane)

	rendered := map[string]map[string]any{}
	for _, o := range objects {
		rendered[objectKey(o)] = normalize(t, o)
	}
	for key, want := range prototypeObjects {
		got, ok := rendered[key]
		if !ok {
			t.Errorf("%s: rendered by the prototype, not by the controller", key)
			continue
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s differs from the prototype's:\n%s", key, diff(t, want, got))
		}
	}
	for key := range rendered {
		if _, ok := prototypeObjects[key]; !ok {
			t.Errorf("%s: rendered by the controller, not by the prototype", key)
		}
	}
}

// designUID is the stand-in UID that the prototype gave a control plane object.
func designUID(kind, name string) string {
	h := sha256.Sum256([]byte(kind + "/" + name))
	x := hex.EncodeToString(h[:])
	return x[0:8] + "-" + x[8:12] + "-4" + x[13:16] + "-8" + x[17:20] + "-" + x[20:32]
}

// pinImage replaces the digest of an image with the one pushed to the test cluster.
func pinImage(image string, digests map[string]string) string {
	repo, _, _ := strings.Cut(image, "@")
	if d, ok := digests[repo]; ok {
		return repo + "@" + d
	}
	return image
}

// designDataPlane is the data plane of the prototype: the annotations of 03 and 06,
// with the trusted issuers of the test cluster, which the callers ConfigMap holds.
func designDataPlane(t *testing.T, dir string, objects map[string]map[string]any, cluster clusterValues) *openchoreov1alpha1.DataPlane {
	annotations := map[string]string{}
	var callee struct {
		Metadata metav1.ObjectMeta `json:"metadata"`
	}
	require.NoError(t, yaml.Unmarshal(docsOfKind(t, filepath.Join(dir, "03-callee-side.yaml"), "ClusterDataPlane")[0], &callee))
	for k, v := range callee.Metadata.Annotations {
		annotations[k] = v
	}
	var spiffe struct {
		Metadata metav1.ObjectMeta `json:"metadata"`
	}
	require.NoError(t, yaml.Unmarshal(docsOfKind(t, filepath.Join(dir, "06-clusteragenttype-agent-spiffe.yaml"), "ClusterDataPlane")[0], &spiffe))
	for _, k := range []string{"openchoreo.dev/identity-spiffe-signer", "openchoreo.dev/identity-spiffe-trust-domain"} {
		annotations[k] = spiffe.Metadata.Annotations[k]
	}
	for key, obj := range objects {
		if strings.HasPrefix(key, "ConfigMap/") && strings.HasSuffix(key, "-callers") {
			annotations["openchoreo.dev/identity-trusted-issuers"] = obj["data"].(map[string]any)["issuers.json"].(string)
		}
	}
	if cluster.ServiceAccountIssuer != "" {
		annotations["openchoreo.dev/identity-serviceaccount-issuer"] = cluster.ServiceAccountIssuer
	}

	dp := &openchoreov1alpha1.DataPlane{ObjectMeta: metav1.ObjectMeta{
		Name: "default", Namespace: designNamespace, UID: designDataPlaneID, Annotations: annotations}}
	require.NoError(t, json.Unmarshal([]byte(`{"secretStoreRef":{"name":"default"},"gateway":{"ingress":{
	  "external":{"name":"gateway-default","namespace":"openchoreo-data-plane","http":{"listenerName":"http","port":19080,"host":"openchoreoapis.localhost"}},
	  "internal":{"name":"gateway-internal","namespace":"openchoreo-data-plane","http":{"listenerName":"http","port":19081,"host":"openchoreoapis.internal"}}}}}`), &dp.Spec))
	return dp
}

// prototypeDependencies returns the dependencies of the release with what the prototype
// resolved for them. The prototype holds every endpoint dependency in one list, in the
// order the controller collects them, and every ready Resource in another.
func prototypeDependencies(t *testing.T, prototype any, binding *openchoreov1alpha1.AgentReleaseBinding,
	release *openchoreov1alpha1.AgentRelease) ([]resolvedDependency, []resolvedResource) {
	var resolved struct {
		Items []struct {
			pipelinecontext.ResolvedEndpoint
			Project    string   `json:"project"`
			Component  string   `json:"component"`
			Agent      string   `json:"agent"`
			Endpoint   string   `json:"endpoint"`
			Visibility string   `json:"visibility"`
			Role       string   `json:"role"`
			Tools      []string `json:"tools"`
		} `json:"items"`
		Resources []struct {
			pipelinecontext.AgentResourceDependencyItem
			Role string `json:"role"`
		} `json:"resources"`
	}
	strictJSON(t, prototype, &resolved)

	collected := collectDependencies(binding, release)
	require.Len(t, resolved.Items, len(collected), "the prototype resolved the dependencies that the controller collects")
	deps := make([]resolvedDependency, 0, len(collected))
	for i, d := range collected {
		require.Equal(t, d.target.Endpoint, resolved.Items[i].Endpoint)
		deps = append(deps, resolvedDependency{dependency: d, endpoint: resolved.Items[i].ResolvedEndpoint})
	}

	ready := map[string]*pipelinecontext.AgentResourceDependencyItem{}
	for i := range resolved.Resources {
		ready[resolved.Resources[i].Ref] = &resolved.Resources[i].AgentResourceDependencyItem
	}
	var resources []resolvedResource
	add := func(d resourceDependency) {
		r := resolvedResource{resourceDependency: d,
			audience: agentID(binding.Namespace, binding.Spec.Owner.ProjectName, d.dep.Ref, binding.Spec.Environment)}
		r.item = ready[d.dep.Ref]
		resources = append(resources, r)
	}
	for _, m := range release.Spec.Agent.Models.Resources {
		add(resourceDependency{dep: m.WorkloadResourceDependency, model: true, resourceType: m.ResourceType})
	}
	for _, d := range release.Spec.Workload.GetDependencyResources() {
		add(resourceDependency{dep: d})
	}
	return deps, resources
}

// modelResourceTypes returns the type of each model Resource, which the prototype set
// on agent.models.resources.
func modelResourceTypes(agentContext map[string]any) map[string]string {
	out := map[string]string{}
	models := agentContext["agent"].(map[string]any)["models"].(map[string]any)
	resources, _ := models["resources"].([]any)
	for _, r := range resources {
		m := r.(map[string]any)
		out[m["ref"].(string)] = m["resourceType"].(string)
	}
	return out
}

// findBinding returns the AgentReleaseBinding of the agent in the design: 03 has the
// one of support-triage, and 08 the one of revenue-analyst.
func findBinding(t *testing.T, dir, agent string) []byte {
	for _, f := range []string{"03-callee-side.yaml", "08-agent-revenue-analyst.yaml"} {
		for _, doc := range docsOfKind(t, filepath.Join(dir, f), "AgentReleaseBinding") {
			var b struct {
				Spec struct {
					Owner struct {
						AgentName string `json:"agentName"`
					} `json:"owner"`
				} `json:"spec"`
			}
			require.NoError(t, yaml.Unmarshal(doc, &b))
			if b.Spec.Owner.AgentName == agent {
				return doc
			}
		}
	}
	t.Fatalf("no AgentReleaseBinding for %s", agent)
	return nil
}

// readObjects reads the objects that the prototype wrote, without the labels that the
// RenderedRelease controller adds when it applies them.
func readObjects(t *testing.T, path string) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, doc := range yamlDocs(t, path) {
		obj := map[string]any{}
		require.NoError(t, yaml.Unmarshal(doc, &obj))
		if obj["kind"] == nil {
			continue
		}
		md := obj["metadata"].(map[string]any)
		if l, ok := md["labels"].(map[string]any); ok {
			for k := range l {
				if strings.HasPrefix(k, "openchoreo.dev/rendered-release") || k == "openchoreo.dev/managed-by" {
					delete(l, k)
				}
			}
			// The RenderedRelease controller creates the map when the object has none.
			if len(l) == 0 {
				delete(md, "labels")
			}
		}
		out[objectKey(obj)] = normalize(t, obj)
	}
	return out
}

func objectKey(obj map[string]any) string {
	md, _ := obj["metadata"].(map[string]any)
	name, _ := md["name"].(string)
	return fmt.Sprintf("%s/%s", obj["kind"], name)
}

// normalize returns v as JSON reads it back, so numbers compare as doubles.
func normalize(t *testing.T, v any) map[string]any {
	b, err := json.Marshal(v)
	require.NoError(t, err)
	out := map[string]any{}
	require.NoError(t, json.Unmarshal(b, &out))
	return out
}

func strictJSON(t *testing.T, in, out any) {
	b, err := json.Marshal(in)
	require.NoError(t, err)
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	require.NoError(t, dec.Decode(out), "the prototype's context decodes into the controller's types")
}

// diff lists the paths where got differs from want.
func diff(t *testing.T, want, got any) string {
	var lines []string
	var walk func(path string, w, g any)
	walk = func(path string, w, g any) {
		wm, wok := w.(map[string]any)
		gm, gok := g.(map[string]any)
		if wok && gok {
			keys := map[string]bool{}
			for k := range wm {
				keys[k] = true
			}
			for k := range gm {
				keys[k] = true
			}
			sorted := make([]string, 0, len(keys))
			for k := range keys {
				sorted = append(sorted, k)
			}
			sort.Strings(sorted)
			for _, k := range sorted {
				walk(path+"."+k, wm[k], gm[k])
			}
			return
		}
		wl, wok := w.([]any)
		gl, gok := g.([]any)
		if wok && gok && len(wl) == len(gl) {
			for i := range wl {
				walk(fmt.Sprintf("%s[%d]", path, i), wl[i], gl[i])
			}
			return
		}
		if !reflect.DeepEqual(w, g) {
			wj, _ := json.Marshal(w)
			gj, _ := json.Marshal(g)
			lines = append(lines, fmt.Sprintf("  %s\n    prototype:  %.200s\n    controller: %.200s", path, wj, gj))
		}
	}
	walk("", normalizeAny(t, want), normalizeAny(t, got))
	return strings.Join(lines, "\n")
}

func normalizeAny(t *testing.T, v any) any {
	b, err := json.Marshal(v)
	require.NoError(t, err)
	var out any
	require.NoError(t, json.Unmarshal(b, &out))
	return out
}

func readJSON(t *testing.T, path string, out any) {
	b, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(b, out))
}

func readYAML(t *testing.T, path string, out any) {
	b, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, yaml.Unmarshal(b, out))
}

func yamlDocs(t *testing.T, path string) [][]byte {
	b, err := os.ReadFile(path)
	require.NoError(t, err)
	r := utilyaml.NewYAMLReader(bufio.NewReader(bytes.NewReader(b)))
	var docs [][]byte
	for {
		doc, err := r.Read()
		if errors.Is(err, io.EOF) {
			return docs
		}
		require.NoError(t, err)
		docs = append(docs, doc)
	}
}

func docsOfKind(t *testing.T, path, kind string) [][]byte {
	var out [][]byte
	for _, doc := range yamlDocs(t, path) {
		var meta struct {
			Kind string `json:"kind"`
		}
		if err := yaml.Unmarshal(doc, &meta); err == nil && meta.Kind == kind {
			out = append(out, doc)
		}
	}
	return out
}
