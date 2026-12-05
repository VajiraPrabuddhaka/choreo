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
    - rule: ${agent.systemPrompt != "" && size(workspace.volumes) == 1}
      message: "needs a prompt and one workspace volume"
    - rule: ${agent.tools.mcp.all(t, size(t.tools) > 0)}
      message: "every MCP entry lists its tools"
    - rule: ${workload.endpoints.exists(name, ep, ep.protocol == "A2A")}
      message: "needs an A2A endpoint"
  postRenderValidations:
    - target: {group: "", version: v1, kind: ConfigMap}
      rule: ${workspace.volumes.exists(v, v.type == "skill" && v.parameters.image == resource.data.skill)}
      message: "the ConfigMap names a skill of the workspace"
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
          skill: ${workspace.volumes[0].parameters.image}
          audiences: ${(agent.models.endpoints.map(m, m.audience) + agent.tools.mcp.map(t, t.audience) + agent.tools.a2a.map(a, a.audience)).join(",")}
          resolvedPorts: ${agent.models.endpoints.filter(m, has(m.targetPort)).map(m, string(int(m.targetPort))).join(",")}
          unresolved: ${agent.tools.a2a.filter(a, !has(a.url)).map(a, a.agent + "/" + a.endpoint).join(",")}
          origin: ${agent.models.endpoints[0].url.origin}
          mcp: ${agent.tools.mcp.map(t, t.url.origin + t.url.path + "#" + t.tools.join("+")).join(",")}
          modelResourceType: ${agent.models.resources[0].resourceType}
          readyModels: ${agent.models.resources.filter(r, r.ready).map(r, r.audience + "=" + r.outputs.baseUrl).join(",")}
          pendingModels: ${agent.models.resources.filter(r, !r.ready).map(r, r.ref + ":" + string(size(r.outputs))).join(",")}
          ownItems: ${dependencies.items.map(d, d.component + "/" + d.endpoint + "@" + d.audience + ":" + string(int(d.targetPort))).join(",")}
          ownResources: ${dependencies.resources.map(r, r.ref + "=" + r.outputs.dsn).join(",")}
          envCount: ${string(size(dependencies.envVars))}
          envNames: ${dependencies.toContainerEnvs().map(e, e.name).join(",")}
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

	model := context.AgentModelEndpointData{
		Project: "ai-platform", Component: "claude-proxy", Endpoint: "anthropic", Visibility: "namespace",
		EnvBindings: context.ConnectionEnvBindingsData{Address: "ANTHROPIC_BASE_URL"},
		ResolvedEndpoint: context.ResolvedEndpoint{
			Namespace:  "acme",
			Audience:   "acme/ai-platform/claude-proxy@development",
			EnvVars:    []context.EnvVarEntry{{Name: "ANTHROPIC_BASE_URL", Value: "http://claude-proxy.dp:8080"}},
			TargetPort: 8080,
			URL:        &context.DependencyURL{Scheme: "http", Origin: "http://claude-proxy.dp:8080"},
		},
	}
	mcp := context.AgentMCPToolData{
		Project: "support-platform", Component: "zendesk-mcp", Endpoint: "mcp", Visibility: "namespace",
		EnvBindings: context.ConnectionEnvBindingsData{Address: "ZENDESK_MCP_URL"},
		Tools:       []string{"search_tickets"},
		ResolvedEndpoint: context.ResolvedEndpoint{
			Namespace:  "acme",
			Audience:   "acme/support-platform/zendesk-mcp@development",
			EnvVars:    []context.EnvVarEntry{{Name: "ZENDESK_MCP_URL", Value: "http://zendesk-mcp.dp:9000/mcp"}},
			TargetPort: 9000,
			URL:        &context.DependencyURL{Scheme: "http", Origin: "http://zendesk-mcp.dp:9000", Path: "/mcp"},
		},
	}
	// An agent that does not resolve yet: the entry is there, without its address.
	pending := context.AgentA2AToolData{
		Project: "billing", Agent: "billing-agent", Endpoint: "a2a", Visibility: "namespace",
		ResolvedEndpoint: context.ResolvedEndpoint{
			Namespace: "acme", Audience: "acme/billing/billing-agent@development", EnvVars: []context.EnvVarEntry{},
		},
	}
	readyModel := context.AgentModelResourceData{
		Ref: "llama-3-70b", ResourceType: "self-hosted-llm",
		EnvBindings:  map[string]string{"baseUrl": "OPENAI_BASE_URL"},
		Ready:        true,
		Audience:     "acme/customer-support/llama-3-70b@development",
		Outputs:      map[string]string{"baseUrl": "http://llama:8000/v1"},
		EnvVars:      []context.EnvVarEntry{{Name: "OPENAI_BASE_URL", Value: "http://llama:8000/v1"}},
		VolumeMounts: []context.VolumeMountEntry{}, Volumes: []context.VolumeEntry{},
	}
	// A model Resource that is not ready: the entry is there, without its outputs.
	pendingModel := context.AgentModelResourceData{
		Ref: "mistral-large", ResourceType: "self-hosted-llm",
		Audience: "acme/customer-support/mistral-large@development",
		Outputs:  map[string]string{}, EnvVars: []context.EnvVarEntry{},
		VolumeMounts: []context.VolumeMountEntry{}, Volumes: []context.VolumeEntry{},
	}
	// The workload's own dependencies, which are all that dependencies.items and
	// dependencies.resources hold.
	ownItem := context.AgentDependencyItem{
		Project: "customer-support", Component: "ticket-db-proxy", Endpoint: "sql", Visibility: "project",
		ResolvedEndpoint: context.ResolvedEndpoint{
			Namespace:  "acme",
			Audience:   "acme/customer-support/ticket-db-proxy@development",
			EnvVars:    []context.EnvVarEntry{{Name: "TICKET_DB_URL", Value: "http://ticket-db-proxy.dp:5432"}},
			TargetPort: 5432,
			URL:        &context.DependencyURL{Scheme: "http", Origin: "http://ticket-db-proxy.dp:5432"},
		},
	}
	ownResource := context.AgentResourceDependencyItem{
		ResourceDependencyItem: context.ResourceDependencyItem{
			Ref:     "ticket-cache",
			EnvVars: []context.EnvVarEntry{{Name: "CACHE_DSN", Value: "redis://cache:6379"}},
		},
		Audience: "acme/customer-support/ticket-cache@development",
		Outputs:  map[string]string{"dsn": "redis://cache:6379"},
	}
	connection := func(project, component, endpoint string, envVars []context.EnvVarEntry) context.ConnectionItem {
		return context.ConnectionItem{Namespace: "acme", Project: project, Component: component, Endpoint: endpoint,
			Visibility: "namespace", EnvVars: envVars}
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
		Environment: &v1alpha1.Environment{},
		DataPlane:   &v1alpha1.DataPlane{},
		Metadata:    md,
		// Every dependency reaches the merged lists, those of the models and tools included.
		DependencyItems: []context.ConnectionItem{
			connection(model.Project, model.Component, model.Endpoint, model.EnvVars),
			connection(mcp.Project, mcp.Component, mcp.Endpoint, mcp.EnvVars),
			connection(pending.Project, pending.Agent, pending.Endpoint, pending.EnvVars),
			connection(ownItem.Project, ownItem.Component, ownItem.Endpoint, ownItem.EnvVars),
		},
		ResourceDependencyItems: []context.ResourceDependencyItem{
			{Ref: readyModel.Ref, EnvVars: readyModel.EnvVars},
			ownResource.ResourceDependencyItem,
		},
		AgentContext: &context.AgentContext{
			Metadata: context.AgentMetadata{AgentName: "support-triage", AgentNamespace: "acme"},
			Agent: context.AgentData{
				SystemPrompt: "Triage incoming support tickets.",
				Models: context.AgentModelsData{
					Resources: []context.AgentModelResourceData{readyModel, pendingModel},
					Endpoints: []context.AgentModelEndpointData{model},
				},
				Tools: context.AgentToolsData{
					MCP: []context.AgentMCPToolData{mcp},
					A2A: []context.AgentA2AToolData{pending},
				},
			},
			Workspace: context.WorkspaceData{Volumes: []context.WorkspaceVolumeData{{
				Name: "triage-rubric", Type: "skill", Parameters: map[string]any{"image": "skills/triage-rubric@sha256:1111"},
			}}},
			Dependencies: context.AgentDependencies{
				Items:     []context.AgentDependencyItem{ownItem},
				Resources: []context.AgentResourceDependencyItem{ownResource},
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
	assert.Equal(t, "acme/ai-platform/claude-proxy@development,acme/support-platform/zendesk-mcp@development,"+
		"acme/billing/billing-agent@development", data["audiences"], "an entry under agent holds its audience")
	assert.Equal(t, "8080", data["resolvedPorts"])
	assert.Equal(t, "billing-agent/a2a", data["unresolved"], "an entry that does not resolve yet has no url")
	assert.Equal(t, "http://claude-proxy.dp:8080", data["origin"])
	assert.Equal(t, "http://zendesk-mcp.dp:9000/mcp#search_tickets", data["mcp"],
		"an MCP entry holds its address next to the tools that the Agent lists")
	assert.Equal(t, "self-hosted-llm", data["modelResourceType"])
	assert.Equal(t, "acme/customer-support/llama-3-70b@development=http://llama:8000/v1", data["readyModels"])
	assert.Equal(t, "mistral-large:0", data["pendingModels"], "a model Resource that is not ready stays, without outputs")
	assert.Equal(t, "ticket-db-proxy/sql@acme/customer-support/ticket-db-proxy@development:5432", data["ownItems"],
		"dependencies.items holds the workload's own dependencies alone")
	assert.Equal(t, "ticket-cache=redis://cache:6379", data["ownResources"],
		"dependencies.resources holds the workload's own Resources alone")
	assert.Equal(t, "5", data["envCount"], "dependencies.envVars stays the merged list of every dependency")
	assert.Equal(t, "ANTHROPIC_BASE_URL,ZENDESK_MCP_URL,TICKET_DB_URL,OPENAI_BASE_URL,CACHE_DSN", data["envNames"],
		"toContainerEnvs gives the env vars of the models and the tools too")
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
		input.AgentContext.Workspace.Volumes[0].Parameters["image"] = "skills/other@sha256:2222"
		input.ComponentType.Spec.Resources[0].Template.Raw = []byte(`{"apiVersion":"v1","kind":"ConfigMap",
			"metadata":{"name":"${metadata.name}"},"data":{"skill":"unpinned"}}`)
		_, err := NewPipeline().Render(t.Context(), input)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "the ConfigMap names a skill of the workspace")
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
