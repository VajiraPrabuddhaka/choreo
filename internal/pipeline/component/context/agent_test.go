// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package context

import (
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMergeContext(t *testing.T) {
	dst := map[string]any{
		"metadata":     map[string]any{"name": "a", "componentName": "c"},
		"dependencies": map[string]any{"items": []any{"old"}, "envVars": []any{"e"}},
		"workload":     map[string]any{"container": map[string]any{"image": "i"}},
	}
	src := map[string]any{
		"metadata":     map[string]any{"agentName": "x"},
		"dependencies": map[string]any{"items": []any{"new1", "new2"}},
		"agent":        map[string]any{"systemPrompt": "p"},
	}
	MergeContext(dst, src)

	assert.Equal(t, map[string]any{"name": "a", "componentName": "c", "agentName": "x"}, dst["metadata"], "maps merge key by key")
	assert.Equal(t, []any{"new1", "new2"}, dst["dependencies"].(map[string]any)["items"], "a list replaces")
	assert.Equal(t, []any{"e"}, dst["dependencies"].(map[string]any)["envVars"], "keys absent from src stay")
	assert.Equal(t, map[string]any{"systemPrompt": "p"}, dst["agent"], "new keys are added")
	assert.Equal(t, "i", dst["workload"].(map[string]any)["container"].(map[string]any)["image"])
}

// TestAgentContextJSON pins the keys that templates read.
func TestAgentContextJSON(t *testing.T) {
	resolved := ResolvedEndpoint{
		Namespace: "acme", Audience: "acme/p/zendesk-mcp@development",
		EnvVars:    []EnvVarEntry{{Name: "ZENDESK_MCP_URL", Value: "http://z:9000/mcp"}},
		TargetPort: 9000, URL: &DependencyURL{Scheme: "http", Origin: "http://z:9000", Path: "/mcp"},
	}
	pending := ResolvedEndpoint{Namespace: "acme", Audience: "acme/billing/billing-agent@development", EnvVars: []EnvVarEntry{}}
	ac := &AgentContext{
		Metadata: AgentMetadata{AgentName: "support-triage", AgentNamespace: "acme"},
		Agent: AgentData{
			SystemPrompt: "p",
			Models: AgentModelsData{
				Resources: []AgentModelResourceData{{
					Ref: "llama", ResourceType: "self-hosted-llm", Ready: true, Audience: "a",
					Outputs: map[string]string{"baseUrl": "u"}, EnvVars: []EnvVarEntry{},
					VolumeMounts: []VolumeMountEntry{}, Volumes: []VolumeEntry{},
				}},
				Endpoints: []AgentModelEndpointData{{Project: "ai-platform", Component: "claude-proxy", Endpoint: "anthropic", Visibility: "namespace",
					EnvBindings: ConnectionEnvBindingsData{Address: "ANTHROPIC_BASE_URL"}, ResolvedEndpoint: pending}},
			},
			Tools: AgentToolsData{
				MCP: []AgentMCPToolData{{Project: "p", Component: "zendesk-mcp", Endpoint: "mcp", Visibility: "namespace",
					Tools: []string{"t"}, ResolvedEndpoint: resolved}},
				A2A: []AgentA2AToolData{{Project: "billing", Agent: "billing-agent", Endpoint: "a2a", Visibility: "namespace",
					ResolvedEndpoint: pending}},
			},
		},
		Workspace: WorkspaceData{Volumes: []WorkspaceVolumeData{{
			Name: "s", Type: "skill", Parameters: map[string]any{"image": "r@sha256:1"},
		}}},
		Dependencies: AgentDependencies{
			Items: []AgentDependencyItem{{Project: "p", Component: "db-proxy", Endpoint: "sql", Visibility: "project",
				ResolvedEndpoint: pending}},
			Resources: []AgentResourceDependencyItem{{
				ResourceDependencyItem: ResourceDependencyItem{Ref: "cache"},
				Audience:               "a", Outputs: map[string]string{"dsn": "u"},
			}},
		},
	}
	m := ac.ToMap()
	agent := m["agent"].(map[string]any)
	models := agent["models"].(map[string]any)
	tools := agent["tools"].(map[string]any)

	// An entry holds what the Agent wrote and what the binding resolved, side by side.
	mcp := tools["mcp"].([]any)[0].(map[string]any)
	for _, k := range []string{"project", "component", "endpoint", "visibility", "envBindings", "tools",
		"namespace", "audience", "envVars", "targetPort", "url"} {
		assert.Contains(t, mcp, k)
	}
	assert.Equal(t, []any{"t"}, mcp["tools"])
	assert.Equal(t, "http://z:9000", mcp["url"].(map[string]any)["origin"])
	assert.NotContains(t, mcp, "name", "the endpoint of the target is in endpoint")
	assert.NotContains(t, mcp, "role", "the list an entry is in says what it is")

	a2a := tools["a2a"].([]any)[0].(map[string]any)
	assert.Equal(t, "billing-agent", a2a["agent"])
	assert.NotContains(t, a2a, "component", "an agent target has agent in place of component")
	assert.NotContains(t, a2a, "targetPort", "an entry that is not resolved has no targetPort")
	assert.NotContains(t, a2a, "url", "an entry that is not resolved has no url")
	for _, k := range []string{"project", "endpoint", "visibility", "envBindings", "namespace", "audience", "envVars"} {
		assert.Contains(t, a2a, k)
	}

	endpoint := models["endpoints"].([]any)[0].(map[string]any)
	for _, k := range []string{"project", "component", "endpoint", "visibility", "envBindings", "namespace", "audience", "envVars"} {
		assert.Contains(t, endpoint, k)
	}

	model := models["resources"].([]any)[0].(map[string]any)
	assert.Equal(t, "self-hosted-llm", model["resourceType"])
	assert.Equal(t, true, model["ready"])
	for _, k := range []string{"ref", "resourceType", "ready", "audience", "outputs", "envVars", "volumeMounts", "volumes"} {
		assert.Contains(t, model, k)
	}

	// dependencies holds the workload's own, with the fields of a component's.
	item := m["dependencies"].(map[string]any)["items"].([]any)[0].(map[string]any)
	for name := range jsonFieldNames(reflect.TypeFor[ConnectionItem]()) {
		assert.Contains(t, item, name, "an item keeps the fields of a component's item")
	}
	assert.Contains(t, item, "audience")
	assert.NotContains(t, item, "role")
	resource := m["dependencies"].(map[string]any)["resources"].([]any)[0].(map[string]any)
	for _, k := range []string{"ref", "envVars", "volumeMounts", "volumes", "audience", "outputs"} {
		assert.Contains(t, resource, k, "the fields of ResourceDependencyItem are promoted")
	}
	assert.NotContains(t, resource, "role")

	volume := m["workspace"].(map[string]any)["volumes"].([]any)[0].(map[string]any)
	assert.Equal(t, "skill", volume["type"])
	assert.Equal(t, "r@sha256:1", volume["parameters"].(map[string]any)["image"])

	assert.Equal(t, map[string]any{"metadata": map[string]any{"agentName": "support-triage", "agentNamespace": "acme"}}, ac.MetadataMap())
}

// jsonFieldNames returns the JSON names of the fields of a struct.
func jsonFieldNames(typ reflect.Type) map[string]bool {
	names := map[string]bool{}
	for i := 0; i < typ.NumField(); i++ {
		name, _, _ := strings.Cut(typ.Field(i).Tag.Get("json"), ",")
		names[name] = true
	}
	return names
}

// TestAgentTypeContextCoversComponentContext keeps the admission view of an agent
// type in step with the component context: every field a ComponentType can read, an
// AgentType can read too.
func TestAgentTypeContextCoversComponentContext(t *testing.T) {
	jsonNames := jsonFieldNames
	agentFields := jsonNames(reflect.TypeFor[AgentTypeContext]())
	for name := range jsonNames(reflect.TypeFor[ComponentContext]()) {
		assert.True(t, agentFields[name], "AgentTypeContext is missing %q of ComponentContext", name)
	}
	for _, name := range []string{"agent", "workspace"} {
		assert.True(t, agentFields[name], "AgentTypeContext is missing %q", name)
	}

	// The agent dependencies hold every list of the component dependencies.
	depFields := jsonNames(reflect.TypeFor[AgentTypeDependencies]())
	for name := range jsonNames(reflect.TypeFor[ConnectionsContextData]()) {
		require.True(t, depFields[name], "AgentTypeDependencies is missing %q", name)
	}
}
