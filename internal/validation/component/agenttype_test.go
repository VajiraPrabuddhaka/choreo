// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package component

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/util/validation/field"
	"sigs.k8s.io/yaml"

	"github.com/openchoreo/openchoreo/api/v1alpha1"
)

// validAgentType reads the context that an Agent adds, in templates, rules and a
// readyWhen.
const validAgentType = `
workloadType: deployment
parameters:
  openAPIV3Schema:
    type: object
    properties:
      maxTurns: {type: integer, default: 10}
environmentConfigs:
  openAPIV3Schema:
    type: object
    properties:
      replicas: {type: integer, default: 1}
preRenderValidations:
  - rule: ${agent.?systemPrompt.orValue("") != "" && size(agent.models.resources) + size(agent.models.endpoints) > 0}
    message: "needs a prompt and a model"
  - rule: ${agent.models.resources.all(r, r.resourceType == "self-hosted-llm") && agent.tools.mcp.all(t, size(t.tools) > 0)}
    message: "allowed models and tool lists"
  - rule: ${workspace.volumes.all(v, v.type == "skill" && has(v.parameters.image)) && agent.tools.a2a.all(a, a.visibility == "project")}
    message: "skill volumes with an image only, agents of the project only"
  - rule: ${workload.endpoints.exists(name, ep, ep.protocol == "A2A")}
    message: "needs an A2A endpoint"
postRenderValidations:
  - target: {group: apps, version: v1, kind: Deployment}
    rule: ${resource.metadata.name == metadata.name && agent.tools.mcp.all(t, t.audience != "") && dependencies.items.all(d, d.audience != "")}
    message: "the agent's own Deployment"
resources:
  - id: deployment
    readyWhen: ${applied.deployment.status.?readyReplicas.orValue(0) >= environmentConfigs.replicas}
    template:
      apiVersion: apps/v1
      kind: Deployment
      metadata:
        name: ${metadata.name}
        namespace: ${metadata.namespace}
      spec:
        replicas: ${environmentConfigs.replicas}
        template:
          spec:
            containers:
              - name: main
                image: ${workload.container.image}
                env: |
                  ${dyn(dependencies.toContainerEnvs()) + [
                    {"name": "AGENT_ID", "value": metadata.agentNamespace + "/" + metadata.projectName + "/" + metadata.agentName + "@" + metadata.environmentName},
                    {"name": "AGENT_MAX_TURNS", "value": string(int(parameters.maxTurns))}]}
  - id: egress
    template:
      apiVersion: networking.k8s.io/v1
      kind: NetworkPolicy
      metadata:
        name: ${metadata.name}-egress
      spec:
        egress: |
          ${(agent.models.endpoints.filter(m, has(m.targetPort)).map(m, {"pods": {"openchoreo.dev/component": m.component}, "port": m.targetPort})
              + agent.tools.mcp.filter(t, has(t.targetPort)).map(t, {"pods": {"openchoreo.dev/component": t.component}, "port": t.targetPort})
              + agent.tools.a2a.filter(a, has(a.targetPort)).map(a, {"pods": {"openchoreo.dev/agent": a.agent}, "port": a.targetPort})
              + dependencies.items.filter(d, has(d.targetPort)).map(d, {"pods": {"openchoreo.dev/component": d.component}, "port": d.targetPort}))
            .map(target, {"to": [{"podSelector": {"matchLabels": target.pods}}], "ports": [{"protocol": "TCP", "port": target.port}]})
            + (agent.models.resources.filter(r, r.ready).map(r, r.ref) + dependencies.resources.map(r, r.ref))
              .map(ref, {"to": [{"podSelector": {"matchLabels": {"openchoreo.dev/resource": ref}}}]})}
  - id: prompt
    template:
      apiVersion: v1
      kind: ConfigMap
      metadata:
        name: ${metadata.name}-prompt
      data:
        system-prompt.md: ${agent.systemPrompt}
        origins: ${agent.tools.mcp.filter(t, has(t.url)).map(t, t.url.origin + t.url.path).join(",")}
        endpoints: ${agent.tools.a2a.map(a, a.agent + "/" + a.endpoint + ":" + a.audience).join(",")}
        models: ${agent.models.resources.filter(r, r.ready).map(r, r.audience + "=" + r.outputs.baseUrl).join(",")}
        outputs: ${dependencies.resources.map(r, r.audience + "=" + r.outputs.dsn).join(",")}
        a2a: ${workload.endpoints.?a2a.?protocol.orValue("")}
`

func parseAgentTypeSpec(t *testing.T, doc string) *v1alpha1.AgentTypeSpec {
	t.Helper()
	spec := &v1alpha1.AgentTypeSpec{}
	require.NoError(t, yaml.UnmarshalStrict([]byte(doc), spec))
	return spec
}

func TestValidateAgentTypeSpec_AgentContext(t *testing.T) {
	spec := parseAgentTypeSpec(t, validAgentType)
	errs := ValidateAgentTypeSpec(spec, field.NewPath("spec"))
	assert.Empty(t, errs, "a type that reads the agent context passes admission")
}

func TestValidateAgentTypeSpec_RefusesUnknownContext(t *testing.T) {
	cases := map[string]struct {
		replace, with string
		want          string
	}{
		"an unknown agent field": {
			replace: `agent.?systemPrompt.orValue("") != ""`, with: `agent.prompt != ""`,
			want: "preRenderValidations[0].rule",
		},
		"an unknown dependency field": {
			replace: `d.audience != ""`, with: `d.token != ""`,
			want: "postRenderValidations[0].rule",
		},
		"a role on a dependency": {
			replace: `d.audience != ""`, with: `d.role != ""`,
			want: "postRenderValidations[0].rule",
		},
		"an unknown field of a resolved entry": {
			replace: `t.audience != ""`, with: `t.token != ""`,
			want: "postRenderValidations[0].rule",
		},
		"the old name of the endpoint of an entry": {
			replace: `a.agent + "/" + a.endpoint`, with: `a.agent + "/" + a.name`,
			want: "resources[2].template",
		},
		"an unknown endpoint field": {
			replace: `ep.protocol == "A2A"`, with: `ep.transport == "A2A"`,
			want: "preRenderValidations[3].rule",
		},
		"a readyWhen that reads the workload": {
			replace: `${applied.deployment.status.?readyReplicas.orValue(0) >= environmentConfigs.replicas}`,
			with:    `${workload.container.image != ""}`,
			want:    "resources[0].readyWhen",
		},
		"a readyWhen that is not a boolean": {
			replace: `${applied.deployment.status.?readyReplicas.orValue(0) >= environmentConfigs.replicas}`,
			with:    `${metadata.agentName}`,
			want:    "resources[0].readyWhen",
		},
		"a readyWhen that reads the agent's entries": {
			replace: `${applied.deployment.status.?readyReplicas.orValue(0) >= environmentConfigs.replicas}`,
			with:    `${size(workspace.volumes) > 0}`,
			want:    "resources[0].readyWhen",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			require.Contains(t, validAgentType, tc.replace)
			spec := parseAgentTypeSpec(t, strings.Replace(validAgentType, tc.replace, tc.with, 1))
			errs := ValidateAgentTypeSpec(spec, field.NewPath("spec"))
			require.NotEmpty(t, errs)
			assert.Contains(t, errs.ToAggregate().Error(), tc.want)
		})
	}
}

func TestValidateAgentTypeSpec_ComponentTypeCannotReadAgentContext(t *testing.T) {
	ct := &v1alpha1.ComponentType{Spec: parseAgentTypeSpec(t, validAgentType).ToComponentTypeSpec()}
	errs := ValidateComponentTypeResourcesWithSchema(ct, nil, nil)
	assert.NotEmpty(t, errs, "the agent fields are not part of a ComponentType's context")
}

func resourceDoc(id, apiVersion, kind, readyWhen string) string {
	doc := "  - id: " + id + "\n"
	if readyWhen != "" {
		doc += "    readyWhen: ${" + readyWhen + "}\n"
	}
	return doc + "    template: {apiVersion: " + apiVersion + ", kind: " + kind + ", metadata: {name: x}}\n"
}

func TestValidateAgentWorkloadResources(t *testing.T) {
	cases := map[string]struct {
		workloadType string
		resources    string
		want         string // substring of the error, or "" for none
	}{
		"deployment type with its Deployment": {
			workloadType: "deployment",
			resources:    resourceDoc("deployment", "apps/v1", "Deployment", "") + resourceDoc("svc", "v1", "Service", ""),
		},
		"deployment type with a second workload": {
			workloadType: "deployment",
			resources:    resourceDoc("deployment", "apps/v1", "Deployment", "") + resourceDoc("db", "apps/v1", "StatefulSet", ""),
			want:         "does not match the declared workloadType",
		},
		"deployment type whose deployment id is not the Deployment": {
			workloadType: "deployment",
			resources:    resourceDoc("deployment", "v1", "ConfigMap", "") + resourceDoc("main", "apps/v1", "Deployment", ""),
			want:         "the resource with the id deployment must be the Deployment of the agent",
		},
		"agent-sandbox type with its pool": {
			workloadType: "agent-sandbox",
			resources: resourceDoc("template", "extensions.agents.x-k8s.io/v1beta1", "SandboxTemplate", "") +
				resourceDoc("pool", "extensions.agents.x-k8s.io/v1beta1", "SandboxWarmPool", "has(applied.pool.status)"),
		},
		"agent-sandbox type with a Deployment": {
			workloadType: "agent-sandbox",
			resources: resourceDoc("pool", "extensions.agents.x-k8s.io/v1beta1", "SandboxWarmPool", "true") +
				resourceDoc("extra", "apps/v1", "Deployment", ""),
			want: "must not render a Kubernetes workload",
		},
		"agent-substrate type with a kind named Job in another group": {
			workloadType: "agent-substrate",
			resources:    resourceDoc("job", "example.dev/v1", "Job", "true"),
		},
		"agent-substrate type without readyWhen": {
			workloadType: "agent-substrate",
			resources:    resourceDoc("agent", "api.kagent.dev/v1alpha3", "Agent", ""),
			want:         "needs at least one resource with readyWhen",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var resources []v1alpha1.AgentResourceTemplate
			require.NoError(t, yaml.Unmarshal([]byte(tc.resources), &resources))
			errs := ValidateAgentWorkloadResources(tc.workloadType, resources, field.NewPath("spec", "resources"))
			if tc.want == "" {
				assert.Empty(t, errs)
				return
			}
			require.NotEmpty(t, errs)
			assert.Contains(t, errs.ToAggregate().Error(), tc.want)
		})
	}
}

func TestValidateAgentTypeSpec_TraitsAndWorkflows(t *testing.T) {
	spec := parseAgentTypeSpec(t, validAgentType)
	spec.Traits = []v1alpha1.ComponentTypeTrait{
		{Kind: v1alpha1.TraitRefKindClusterTrait, Name: "caller-grants", InstanceName: "callers"},
		{Kind: v1alpha1.TraitRefKindClusterTrait, Name: "agent-otel", InstanceName: "callers"},
	}
	spec.AllowedTraits = []v1alpha1.TraitRef{
		{Kind: v1alpha1.TraitRefKindClusterTrait, Name: "caller-grants"},
		{Kind: v1alpha1.TraitRefKindClusterTrait, Name: "hpa"},
		{Kind: v1alpha1.TraitRefKindClusterTrait, Name: "hpa"},
	}
	spec.AllowedWorkflows = []v1alpha1.WorkflowRef{
		{Kind: v1alpha1.WorkflowRefKindClusterWorkflow, Name: "dockerfile-builder"},
		{Kind: v1alpha1.WorkflowRefKindClusterWorkflow, Name: "dockerfile-builder"},
	}
	msg := ValidateAgentTypeSpec(spec, field.NewPath("spec")).ToAggregate().Error()
	assert.Contains(t, msg, "spec.traits[1].instanceName: Duplicate value")
	assert.Contains(t, msg, "cannot also be in allowedTraits")
	assert.Contains(t, msg, `spec.allowedTraits[2]: Duplicate value: "ClusterTrait:hpa"`)
	assert.Contains(t, msg, `spec.allowedWorkflows[1]: Duplicate value: "ClusterWorkflow:dockerfile-builder"`)
}
