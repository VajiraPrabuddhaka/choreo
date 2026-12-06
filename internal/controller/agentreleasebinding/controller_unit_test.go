// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agentreleasebinding

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/validation/field"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/yaml"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/controller"
	"github.com/openchoreo/openchoreo/internal/pipeline/component/renderer"
	"github.com/openchoreo/openchoreo/internal/validation/component"
)

// TestTestdataTypePassesAdmission keeps the type the controller tests render honest.
func TestTestdataTypePassesAdmission(t *testing.T) {
	b, err := os.ReadFile("testdata/clusteragenttype.yaml")
	require.NoError(t, err)
	cat := &openchoreov1alpha1.ClusterAgentType{}
	require.NoError(t, yaml.UnmarshalStrict(b, cat))
	spec := cat.Spec.ToAgentTypeSpec()
	assert.Empty(t, component.ValidateAgentTypeSpec(&spec, field.NewPath("spec")))
}

func TestCollectDependencies(t *testing.T) {
	binding := &openchoreov1alpha1.AgentReleaseBinding{
		ObjectMeta: metav1.ObjectMeta{Namespace: "acme"},
		Spec: openchoreov1alpha1.AgentReleaseBindingSpec{
			Owner:       openchoreov1alpha1.AgentReleaseBindingOwner{ProjectName: "customer-support", AgentName: "support-triage"},
			Environment: "development",
		},
	}
	release := &openchoreov1alpha1.AgentRelease{Spec: openchoreov1alpha1.AgentReleaseSpec{
		Agent: openchoreov1alpha1.AgentReleaseEntries{
			Models: openchoreov1alpha1.AgentReleaseModels{Endpoints: []openchoreov1alpha1.WorkloadConnection{
				{Project: "ai-platform", Component: "claude-proxy", Name: "anthropic", Visibility: "namespace"},
			}},
			Tools: openchoreov1alpha1.AgentTools{
				A2A: []openchoreov1alpha1.AgentA2ATool{
					{Agent: &openchoreov1alpha1.AgentA2AAgentTarget{Name: "billing-agent", Endpoint: "a2a"}},
					{Endpoint: &openchoreov1alpha1.AgentToolEndpointTarget{
						Name: "billing-a2a", Visibility: openchoreov1alpha1.EndpointVisibilityNamespace,
					}},
				},
				MCP: []openchoreov1alpha1.AgentMCPTool{
					{
						Component: &openchoreov1alpha1.AgentMCPComponentTarget{Name: "zendesk-mcp", Endpoint: "mcp"},
						Tools:     []string{"get_ticket"},
					},
					{Endpoint: &openchoreov1alpha1.AgentToolEndpointTarget{
						Name: "support-tools", Visibility: openchoreov1alpha1.EndpointVisibilityNamespace,
					}},
				},
			},
		},
		Workload: openchoreov1alpha1.WorkloadTemplateSpec{Dependencies: &openchoreov1alpha1.WorkloadDependencies{
			Endpoints: []openchoreov1alpha1.WorkloadConnection{{Component: "db-proxy", Name: "sql", Visibility: "project"}},
		}},
	}}

	deps := collectDependencies(binding, release)
	require.Len(t, deps, 4, "an MCP server or an agent behind an Endpoint is not a dependency yet")
	assert.Equal(t,
		[]dependencyKind{dependencyKindModel, dependencyKindMCP, dependencyKindA2A, dependencyKindWorkload},
		[]dependencyKind{deps[0].kind, deps[1].kind, deps[2].kind, deps[3].kind},
		"model endpoints, MCP servers, other agents, then the workload's own")
	assert.Equal(t, "customer-support", deps[1].target.Project, "a dependency without a project is in the agent's own")
	assert.Equal(t, openchoreov1alpha1.EndpointVisibilityProject, deps[1].target.Visibility,
		"an MCP server of the agent's own project is consumed at project visibility")
	assert.Equal(t, "billing-agent", deps[2].target.Agent)
	assert.Empty(t, deps[2].target.Component)
	assert.Equal(t, "development", deps[0].target.Environment)
}

// A dependency of an agent's workload can target another agent, as a component's can.
func TestCollectDependencies_WorkloadDependencyOnAgent(t *testing.T) {
	binding := &openchoreov1alpha1.AgentReleaseBinding{
		ObjectMeta: metav1.ObjectMeta{Namespace: "acme"},
		Spec: openchoreov1alpha1.AgentReleaseBindingSpec{
			Owner:       openchoreov1alpha1.AgentReleaseBindingOwner{ProjectName: "customer-support", AgentName: "support-triage"},
			Environment: "development",
		},
	}
	release := &openchoreov1alpha1.AgentRelease{Spec: openchoreov1alpha1.AgentReleaseSpec{
		Workload: openchoreov1alpha1.WorkloadTemplateSpec{Dependencies: &openchoreov1alpha1.WorkloadDependencies{
			Endpoints: []openchoreov1alpha1.WorkloadConnection{{
				Agent: "billing-agent", Name: "a2a", Visibility: "project",
				EnvBindings: openchoreov1alpha1.ConnectionEnvBindings{Address: "BILLING_AGENT_URL"},
			}},
		}},
	}}

	deps := collectDependencies(binding, release)
	require.Len(t, deps, 1)
	assert.Equal(t, dependencyKindWorkload, deps[0].kind)
	assert.Equal(t, "billing-agent", deps[0].target.Agent)
	assert.Empty(t, deps[0].target.Component)
	assert.Equal(t, "customer-support", deps[0].target.Project)

	agentCtx := buildAgentContext(release, []resolvedDependency{{dependency: deps[0]}}, nil)
	require.Len(t, agentCtx.Dependencies.Items, 1)
	assert.Equal(t, "billing-agent", agentCtx.Dependencies.Items[0].Component,
		"a dependency on an agent is named in component, as in a component's dependencies")
	assert.Equal(t, "billing-agent", connectionItems([]resolvedDependency{{dependency: deps[0]}})[0].Component)
}

func TestResolveAgentDependency(t *testing.T) {
	scheme := runtime.NewScheme()
	require.NoError(t, openchoreov1alpha1.AddToScheme(scheme))
	binding := &openchoreov1alpha1.AgentReleaseBinding{
		ObjectMeta: metav1.ObjectMeta{Name: "billing-agent-development", Namespace: "acme"},
		Spec: openchoreov1alpha1.AgentReleaseBindingSpec{
			Owner:       openchoreov1alpha1.AgentReleaseBindingOwner{ProjectName: "billing", AgentName: "billing-agent"},
			Environment: "development",
			ReleaseName: "billing-agent-r1",
		},
		Status: openchoreov1alpha1.AgentReleaseBindingStatus{Endpoints: []openchoreov1alpha1.EndpointURLStatus{{
			Name:       "a2a",
			ServiceURL: &openchoreov1alpha1.EndpointURL{Scheme: "http", Host: "billing-agent.dp.svc.cluster.local", Port: 8080},
		}}},
	}
	release := &openchoreov1alpha1.AgentRelease{
		ObjectMeta: metav1.ObjectMeta{Name: "billing-agent-r1", Namespace: "acme"},
		Spec: openchoreov1alpha1.AgentReleaseSpec{Workload: openchoreov1alpha1.WorkloadTemplateSpec{
			Endpoints: map[string]openchoreov1alpha1.WorkloadEndpoint{"a2a": {Port: 8080, TargetPort: 9090}},
		}},
	}
	r := &Reconciler{Client: fake.NewClientBuilder().WithScheme(scheme).WithObjects(binding, release).
		WithIndex(&openchoreov1alpha1.AgentReleaseBinding{}, controller.IndexKeyAgentReleaseBindingOwnerEnv,
			controller.IndexAgentReleaseBindingOwnerEnv).
		Build()}
	dependOn := func(agent string) *dependency {
		return &dependency{target: openchoreov1alpha1.AgentConnectionTarget{
			Namespace: "acme", Project: "billing", Agent: agent, Endpoint: "a2a",
			Visibility: openchoreov1alpha1.EndpointVisibilityNamespace, Environment: "development",
		}}
	}

	res, reason, err := r.resolveDependency(context.Background(), dependOn("billing-agent"))
	require.NoError(t, err)
	require.NotNil(t, res, reason)
	assert.Equal(t, "billing-agent.dp.svc.cluster.local", res.url.Host)
	assert.Equal(t, int32(9090), res.targetPort, "the pod port behind the agent's Service")

	res, reason, err = r.resolveDependency(context.Background(), dependOn("ghost"))
	require.NoError(t, err)
	assert.Nil(t, res)
	assert.Equal(t, "AgentReleaseBinding not found for agent billing/ghost in environment development", reason)
}

func TestOrigin(t *testing.T) {
	assert.Equal(t, "http://svc.ns.svc.cluster.local:8080",
		origin(openchoreov1alpha1.EndpointURL{Scheme: "http", Host: "svc.ns.svc.cluster.local", Port: 8080, Path: "/mcp"}))
	assert.Equal(t, "svc:9000", origin(openchoreov1alpha1.EndpointURL{Host: "svc", Port: 9000}))
}

func TestIndexByTemplate(t *testing.T) {
	obj := func(kind, name string) map[string]any {
		return map[string]any{"kind": kind, "metadata": map[string]any{"name": name}}
	}
	byTemplate := indexByTemplate([]renderer.RenderedResource{
		{Resource: obj("Deployment", "agent"), TemplateID: "deployment"},
		{Resource: obj("ConfigMap", "a"), TemplateID: "files"},
		{Resource: obj("ConfigMap", "b"), TemplateID: "files"},
		{Resource: obj("ConfigMap", "trait"), TemplateID: ""},
	})
	require.Contains(t, byTemplate, "deployment")
	assert.Equal(t, "deployment-agent", byTemplate["deployment"].manifestID)
	assert.NotContains(t, byTemplate, "files", "an entry that rendered several objects cannot be named by applied.<id>")
	assert.Len(t, byTemplate, 1)
}

func TestAppliedObject(t *testing.T) {
	rendered := map[string]any{
		"kind":     "SandboxWarmPool",
		"metadata": map[string]any{"name": "pool"},
		"spec":     map[string]any{"replicas": int64(2)},
	}
	obj := appliedObject(rendered, &openchoreov1alpha1.RenderedManifestStatus{
		Status:     &runtime.RawExtension{Raw: []byte(`{"readyReplicas":2,"observedGeneration":3}`)},
		Generation: 3,
	})
	assert.Equal(t, float64(2), obj["spec"].(map[string]any)["replicas"], "numbers are doubles")
	assert.Equal(t, float64(3), obj["metadata"].(map[string]any)["generation"])
	assert.Equal(t, float64(2), obj["status"].(map[string]any)["readyReplicas"])
	assert.NotContains(t, rendered, "status", "the rendered object is not changed")

	assert.NotContains(t, appliedObject(rendered, nil), "status", "an object that is not observed has no status")
}

func TestSetReadyCondition(t *testing.T) {
	mark := func(b *openchoreov1alpha1.AgentReleaseBinding, t controller.ConditionType, ok bool, reason string) {
		if ok {
			controller.MarkTrueCondition(b, t, controller.ConditionReason(reason), reason)
		} else {
			controller.MarkFalseCondition(b, t, controller.ConditionReason(reason), reason)
		}
	}
	ready := func(b *openchoreov1alpha1.AgentReleaseBinding) metav1.Condition {
		setReadyCondition(b)
		for _, c := range b.Status.Conditions {
			if c.Type == string(ConditionReady) {
				return c
			}
		}
		return metav1.Condition{}
	}

	b := &openchoreov1alpha1.AgentReleaseBinding{}
	mark(b, ConditionReleaseSynced, true, "ReleaseSynced")
	mark(b, ConditionConnectionsResolved, true, "AllConnectionsResolved")
	mark(b, ConditionResourcesReady, true, "Ready")
	assert.Equal(t, metav1.ConditionTrue, ready(b).Status)

	mark(b, ConditionConnectionsResolved, false, "ConnectionsPending")
	c := ready(b)
	assert.Equal(t, metav1.ConditionFalse, c.Status)
	assert.Equal(t, "ConnectionsPending", c.Reason)

	b = &openchoreov1alpha1.AgentReleaseBinding{}
	mark(b, ConditionReleaseSynced, true, "ReleaseSynced")
	assert.Equal(t, "ResourcesProgressing", ready(b).Reason, "Ready waits for ResourcesReady")
}
