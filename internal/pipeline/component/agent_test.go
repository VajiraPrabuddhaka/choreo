// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package component

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/yaml"

	"github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/pipeline/component/context"
)

// agentTestType reads every part of the agent context: rules, templates, an
// embedded trait's binding and a post-render rule.
const agentTestType = `
metadata: {name: agent-service}
spec:
  workloadType: deployment
  traits:
    - kind: Trait
      name: agent-id
      instanceName: id
      parameters:
        agentId: ${metadata.agentNamespace + "/" + metadata.projectName + "/" + metadata.agentName + "@" + metadata.environmentName}
  preRenderValidations:
    - rule: ${agent.systemPrompt != "" && size(skills.items) == 1}
      message: "needs a prompt and one skill"
    - rule: ${agent.tools.mcp.all(t, size(t.tools) > 0)}
      message: "every MCP entry lists its tools"
    - rule: ${workload.endpoints.exists(name, ep, ep.protocol == "A2A")}
      message: "needs an A2A endpoint"
  postRenderValidations:
    - target: {group: "", version: v1, kind: ConfigMap}
      rule: ${skills.items.exists(s, s.ref == resource.data.skill)}
      message: "the ConfigMap names a pinned skill"
  resources:
    - id: config
      template:
        apiVersion: v1
        kind: ConfigMap
        metadata:
          name: ${metadata.name}
          namespace: ${metadata.namespace}
        data:
          prompt: ${agent.systemPrompt}
          skill: ${skills.items[0].ref}
          audiences: ${dependencies.items.map(d, d.audience).join(",")}
          roles: ${dependencies.items.map(d, d.role).join(",")}
          resolvedPorts: ${dependencies.items.filter(d, has(d.targetPort)).map(d, string(int(d.targetPort))).join(",")}
          a2a: ${dependencies.items.filter(d, has(d.agent)).map(d, d.agent).join(",")}
          origin: ${dependencies.items[0].url.origin}
          modelResourceType: ${agent.models.resources[0].resourceType}
          resourceAudience: ${dependencies.resources[0].audience}
          resourceOutput: ${dependencies.resources[0].outputs.baseUrl}
          envCount: ${string(size(dependencies.envVars))}
          a2aPorts: ${workload.endpoints.transformList(name, ep, ep.protocol == "A2A", string(int(ep.port))).join(",")}
`

// agentIDTrait checks that an Agent's metadata reaches a trait, and that the type's
// binding resolved to the Agent ID.
const agentIDTrait = `
- kind: Trait
  metadata: {name: agent-id}
  spec:
    parameters:
      openAPIV3Schema:
        type: object
        properties:
          agentId: {type: string}
    preRenderValidations:
      - rule: ${parameters.agentId == metadata.agentNamespace + "/" + metadata.projectName + "/" + metadata.agentName + "@" + metadata.environmentName}
        message: "the agentId binding did not resolve to the Agent ID"
`

func newAgentRenderInput(t *testing.T) *RenderInput {
	t.Helper()
	var agentType v1alpha1.ComponentType
	require.NoError(t, yaml.Unmarshal([]byte(agentTestType), &agentType))
	var traits []v1alpha1.Trait
	require.NoError(t, yaml.Unmarshal([]byte(agentIDTrait), &traits))

	md := postRenderTestMetadata()
	md.Name = "support-triage-development-f7981e9d"
	md.ComponentName = "support-triage"
	md.ComponentNamespace = "acme"
	md.ProjectName = "customer-support"
	md.EnvironmentName = "development"

	resolved := context.AgentDependencyItem{
		Namespace: "acme", Project: "ai-platform", Component: "claude-proxy", Endpoint: "anthropic",
		Visibility: "namespace", Role: context.DependencyRoleModel, OnBehalfOf: "self", Tools: []string{},
		Audience:   "acme/ai-platform/claude-proxy@development",
		EnvVars:    []context.EnvVarEntry{{Name: "ANTHROPIC_BASE_URL", Value: "http://claude-proxy.dp:8080"}},
		TargetPort: 8080,
		URL:        &context.DependencyURL{Scheme: "http", Origin: "http://claude-proxy.dp:8080"},
	}
	pending := context.AgentDependencyItem{
		Namespace: "acme", Project: "billing", Agent: "billing-agent", Endpoint: "a2a",
		Visibility: "namespace", Role: context.DependencyRoleSubAgent, OnBehalfOf: "self", Tools: []string{},
		Audience: "acme/billing/billing-agent@development", EnvVars: []context.EnvVarEntry{},
	}
	resource := context.AgentResourceDependencyItem{
		ResourceDependencyItem: context.ResourceDependencyItem{
			Ref:     "llama-3-70b",
			EnvVars: []context.EnvVarEntry{{Name: "OPENAI_BASE_URL", Value: "http://llama:8000/v1"}},
		},
		Role:     context.DependencyRoleModel,
		Audience: "acme/customer-support/llama-3-70b@development",
		Outputs:  map[string]string{"baseUrl": "http://llama:8000/v1"},
	}

	return &RenderInput{
		ComponentType: &agentType,
		Component:     &v1alpha1.Component{},
		Traits:        traits,
		Workload: &v1alpha1.Workload{Spec: v1alpha1.WorkloadSpec{WorkloadTemplateSpec: v1alpha1.WorkloadTemplateSpec{
			Container: v1alpha1.Container{Image: "agent@sha256:0123"},
			Endpoints: map[string]v1alpha1.WorkloadEndpoint{
				"a2a":     {Protocol: v1alpha1.EndpointProtocolA2A, Port: 8080},
				"metrics": {Protocol: v1alpha1.EndpointProtocolHTTP, Port: 9090},
			},
		}}},
		Environment:             &v1alpha1.Environment{},
		DataPlane:               &v1alpha1.DataPlane{},
		Metadata:                md,
		DependencyItems:         []context.ConnectionItem{resolved.ConnectionItem(), pending.ConnectionItem()},
		ResourceDependencyItems: []context.ResourceDependencyItem{resource.ResourceDependencyItem},
		AgentContext: &context.AgentContext{
			Metadata: context.AgentMetadata{AgentName: "support-triage", AgentNamespace: "acme"},
			Agent: context.AgentData{
				SystemPrompt: "Triage incoming support tickets.",
				Models: context.AgentModelsData{
					Resources: []context.AgentModelResourceData{{Ref: "llama-3-70b", ResourceType: "self-hosted-llm"}},
					Endpoints: []context.AgentModelEndpointData{},
				},
				Tools: context.AgentToolsData{
					MCP: []context.AgentMCPToolData{{Project: "support-platform", Component: "zendesk-mcp", Name: "mcp",
						Visibility: "namespace", Tools: []string{"search_tickets"}, OnBehalfOf: "caller"}},
					A2A: []context.AgentA2AToolData{},
				},
			},
			Skills: context.SkillsData{Items: []context.SkillData{{Name: "triage-rubric", Ref: "skills/triage-rubric@sha256:1111"}}},
			Dependencies: context.AgentDependencies{
				Items:     []context.AgentDependencyItem{resolved, pending},
				Resources: []context.AgentResourceDependencyItem{resource},
			},
		},
	}
}

func TestRender_AgentContext(t *testing.T) {
	out, err := NewPipeline().Render(t.Context(), newAgentRenderInput(t))
	require.NoError(t, err)
	require.Len(t, out.Resources, 1)

	cm := out.Resources[0]
	assert.Equal(t, "config", cm.TemplateID, "a base resource keeps the id of its template")
	data := cm.Resource["data"].(map[string]any)
	assert.Equal(t, "Triage incoming support tickets.", data["prompt"])
	assert.Equal(t, "skills/triage-rubric@sha256:1111", data["skill"])
	assert.Equal(t, "acme/ai-platform/claude-proxy@development,acme/billing/billing-agent@development", data["audiences"])
	assert.Equal(t, "model,subAgent", data["roles"])
	assert.Equal(t, "8080", data["resolvedPorts"], "an unresolved dependency has no targetPort")
	assert.Equal(t, "billing-agent", data["a2a"])
	assert.Equal(t, "http://claude-proxy.dp:8080", data["origin"])
	assert.Equal(t, "self-hosted-llm", data["modelResourceType"])
	assert.Equal(t, "acme/customer-support/llama-3-70b@development", data["resourceAudience"])
	assert.Equal(t, "http://llama:8000/v1", data["resourceOutput"])
	assert.Equal(t, "2", data["envCount"], "dependencies.envVars stays the merged list of the component context")
	assert.Equal(t, "8080", data["a2aPorts"], "a type finds the A2A endpoint by its protocol, whatever its name")

	md := out.Context["metadata"].(map[string]any)
	assert.Equal(t, "support-triage", md["agentName"])
	assert.Equal(t, "support-triage", md["componentName"], "the component fields stay")
}

func TestRender_AgentContextRules(t *testing.T) {
	t.Run("a pre-render rule on agent fields refuses", func(t *testing.T) {
		input := newAgentRenderInput(t)
		input.AgentContext.Agent.Tools.MCP[0].Tools = []string{}
		_, err := NewPipeline().Render(t.Context(), input)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "every MCP entry lists its tools")
	})

	t.Run("a pre-render rule on the protocol of an endpoint refuses", func(t *testing.T) {
		input := newAgentRenderInput(t)
		input.Workload.Spec.Endpoints["a2a"] = v1alpha1.WorkloadEndpoint{Protocol: v1alpha1.EndpointProtocolHTTP, Port: 8080}
		_, err := NewPipeline().Render(t.Context(), input)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "needs an A2A endpoint")
	})

	t.Run("a post-render rule reads the agent context", func(t *testing.T) {
		input := newAgentRenderInput(t)
		input.AgentContext.Skills.Items[0].Ref = "skills/other@sha256:2222"
		input.ComponentType.Spec.Resources[0].Template.Raw = []byte(`{"apiVersion":"v1","kind":"ConfigMap",
			"metadata":{"name":"${metadata.name}"},"data":{"skill":"unpinned"}}`)
		_, err := NewPipeline().Render(t.Context(), input)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "the ConfigMap names a pinned skill")
	})

	t.Run("a trait reads the Agent's metadata", func(t *testing.T) {
		input := newAgentRenderInput(t)
		input.AgentContext.Metadata.AgentNamespace = "elsewhere"
		input.ComponentType.Spec.Traits[0].Parameters.Raw = []byte(`{"agentId":"acme/customer-support/support-triage@development"}`)
		_, err := NewPipeline().Render(t.Context(), input)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "the agentId binding did not resolve to the Agent ID")
	})

	t.Run("a Component renders without the agent fields", func(t *testing.T) {
		input := newAgentRenderInput(t)
		input.AgentContext = nil
		_, err := NewPipeline().Render(t.Context(), input)
		require.Error(t, err, "the type reads agent fields, which a Component does not have")
	})
}

func TestEvaluateReadyWhen(t *testing.T) {
	out, err := NewPipeline().Render(t.Context(), newAgentRenderInput(t))
	require.NoError(t, err)
	p := NewPipeline()

	pool := func(status map[string]any) map[string]any {
		obj := map[string]any{
			"metadata": map[string]any{"name": "pool", "generation": float64(2)},
			"spec":     map[string]any{"replicas": float64(2)},
		}
		if status != nil {
			obj["status"] = status
		}
		return map[string]any{"pool": obj}
	}
	const expr = `${has(applied.pool.status) && has(applied.pool.status.observedGeneration)
		&& applied.pool.status.observedGeneration == applied.pool.metadata.generation
		&& (applied.pool.spec.replicas == 0
		    || (has(applied.pool.status.readyReplicas) && applied.pool.status.readyReplicas >= applied.pool.spec.replicas))}
`

	ready, err := p.EvaluateReadyWhen(t.Context(), out.Context, pool(map[string]any{"observedGeneration": float64(2), "readyReplicas": float64(2)}), expr)
	require.NoError(t, err)
	assert.True(t, ready)

	ready, err = p.EvaluateReadyWhen(t.Context(), out.Context, pool(map[string]any{"observedGeneration": float64(1), "readyReplicas": float64(2)}), expr)
	require.NoError(t, err)
	assert.False(t, ready, "the pool's controller has not seen the latest spec")

	ready, err = p.EvaluateReadyWhen(t.Context(), out.Context, pool(nil), expr)
	require.NoError(t, err)
	assert.False(t, ready, "an object without status is not ready")

	_, err = p.EvaluateReadyWhen(t.Context(), out.Context, map[string]any{}, `${applied.pool.status.readyReplicas > 0}`)
	assert.Error(t, err, "an object that is not applied yet cannot be evaluated")

	ready, err = p.EvaluateReadyWhen(t.Context(), out.Context, pool(nil),
		`${metadata.agentName == "support-triage" && environmentConfigs == {} && parameters == {}}`)
	require.NoError(t, err)
	assert.True(t, ready, "readyWhen reads metadata, parameters and environmentConfigs")

	_, err = p.EvaluateReadyWhen(t.Context(), out.Context, pool(nil), `${workload.container.image != ""}`)
	assert.Error(t, err, "readyWhen cannot read workload")

	_, err = p.EvaluateReadyWhen(t.Context(), out.Context, pool(nil), `${"yes"}`)
	assert.Error(t, err, "readyWhen must be a boolean")
}
