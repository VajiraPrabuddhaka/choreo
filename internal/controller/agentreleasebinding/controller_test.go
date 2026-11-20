// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agentreleasebinding

import (
	"encoding/json"
	"os"
	"strconv"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/yaml"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/labels"
)

const (
	ns          = "default"
	env         = "development"
	timeout     = 20 * time.Second
	interval    = 200 * time.Millisecond
	agentImage  = "registry.example/agents/support-triage@sha256:0123"
	claudeHost  = "claude-proxy.dp-default-ai-platform-development-1111.svc.cluster.local"
	zendeskHost = "zendesk-mcp.dp-default-support-platform-development-2222.svc.cluster.local"
)

// testTypeSpec returns the type in testdata in its namespace-scoped form.
func testTypeSpec() openchoreov1alpha1.AgentTypeSpec {
	GinkgoHelper()
	b, err := os.ReadFile("testdata/clusteragenttype.yaml")
	Expect(err).NotTo(HaveOccurred())
	cat := &openchoreov1alpha1.ClusterAgentType{}
	Expect(yaml.UnmarshalStrict(b, cat)).To(Succeed())
	return cat.Spec.ToAgentTypeSpec()
}

func a2aEndpoints() map[string]openchoreov1alpha1.WorkloadEndpoint {
	return map[string]openchoreov1alpha1.WorkloadEndpoint{
		"a2a": {Protocol: openchoreov1alpha1.EndpointProtocolA2A, Port: 8080},
	}
}

func newAgent(name, project string) *openchoreov1alpha1.Agent {
	return &openchoreov1alpha1.Agent{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns},
		Spec: openchoreov1alpha1.AgentSpec{
			Owner:     openchoreov1alpha1.AgentOwner{ProjectName: project},
			AgentType: openchoreov1alpha1.AgentTypeRef{Kind: openchoreov1alpha1.AgentTypeRefKindClusterAgentType, Name: "agent-service"},
			Workload:  &openchoreov1alpha1.WorkloadTemplateSpec{Container: openchoreov1alpha1.Container{Image: agentImage}},
		},
	}
}

func newRelease(name, project, agent string, entries openchoreov1alpha1.AgentReleaseEntries) *openchoreov1alpha1.AgentRelease {
	return &openchoreov1alpha1.AgentRelease{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns},
		Spec: openchoreov1alpha1.AgentReleaseSpec{
			Owner:     openchoreov1alpha1.AgentReleaseOwner{ProjectName: project, AgentName: agent},
			AgentType: openchoreov1alpha1.AgentReleaseAgentType{Kind: openchoreov1alpha1.AgentTypeRefKindClusterAgentType, Name: "agent-service", Spec: testTypeSpec()},
			AgentProfile: &openchoreov1alpha1.ComponentProfile{
				Parameters: &runtime.RawExtension{Raw: []byte(`{"maxTurns":15}`)},
			},
			Workload: openchoreov1alpha1.WorkloadTemplateSpec{
				Container: openchoreov1alpha1.Container{Image: agentImage},
				Endpoints: a2aEndpoints(),
			},
			Agent: entries,
			Skills: []openchoreov1alpha1.AgentReleaseSkill{{
				Name: "refund-policy", Ref: "registry.example/skills/refund-policy@sha256:2222",
				Source: openchoreov1alpha1.AgentSkillSource{OCI: "registry.example/skills/refund-policy:2.0.1"},
			}},
		},
	}
}

func newBinding(agent, project, release string) *openchoreov1alpha1.AgentReleaseBinding {
	return &openchoreov1alpha1.AgentReleaseBinding{
		ObjectMeta: metav1.ObjectMeta{Name: agent + "-" + env, Namespace: ns},
		Spec: openchoreov1alpha1.AgentReleaseBindingSpec{
			Owner:       openchoreov1alpha1.AgentReleaseBindingOwner{ProjectName: project, AgentName: agent},
			Environment: env,
			ReleaseName: release,
		},
	}
}

// componentProvider creates a component's ReleaseBinding that publishes one endpoint,
// and the ComponentRelease it binds, whose endpoint has targetPort.
func componentProvider(project, component, endpoint, host, basePath string, port, targetPort int32) {
	GinkgoHelper()
	release := &openchoreov1alpha1.ComponentRelease{
		ObjectMeta: metav1.ObjectMeta{Name: component + "-r1", Namespace: ns},
		Spec: openchoreov1alpha1.ComponentReleaseSpec{
			Owner: openchoreov1alpha1.ComponentReleaseOwner{ProjectName: project, ComponentName: component},
			ComponentType: openchoreov1alpha1.ComponentReleaseComponentType{
				Kind: openchoreov1alpha1.ComponentTypeRefKindClusterComponentType, Name: "deployment/service",
				Spec: openchoreov1alpha1.ComponentTypeSpec{WorkloadType: "deployment", Resources: []openchoreov1alpha1.ResourceTemplate{{
					ID: "deployment", Template: &runtime.RawExtension{Raw: []byte(`{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"x"}}`)},
				}}},
			},
			Workload: openchoreov1alpha1.WorkloadTemplateSpec{
				Container: openchoreov1alpha1.Container{Image: "registry.example/" + component + ":1"},
				Endpoints: map[string]openchoreov1alpha1.WorkloadEndpoint{endpoint: {
					Protocol: openchoreov1alpha1.EndpointProtocolHTTP, Port: port, TargetPort: targetPort, BasePath: basePath,
				}},
			},
		},
	}
	Expect(k8sClient.Create(ctx, release)).To(Succeed())

	rb := &openchoreov1alpha1.ReleaseBinding{
		ObjectMeta: metav1.ObjectMeta{Name: component + "-" + env, Namespace: ns},
		Spec: openchoreov1alpha1.ReleaseBindingSpec{
			Owner:       openchoreov1alpha1.ReleaseBindingOwner{ProjectName: project, ComponentName: component},
			Environment: env,
			ReleaseName: release.Name,
		},
	}
	Expect(k8sClient.Create(ctx, rb)).To(Succeed())
	rb.Status.Endpoints = []openchoreov1alpha1.EndpointURLStatus{{
		Name:       endpoint,
		Type:       openchoreov1alpha1.EndpointProtocolHTTP,
		ServiceURL: &openchoreov1alpha1.EndpointURL{Scheme: "http", Host: host, Port: port, Path: basePath},
	}}
	Expect(k8sClient.Status().Update(ctx, rb)).To(Succeed())
}

func getBinding(name string) *openchoreov1alpha1.AgentReleaseBinding {
	b := &openchoreov1alpha1.AgentReleaseBinding{}
	if err := k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: ns}, b); err != nil {
		return nil
	}
	return b
}

// conditionOf returns status and reason of a binding's condition, or "" when absent.
func conditionOf(name string, t string) func() string {
	return func() string {
		b := getBinding(name)
		if b == nil {
			return ""
		}
		c := meta.FindStatusCondition(b.Status.Conditions, t)
		if c == nil {
			return ""
		}
		return string(c.Status) + "/" + c.Reason
	}
}

// renderedObjects returns the objects of a RenderedRelease by kind and name.
func renderedObjects(rr *openchoreov1alpha1.RenderedRelease) map[string]map[string]any {
	GinkgoHelper()
	out := map[string]map[string]any{}
	for _, m := range rr.Spec.Resources {
		obj := map[string]any{}
		Expect(json.Unmarshal(m.Object.Raw, &obj)).To(Succeed())
		md := obj["metadata"].(map[string]any)
		out[obj["kind"].(string)+"/"+md["name"].(string)] = obj
	}
	return out
}

func getRenderedRelease(name string) *openchoreov1alpha1.RenderedRelease {
	rr := &openchoreov1alpha1.RenderedRelease{}
	if err := k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: ns}, rr); err != nil {
		return nil
	}
	return rr
}

// containerEnv returns the env of the main container of a Deployment by name.
func containerEnv(deployment map[string]any) map[string]string {
	GinkgoHelper()
	spec := deployment["spec"].(map[string]any)["template"].(map[string]any)["spec"].(map[string]any)
	container := spec["containers"].([]any)[0].(map[string]any)
	env := map[string]string{}
	for _, e := range container["env"].([]any) {
		entry := e.(map[string]any)
		value, _ := entry["value"].(string)
		env[entry["name"].(string)] = value
	}
	return env
}

func findDeployment(objs map[string]map[string]any) map[string]any {
	GinkgoHelper()
	for key, obj := range objs {
		if obj["kind"] == "Deployment" {
			return objs[key]
		}
	}
	Fail("no Deployment rendered")
	return nil
}

var _ = Describe("AgentReleaseBinding Controller", Ordered, func() {
	BeforeAll(func() {
		By("creating the environment, its data plane and the projects")
		Expect(k8sClient.Create(ctx, &openchoreov1alpha1.DataPlane{
			ObjectMeta: metav1.ObjectMeta{Name: "default", Namespace: ns},
			Spec: openchoreov1alpha1.DataPlaneSpec{
				ClusterAgent: openchoreov1alpha1.ClusterAgentConfig{ClientCA: openchoreov1alpha1.ValueFrom{Value: "ca"}},
			},
		})).To(Succeed())
		Expect(k8sClient.Create(ctx, &openchoreov1alpha1.Environment{
			ObjectMeta: metav1.ObjectMeta{Name: env, Namespace: ns},
			Spec: openchoreov1alpha1.EnvironmentSpec{
				DataPlaneRef: &openchoreov1alpha1.DataPlaneRef{Kind: openchoreov1alpha1.DataPlaneRefKindDataPlane, Name: "default"},
			},
		})).To(Succeed())
		for _, p := range []string{"customer-support", "billing"} {
			Expect(k8sClient.Create(ctx, &openchoreov1alpha1.Project{
				ObjectMeta: metav1.ObjectMeta{Name: p, Namespace: ns},
				Spec: openchoreov1alpha1.ProjectSpec{
					DeploymentPipelineRef: openchoreov1alpha1.DeploymentPipelineRef{Name: "default"},
					Type:                  openchoreov1alpha1.ProjectTypeRef{Kind: openchoreov1alpha1.ProjectTypeRefKindClusterProjectType, Name: "default"},
				},
			})).To(Succeed())
		}

		By("creating the components that the agent calls")
		componentProvider("ai-platform", "claude-proxy", "anthropic", claudeHost, "", 8080, 9090)
		componentProvider("support-platform", "zendesk-mcp", "mcp", zendeskHost, "/mcp", 9000, 9000)

		By("creating the model Resource that the agent uses, ready with its outputs")
		rrb := &openchoreov1alpha1.ResourceReleaseBinding{
			ObjectMeta: metav1.ObjectMeta{Name: "llama-3-70b-" + env, Namespace: ns},
			Spec: openchoreov1alpha1.ResourceReleaseBindingSpec{
				Owner:       openchoreov1alpha1.ResourceReleaseBindingOwner{ProjectName: "customer-support", ResourceName: "llama-3-70b"},
				Environment: env,
			},
		}
		Expect(k8sClient.Create(ctx, rrb)).To(Succeed())
		rrb.Status.Outputs = []openchoreov1alpha1.ResolvedResourceOutput{{Name: "baseUrl", Value: "http://llama:8000/v1"}}
		rrb.Status.Conditions = []metav1.Condition{{
			Type: "Ready", Status: metav1.ConditionTrue, Reason: "Ready", ObservedGeneration: rrb.Generation,
			LastTransitionTime: metav1.Now(),
		}}
		Expect(k8sClient.Status().Update(ctx, rrb)).To(Succeed())

		By("creating the billing agent, which support-triage calls over A2A")
		Expect(k8sClient.Create(ctx, newAgent("billing-agent", "billing"))).To(Succeed())
		Expect(k8sClient.Create(ctx, newRelease("billing-agent-r1", "billing", "billing-agent",
			openchoreov1alpha1.AgentReleaseEntries{SystemPrompt: "Answer questions about invoices."}))).To(Succeed())
		Expect(k8sClient.Create(ctx, newBinding("billing-agent", "billing", "billing-agent-r1"))).To(Succeed())
	})

	It("publishes the endpoints of an agent from its rendered Service", func() {
		Eventually(func() *openchoreov1alpha1.EndpointURL {
			b := getBinding("billing-agent-" + env)
			if b == nil || len(b.Status.Endpoints) == 0 {
				return nil
			}
			return b.Status.Endpoints[0].ServiceURL
		}, timeout, interval).Should(And(
			Not(BeNil()),
			HaveField("Scheme", "http"),
			HaveField("Host", HavePrefix("billing-agent.dp-default-billing-development-")),
			HaveField("Port", BeEquivalentTo(8080)),
		))
		b := getBinding("billing-agent-" + env)
		Expect(b.Status.Endpoints[0].Type).To(Equal(openchoreov1alpha1.EndpointProtocolA2A),
			"the A2A endpoint keeps its protocol, and gets an http address as A2A runs over HTTP")
		Expect(b.Status.EndpointsObservedGeneration).To(Equal(b.Generation),
			"an Endpoint routing to the agent reads from this that the endpoints describe the current spec")
	})

	It("renders an agent that calls a component, an MCP server, another agent and a model Resource", func() {
		Expect(k8sClient.Create(ctx, newAgent("support-triage", "customer-support"))).To(Succeed())
		Expect(k8sClient.Create(ctx, newRelease("support-triage-r1", "customer-support", "support-triage", openchoreov1alpha1.AgentReleaseEntries{
			SystemPrompt: "Triage incoming support tickets.",
			Models: openchoreov1alpha1.AgentReleaseModels{
				Resources: []openchoreov1alpha1.AgentReleaseModelResource{{
					WorkloadResourceDependency: openchoreov1alpha1.WorkloadResourceDependency{
						Ref: "llama-3-70b", EnvBindings: map[string]string{"baseUrl": "OPENAI_BASE_URL"},
					},
					ResourceType: "self-hosted-llm",
				}},
				Endpoints: []openchoreov1alpha1.WorkloadConnection{{
					Project: "ai-platform", Component: "claude-proxy", Name: "anthropic", Visibility: "namespace",
					EnvBindings: openchoreov1alpha1.ConnectionEnvBindings{Address: "ANTHROPIC_BASE_URL"},
				}},
			},
			Tools: openchoreov1alpha1.AgentTools{
				MCP: []openchoreov1alpha1.AgentMCPTool{{
					WorkloadConnection: openchoreov1alpha1.WorkloadConnection{
						Project: "support-platform", Component: "zendesk-mcp", Name: "mcp", Visibility: "namespace",
						EnvBindings: openchoreov1alpha1.ConnectionEnvBindings{Address: "ZENDESK_MCP_URL"},
					},
					Tools: []string{"search_tickets", "get_ticket"}, OnBehalfOf: openchoreov1alpha1.OnBehalfOfCaller,
				}},
				A2A: []openchoreov1alpha1.AgentA2ATool{{
					Project: "billing", Agent: "billing-agent", Name: "a2a", Visibility: "namespace",
					EnvBindings: openchoreov1alpha1.ConnectionEnvBindings{Address: "BILLING_AGENT_URL"},
				}},
			},
		}))).To(Succeed())
		Expect(k8sClient.Create(ctx, newBinding("support-triage", "customer-support", "support-triage-r1"))).To(Succeed())

		Eventually(conditionOf("support-triage-"+env, string(ConditionReleaseSynced)), timeout, interval).
			Should(HavePrefix("True/"))

		b := getBinding("support-triage-" + env)
		Expect(b.Status.ConnectionTargets).To(HaveLen(3))
		Expect(b.Status.ResolvedConnections).To(HaveLen(3))
		Expect(b.Status.PendingConnections).To(BeEmpty())
		Expect(b.Status.ResourceDependencyTargets).To(HaveLen(1))
		Expect(meta.IsStatusConditionTrue(b.Status.Conditions, string(ConditionConnectionsResolved))).To(BeTrue())
		Expect(meta.IsStatusConditionTrue(b.Status.Conditions, string(ConditionResourceDependenciesReady))).To(BeTrue())

		rr := getRenderedRelease("support-triage-" + env)
		Expect(rr).NotTo(BeNil())
		Expect(metav1.IsControlledBy(rr, b)).To(BeTrue())
		Expect(rr.Spec.Owner).To(Equal(openchoreov1alpha1.RenderedReleaseOwner{ProjectName: "customer-support", AgentName: "support-triage"}))
		Expect(rr.Labels).To(HaveKeyWithValue(labels.LabelKeyAgentName, "support-triage"))
		Expect(rr.Labels).To(HaveKeyWithValue(labels.LabelKeyAgentReleaseName, "support-triage-r1"))

		objs := renderedObjects(rr)
		deployment := findDeployment(objs)
		podLabels := deployment["spec"].(map[string]any)["template"].(map[string]any)["metadata"].(map[string]any)["labels"].(map[string]any)
		Expect(podLabels).To(HaveKeyWithValue(labels.LabelKeyAgentName, "support-triage"))
		Expect(podLabels).NotTo(HaveKey(labels.LabelKeyComponentName), "an agent's pods carry the agent label in place of the component's")

		envs := containerEnv(deployment)
		Expect(envs).To(HaveKeyWithValue("ANTHROPIC_BASE_URL", "http://"+claudeHost+":8080"))
		Expect(envs).To(HaveKeyWithValue("ZENDESK_MCP_URL", "http://"+zendeskHost+":9000/mcp"))
		Expect(envs["BILLING_AGENT_URL"]).To(MatchRegexp(`^http://billing-agent\.dp-default-billing-development-[0-9a-f]+\.svc\.cluster\.local:8080$`))
		Expect(envs).To(HaveKeyWithValue("OPENAI_BASE_URL", "http://llama:8000/v1"))
		Expect(envs).To(HaveKeyWithValue("AGENT_ID", "default/customer-support/support-triage@development"))
		Expect(envs).To(HaveKeyWithValue("AGENT_SKILLS", "refund-policy=registry.example/skills/refund-policy@sha256:2222"))
		Expect(envs).To(HaveKeyWithValue("AGENT_MAX_TURNS", "15"))

		var credentials []map[string]any
		Expect(json.Unmarshal([]byte(envs["AGENT_CREDENTIALS"]), &credentials)).To(Succeed())
		Expect(credentials).To(HaveLen(3), "model endpoints, then MCP servers, then agents")
		Expect(credentials[0]).To(HaveKeyWithValue("role", "model"))
		Expect(credentials[0]).To(HaveKeyWithValue("audience", "default/ai-platform/claude-proxy@development"))
		Expect(credentials[1]).To(HaveKeyWithValue("role", "tool"))
		Expect(credentials[1]).To(HaveKeyWithValue("onBehalfOf", "caller"))
		Expect(credentials[1]["tools"]).To(ConsistOf("search_tickets", "get_ticket"))
		Expect(credentials[2]).To(HaveKeyWithValue("role", "subAgent"))
		Expect(credentials[2]).To(HaveKeyWithValue("audience", "default/billing/billing-agent@development"))

		var egress map[string]any
		for key, obj := range objs {
			if obj["kind"] == "NetworkPolicy" && key != "NetworkPolicy/openchoreo-support-triage" {
				egress = obj
			}
		}
		Expect(egress).NotTo(BeNil())
		rules, err := json.Marshal(egress["spec"].(map[string]any)["egress"])
		Expect(err).NotTo(HaveOccurred())
		Expect(string(rules)).To(ContainSubstring(`"port":9090`), "the egress rule opens the pod port behind the Service")
		Expect(string(rules)).To(ContainSubstring(`"openchoreo.dev/agent":"billing-agent"`))
		Expect(string(rules)).To(ContainSubstring(`"openchoreo.dev/resource":"llama-3-70b"`))
		Expect(objs).To(HaveKey("NetworkPolicy/openchoreo-support-triage"), "the ingress policy of the agent's pods")
	})

	It("is ready when readyWhen is true and the other resources are healthy", func() {
		Eventually(conditionOf("support-triage-"+env, string(ConditionResourcesReady)), timeout, interval).
			Should(Equal("False/ResourcesProgressing"), "nothing is applied yet")

		setStatus := func(readyReplicas int) {
			GinkgoHelper()
			Eventually(func() error {
				rr := getRenderedRelease("support-triage-" + env)
				if rr == nil {
					return apierrors.NewNotFound(openchoreov1alpha1.GroupVersion.WithResource("renderedreleases").GroupResource(), "")
				}
				rr.Status.Resources = nil
				for _, m := range rr.Spec.Resources {
					obj := map[string]any{}
					Expect(json.Unmarshal(m.Object.Raw, &obj)).To(Succeed())
					gv, err := schema.ParseGroupVersion(obj["apiVersion"].(string))
					Expect(err).NotTo(HaveOccurred())
					st := openchoreov1alpha1.RenderedManifestStatus{
						ID: m.ID, Group: gv.Group, Version: gv.Version, Kind: obj["kind"].(string),
						Name: obj["metadata"].(map[string]any)["name"].(string), HealthStatus: openchoreov1alpha1.HealthStatusHealthy,
					}
					if st.Kind == "Deployment" {
						st.Generation = 1
						st.Status = &runtime.RawExtension{Raw: []byte(`{"observedGeneration":1,"replicas":1,"readyReplicas":` +
							strconv.Itoa(readyReplicas) + `}`)}
					}
					rr.Status.Resources = append(rr.Status.Resources, st)
				}
				return k8sClient.Status().Update(ctx, rr)
			}, timeout, interval).Should(Succeed())
		}

		setStatus(1)
		Eventually(conditionOf("support-triage-"+env, string(ConditionResourcesReady)), timeout, interval).Should(HavePrefix("True/"))
		Eventually(conditionOf("support-triage-"+env, string(ConditionReady)), timeout, interval).Should(Equal("True/Ready"))

		setStatus(0)
		Eventually(conditionOf("support-triage-"+env, string(ConditionResourcesReady)), timeout, interval).
			Should(Equal("False/ReadyWhenNotMet"))
	})

	It("renders a dependency that does not resolve yet without its address", func() {
		Expect(k8sClient.Create(ctx, newAgent("lonely", "customer-support"))).To(Succeed())
		Expect(k8sClient.Create(ctx, newRelease("lonely-r1", "customer-support", "lonely", openchoreov1alpha1.AgentReleaseEntries{
			SystemPrompt: "Wait for the warehouse.",
			Tools: openchoreov1alpha1.AgentTools{MCP: []openchoreov1alpha1.AgentMCPTool{{
				WorkloadConnection: openchoreov1alpha1.WorkloadConnection{
					Project: "data-platform", Component: "warehouse-mcp", Name: "mcp", Visibility: "namespace",
					EnvBindings: openchoreov1alpha1.ConnectionEnvBindings{Address: "WAREHOUSE_MCP_URL"},
				},
				Tools: []string{"run_query"},
			}}},
		}))).To(Succeed())
		Expect(k8sClient.Create(ctx, newBinding("lonely", "customer-support", "lonely-r1"))).To(Succeed())

		Eventually(conditionOf("lonely-"+env, string(ConditionReady)), timeout, interval).Should(Equal("False/ConnectionsPending"))
		b := getBinding("lonely-" + env)
		Expect(b.Status.PendingConnections).To(HaveLen(1))
		Expect(b.Status.PendingConnections[0].Reason).To(ContainSubstring("ReleaseBinding not found for component data-platform/warehouse-mcp"))
		Expect(b.Status.EndpointsObservedGeneration).To(Equal(b.Generation),
			"the endpoints are computed before the binding waits on its own dependencies")

		Eventually(func() *openchoreov1alpha1.RenderedRelease { return getRenderedRelease("lonely-" + env) }, timeout, interval).
			ShouldNot(BeNil())
		envs := containerEnv(findDeployment(renderedObjects(getRenderedRelease("lonely-" + env))))
		Expect(envs).NotTo(HaveKey("WAREHOUSE_MCP_URL"))
		var credentials []map[string]any
		Expect(json.Unmarshal([]byte(envs["AGENT_CREDENTIALS"]), &credentials)).To(Succeed())
		Expect(credentials).To(HaveLen(1), "the unresolved dependency stays in the list")
		Expect(credentials[0]["env"]).To(BeEmpty())
	})

	It("refuses to render when a rule of the type fails", func() {
		Expect(k8sClient.Create(ctx, newAgent("no-tools", "customer-support"))).To(Succeed())
		Expect(k8sClient.Create(ctx, newRelease("no-tools-r1", "customer-support", "no-tools", openchoreov1alpha1.AgentReleaseEntries{
			SystemPrompt: "Use a tool without naming its tools.",
			Tools: openchoreov1alpha1.AgentTools{MCP: []openchoreov1alpha1.AgentMCPTool{{
				WorkloadConnection: openchoreov1alpha1.WorkloadConnection{
					Project: "support-platform", Component: "zendesk-mcp", Name: "mcp", Visibility: "namespace",
					EnvBindings: openchoreov1alpha1.ConnectionEnvBindings{Address: "ZENDESK_MCP_URL"},
				},
			}}},
		}))).To(Succeed())
		Expect(k8sClient.Create(ctx, newBinding("no-tools", "customer-support", "no-tools-r1"))).To(Succeed())

		Eventually(func() string {
			b := getBinding("no-tools-" + env)
			if b == nil {
				return ""
			}
			c := meta.FindStatusCondition(b.Status.Conditions, string(ConditionReleaseSynced))
			if c == nil {
				return ""
			}
			return c.Reason + ": " + c.Message
		}, timeout, interval).Should(And(
			HavePrefix("RenderingFailed"),
			ContainSubstring("Every MCP dependency must list the tools the agent uses."),
		))
		Expect(getRenderedRelease("no-tools-" + env)).To(BeNil())
	})

	It("waits for a release that does not exist yet, and renders once it does", func() {
		Expect(k8sClient.Create(ctx, newAgent("late", "customer-support"))).To(Succeed())
		Expect(k8sClient.Create(ctx, newBinding("late", "customer-support", "late-r1"))).To(Succeed())
		Eventually(conditionOf("late-"+env, string(ConditionReleaseSynced)), timeout, interval).
			Should(Equal("False/AgentReleaseNotFound"))

		Expect(k8sClient.Create(ctx, newRelease("late-r1", "customer-support", "late",
			openchoreov1alpha1.AgentReleaseEntries{SystemPrompt: "Better late than never."}))).To(Succeed())
		Eventually(conditionOf("late-"+env, string(ConditionReleaseSynced)), timeout, interval).Should(HavePrefix("True/"))
	})

	It("undeploys the agent, then deletes the binding with its RenderedRelease", func() {
		name := "support-triage-" + env
		Eventually(func() error {
			b := getBinding(name)
			b.Spec.State = openchoreov1alpha1.ReleaseStateUndeploy
			return k8sClient.Update(ctx, b)
		}, timeout, interval).Should(Succeed())
		Eventually(func() *openchoreov1alpha1.RenderedRelease { return getRenderedRelease(name) }, timeout, interval).Should(BeNil())
		Eventually(conditionOf(name, string(ConditionReleaseSynced)), timeout, interval).Should(Equal("False/ResourcesUndeployed"))
		undeployed := getBinding(name)
		Expect(undeployed.Status.Endpoints).To(BeEmpty())
		Expect(undeployed.Status.EndpointsObservedGeneration).To(BeZero(), "an undeployed agent renders nothing")

		Expect(k8sClient.Delete(ctx, getBinding("billing-agent-"+env))).To(Succeed())
		Eventually(func() bool {
			return apierrors.IsNotFound(k8sClient.Get(ctx, client.ObjectKey{Name: "billing-agent-" + env, Namespace: ns},
				&openchoreov1alpha1.AgentReleaseBinding{}))
		}, timeout, interval).Should(BeTrue())
		Expect(getRenderedRelease("billing-agent-" + env)).To(BeNil())
	})
})
