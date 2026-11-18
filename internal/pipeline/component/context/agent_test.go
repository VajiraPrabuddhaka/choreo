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

// TestAgentContextJSON pins the keys that templates read, which are the keys of the
// design's AgentContext.
func TestAgentContextJSON(t *testing.T) {
	ac := &AgentContext{
		Metadata: AgentMetadata{AgentName: "support-triage", AgentNamespace: "acme"},
		Agent: AgentData{
			SystemPrompt: "p",
			Models: AgentModelsData{
				Resources: []AgentModelResourceData{{Ref: "llama", ResourceType: "self-hosted-llm"}},
				Endpoints: []AgentModelEndpointData{{Project: "ai-platform", Component: "claude-proxy", Name: "anthropic", Visibility: "namespace",
					EnvBindings: ConnectionEnvBindingsData{Address: "ANTHROPIC_BASE_URL"}}},
			},
			Tools: AgentToolsData{
				MCP: []AgentMCPToolData{{Project: "p", Component: "zendesk-mcp", Name: "mcp", Visibility: "namespace", Tools: []string{"t"}, OnBehalfOf: "caller"}},
				A2A: []AgentA2AToolData{{Project: "billing", Agent: "billing-agent", Name: "a2a", Visibility: "namespace", OnBehalfOf: "self"}},
			},
		},
		Skills: SkillsData{Items: []SkillData{{Name: "s", Ref: "r@sha256:1", HasScripts: true}}},
		Dependencies: AgentDependencies{
			Items: []AgentDependencyItem{
				{Namespace: "acme", Project: "billing", Agent: "billing-agent", Endpoint: "a2a", Visibility: "namespace",
					EnvVars: []EnvVarEntry{}, Role: DependencyRoleSubAgent, Audience: "acme/billing/billing-agent@development",
					OnBehalfOf: "self", Tools: []string{}},
			},
			Resources: []AgentResourceDependencyItem{{
				ResourceDependencyItem: ResourceDependencyItem{Ref: "llama"},
				Role:                   DependencyRoleModel, Audience: "a", Outputs: map[string]string{"baseUrl": "u"},
			}},
		},
	}
	m := ac.ToMap()

	item := m["dependencies"].(map[string]any)["items"].([]any)[0].(map[string]any)
	assert.Equal(t, "billing-agent", item["agent"])
	assert.NotContains(t, item, "component", "an agent target has agent in place of component")
	assert.NotContains(t, item, "targetPort", "an unresolved item has no targetPort")
	assert.NotContains(t, item, "url", "an unresolved item has no url")
	for _, k := range []string{"namespace", "project", "endpoint", "visibility", "envVars", "role", "audience", "onBehalfOf", "tools"} {
		assert.Contains(t, item, k)
	}

	resource := m["dependencies"].(map[string]any)["resources"].([]any)[0].(map[string]any)
	for _, k := range []string{"ref", "envVars", "volumeMounts", "volumes", "role", "audience", "outputs"} {
		assert.Contains(t, resource, k, "the fields of ResourceDependencyItem are promoted")
	}

	agent := m["agent"].(map[string]any)
	assert.Equal(t, "self-hosted-llm", agent["models"].(map[string]any)["resources"].([]any)[0].(map[string]any)["resourceType"])
	mcp := agent["tools"].(map[string]any)["mcp"].([]any)[0].(map[string]any)
	assert.Equal(t, "caller", mcp["onBehalfOf"])
	assert.Equal(t, []any{"t"}, mcp["tools"])
	assert.Equal(t, true, m["skills"].(map[string]any)["items"].([]any)[0].(map[string]any)["hasScripts"])

	assert.Equal(t, map[string]any{"metadata": map[string]any{"agentName": "support-triage", "agentNamespace": "acme"}}, ac.MetadataMap())
}

func TestAgentDependencyItem_ConnectionItem(t *testing.T) {
	a := AgentDependencyItem{Namespace: "acme", Project: "billing", Agent: "billing-agent", Endpoint: "a2a", Visibility: "namespace",
		EnvVars: []EnvVarEntry{{Name: "BILLING_AGENT_URL", Value: "http://b"}}}
	c := a.ConnectionItem()
	assert.Equal(t, "billing-agent", c.Component, "an agent target is named in component for the merged lists")
	assert.Equal(t, a.EnvVars, c.EnvVars)
}

// TestAgentTypeContextCoversComponentContext keeps the admission view of an agent
// type in step with the component context: every field a ComponentType can read, an
// AgentType can read too.
func TestAgentTypeContextCoversComponentContext(t *testing.T) {
	jsonNames := func(typ reflect.Type) map[string]bool {
		names := map[string]bool{}
		for i := 0; i < typ.NumField(); i++ {
			name, _, _ := strings.Cut(typ.Field(i).Tag.Get("json"), ",")
			names[name] = true
		}
		return names
	}
	agentFields := jsonNames(reflect.TypeFor[AgentTypeContext]())
	for name := range jsonNames(reflect.TypeFor[ComponentContext]()) {
		assert.True(t, agentFields[name], "AgentTypeContext is missing %q of ComponentContext", name)
	}
	for _, name := range []string{"agent", "skills"} {
		assert.True(t, agentFields[name], "AgentTypeContext is missing %q", name)
	}

	// The agent dependencies hold every list of the component dependencies.
	depFields := jsonNames(reflect.TypeFor[AgentTypeDependencies]())
	for name := range jsonNames(reflect.TypeFor[ConnectionsContextData]()) {
		require.True(t, depFields[name], "AgentTypeDependencies is missing %q", name)
	}
}
