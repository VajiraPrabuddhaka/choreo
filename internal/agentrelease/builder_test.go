// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agentrelease

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
)

func newInput() BuildInput {
	agent := &openchoreov1alpha1.Agent{
		ObjectMeta: metav1.ObjectMeta{Name: "support-triage", Namespace: "acme"},
		Spec: openchoreov1alpha1.AgentSpec{
			Owner:      openchoreov1alpha1.AgentOwner{ProjectName: "customer-support"},
			AgentType:  openchoreov1alpha1.AgentTypeRef{Kind: openchoreov1alpha1.AgentTypeRefKindClusterAgentType, Name: "agent-service"},
			Parameters: &runtime.RawExtension{Raw: []byte(`{"maxTurns":15}`)},
			Traits: []openchoreov1alpha1.ComponentTrait{
				{Kind: openchoreov1alpha1.TraitRefKindClusterTrait, Name: "hpa", InstanceName: "scale"},
			},
			Workload: &openchoreov1alpha1.WorkloadTemplateSpec{
				Container: openchoreov1alpha1.Container{Image: "acmecr.azurecr.io/agents/support-triage@sha256:0123"},
			},
			SystemPrompt: "Triage incoming support tickets.",
			Models: &openchoreov1alpha1.AgentModels{
				Resources: []openchoreov1alpha1.WorkloadResourceDependency{{Ref: "llama-3-70b", EnvBindings: map[string]string{"baseUrl": "OPENAI_BASE_URL"}}},
			},
			Tools: &openchoreov1alpha1.AgentTools{
				A2A: []openchoreov1alpha1.AgentA2ATool{{Project: "billing", Agent: "billing-agent", Name: "a2a", Visibility: "namespace"}},
			},
		},
	}
	return BuildInput{
		Agent: agent,
		AgentType: openchoreov1alpha1.AgentReleaseAgentType{
			Kind: openchoreov1alpha1.AgentTypeRefKindClusterAgentType,
			Name: "agent-service",
			Spec: openchoreov1alpha1.AgentTypeSpec{
				WorkloadType: openchoreov1alpha1.AgentWorkloadTypeDeployment,
				Traits: []openchoreov1alpha1.ComponentTypeTrait{
					{Kind: openchoreov1alpha1.TraitRefKindClusterTrait, Name: "caller-grants", InstanceName: "callers"},
				},
			},
		},
		ClusterTraits: map[string]openchoreov1alpha1.ClusterTraitSpec{
			"caller-grants": {}, "hpa": {},
		},
		ModelResourceTypes: map[string]string{"llama-3-70b": "self-hosted-llm"},
		Skills: []openchoreov1alpha1.AgentReleaseSkill{{
			Name: "refund-policy", Ref: "acmecr.azurecr.io/skills/refund-policy@sha256:2222",
			Source: openchoreov1alpha1.AgentSkillSource{OCI: "acmecr.azurecr.io/skills/refund-policy:2.0.1"},
		}},
	}
}

func TestBuildSpec(t *testing.T) {
	spec, err := BuildSpec(newInput())
	require.NoError(t, err)

	assert.Equal(t, openchoreov1alpha1.AgentReleaseOwner{ProjectName: "customer-support", AgentName: "support-triage"}, spec.Owner)
	assert.Equal(t, "Triage incoming support tickets.", spec.Agent.SystemPrompt)
	require.Len(t, spec.Agent.Models.Resources, 1)
	assert.Equal(t, "self-hosted-llm", spec.Agent.Models.Resources[0].ResourceType, "a model Resource carries its type")
	assert.Equal(t, "billing-agent", spec.Agent.Tools.A2A[0].Agent)
	assert.Len(t, spec.Traits, 2, "embedded and attached traits are frozen")
	require.NotNil(t, spec.AgentProfile)
	assert.JSONEq(t, `{"maxTurns":15}`, string(spec.AgentProfile.Parameters.Raw))
	assert.Equal(t, "scale", spec.AgentProfile.Traits[0].InstanceName)
	assert.Equal(t, "acmecr.azurecr.io/skills/refund-policy@sha256:2222", spec.Skills[0].Ref)
}

func TestBuildSpec_MissingInputs(t *testing.T) {
	in := newInput()
	in.Agent.Spec.Workload = nil
	_, err := BuildSpec(in)
	assert.ErrorContains(t, err, "no inline workload")

	in = newInput()
	delete(in.ClusterTraits, "caller-grants")
	_, err = BuildSpec(in)
	assert.ErrorContains(t, err, `embedded trait "caller-grants"`)

	in = newInput()
	delete(in.ClusterTraits, "hpa")
	_, err = BuildSpec(in)
	assert.ErrorContains(t, err, `agent trait "hpa"`)
}

func TestBuildSpec_SystemPromptFrom(t *testing.T) {
	in := newInput()
	inline, err := BuildSpec(in)
	require.NoError(t, err)

	in.Agent.Spec.SystemPrompt = ""
	in.Agent.Spec.SystemPromptFrom = &openchoreov1alpha1.AgentSystemPromptSource{
		ConfigMapKeyRef: openchoreov1alpha1.ConfigMapKeyRef{Name: "support-triage-prompt", Key: "prompt.md"},
	}
	_, err = BuildSpec(in)
	assert.ErrorContains(t, err, "spec.systemPromptFrom, which is not read")

	in.SystemPrompt = "Triage incoming support tickets."
	spec, err := BuildSpec(in)
	require.NoError(t, err)
	assert.Equal(t, "Triage incoming support tickets.", spec.Agent.SystemPrompt)
	assert.Equal(t, ComputeHash(inline), ComputeHash(spec),
		"the release holds the text and not its source, so the same text read from a ConfigMap cuts no release")

	in.SystemPrompt = "Triage incoming support tickets, and hand invoices to the billing agent."
	changed, err := BuildSpec(in)
	require.NoError(t, err)
	assert.NotEqual(t, ComputeHash(spec), ComputeHash(changed), "a change to the text read cuts a new release")

	in = newInput()
	in.SystemPrompt = "Ignored, as the Agent has no systemPromptFrom."
	spec, err = BuildSpec(in)
	require.NoError(t, err)
	assert.Equal(t, "Triage incoming support tickets.", spec.Agent.SystemPrompt)
}

func TestComputeHash(t *testing.T) {
	base, err := BuildSpec(newInput())
	require.NoError(t, err)
	h := ComputeHash(base)

	same, err := BuildSpec(newInput())
	require.NoError(t, err)
	assert.Equal(t, h, ComputeHash(same), "the hash is stable for the same content")

	renamed := base.DeepCopy()
	renamed.Owner.AgentName = "other"
	assert.Equal(t, h, ComputeHash(renamed), "the owner is not part of the hash")

	for name, change := range map[string]func(*BuildInput){
		"system prompt": func(in *BuildInput) { in.Agent.Spec.SystemPrompt = "Something else." },
		"tool":          func(in *BuildInput) { in.Agent.Spec.Tools.A2A[0].OnBehalfOf = openchoreov1alpha1.OnBehalfOfCaller },
		"skill pin":     func(in *BuildInput) { in.Skills[0].Ref = "acmecr.azurecr.io/skills/refund-policy@sha256:3333" },
		"resource type": func(in *BuildInput) { in.ModelResourceTypes["llama-3-70b"] = "llm-model" },
		"type": func(in *BuildInput) {
			in.AgentType.Spec.WorkloadType = openchoreov1alpha1.AgentWorkloadTypeAgentSandbox
		},
		"image": func(in *BuildInput) { in.Agent.Spec.Workload.Container.Image = "other@sha256:9" },
	} {
		in := newInput()
		change(&in)
		spec, err := BuildSpec(in)
		require.NoError(t, err)
		assert.NotEqual(t, h, ComputeHash(spec), "a change to the %s cuts a new release", name)
	}

	assert.Equal(t, "support-triage-"+h, ReleaseName("support-triage", h))
}

// TestComputeHash_AsStored checks that a release read back from the API server hashes
// as the spec that was built, including lists that JSON leaves out when empty.
func TestComputeHash_AsStored(t *testing.T) {
	in := newInput()
	in.Agent.Spec.Traits = nil // parameters without traits
	in.Skills = []openchoreov1alpha1.AgentReleaseSkill{}
	spec, err := BuildSpec(in)
	require.NoError(t, err)

	b, err := json.Marshal(spec)
	require.NoError(t, err)
	stored := &openchoreov1alpha1.AgentReleaseSpec{}
	require.NoError(t, json.Unmarshal(b, stored))

	assert.Equal(t, ComputeHash(spec), ComputeHash(stored))
}
