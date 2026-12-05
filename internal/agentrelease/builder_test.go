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
			SystemPrompt: &openchoreov1alpha1.AgentSystemPrompt{Value: "Triage incoming support tickets."},
			Models: &openchoreov1alpha1.AgentModels{
				Resources: []openchoreov1alpha1.WorkloadResourceDependency{{Ref: "llama-3-70b", EnvBindings: map[string]string{"baseUrl": "OPENAI_BASE_URL"}}},
			},
			Tools: &openchoreov1alpha1.AgentTools{
				A2A: []openchoreov1alpha1.AgentA2ATool{{
					Agent: &openchoreov1alpha1.AgentA2AAgentTarget{Project: "billing", Name: "billing-agent", Endpoint: "a2a"},
				}},
			},
			Workspace: &openchoreov1alpha1.AgentWorkspace{Volumes: []openchoreov1alpha1.AgentWorkspaceVolume{{
				Name: "refund-policy", Type: "skill",
				Parameters: &runtime.RawExtension{Raw: []byte(`{"image":"acmecr.azurecr.io/skills/refund-policy@sha256:2222"}`)},
			}}},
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
	}
}

func TestBuildSpec(t *testing.T) {
	spec, err := BuildSpec(newInput())
	require.NoError(t, err)

	assert.Equal(t, openchoreov1alpha1.AgentReleaseOwner{ProjectName: "customer-support", AgentName: "support-triage"}, spec.Owner)
	assert.Equal(t, "Triage incoming support tickets.", spec.Agent.SystemPrompt)
	require.Len(t, spec.Agent.Models.Resources, 1)
	assert.Equal(t, "self-hosted-llm", spec.Agent.Models.Resources[0].ResourceType, "a model Resource carries its type")
	assert.Equal(t, "billing-agent", spec.Agent.Tools.A2A[0].Agent.Name)
	assert.Len(t, spec.Traits, 2, "embedded and attached traits are frozen")
	require.NotNil(t, spec.AgentProfile)
	assert.JSONEq(t, `{"maxTurns":15}`, string(spec.AgentProfile.Parameters.Raw))
	assert.Equal(t, "scale", spec.AgentProfile.Traits[0].InstanceName)
	require.Len(t, spec.Workspace.Volumes, 1, "the workspace is frozen as the Agent wrote it")
	assert.Equal(t, "skill", spec.Workspace.Volumes[0].Type)
	assert.JSONEq(t, `{"image":"acmecr.azurecr.io/skills/refund-policy@sha256:2222"}`, string(spec.Workspace.Volumes[0].Parameters.Raw))
}

func TestBuildSpec_MissingInputs(t *testing.T) {
	in := newInput()
	in.Agent.Spec.Workload = nil
	_, err := BuildSpec(in)
	assert.ErrorContains(t, err, `agent "support-triage" has no workload`)

	in = newInput()
	delete(in.ClusterTraits, "caller-grants")
	_, err = BuildSpec(in)
	assert.ErrorContains(t, err, `embedded trait "caller-grants"`)

	in = newInput()
	delete(in.ClusterTraits, "hpa")
	_, err = BuildSpec(in)
	assert.ErrorContains(t, err, `agent trait "hpa"`)
}

func TestBuildSpec_SystemPrompt(t *testing.T) {
	const prompt = "---\nname: support-triage\n---\n\nTriage incoming support tickets.\n"

	in := newInput()
	in.Agent.Spec.SystemPrompt.Value = prompt
	spec, err := BuildSpec(in)
	require.NoError(t, err)
	assert.Equal(t, prompt, spec.Agent.SystemPrompt, "an inline value is frozen as it is")

	in = newInput()
	in.Agent.Spec.Workload.Container.Files = []openchoreov1alpha1.FileVar{{Key: "prompt.md", MountPath: "/etc/agent", Value: prompt}}
	in.Agent.Spec.SystemPrompt = &openchoreov1alpha1.AgentSystemPrompt{
		ValueFrom: &openchoreov1alpha1.AgentSystemPromptValueFrom{WorkloadFile: "prompt.md"},
	}
	spec, err = BuildSpec(in)
	require.NoError(t, err)
	assert.Equal(t, "Triage incoming support tickets.\n", spec.Agent.SystemPrompt, "a workload file is frozen without its frontmatter")
	assert.Equal(t, prompt, spec.Workload.Container.Files[0].Value, "the workload keeps the file as it is")

	in.Agent.Spec.SystemPrompt.ValueFrom.WorkloadFile = "system-prompt.md"
	_, err = BuildSpec(in)
	assert.ErrorContains(t, err, `system prompt of agent "support-triage": spec.workload.container.files has no file "system-prompt.md"`)

	in = newInput()
	in.Agent.Spec.SystemPrompt = nil
	spec, err = BuildSpec(in)
	require.NoError(t, err)
	assert.Empty(t, spec.Agent.SystemPrompt, "an Agent without a system prompt has an empty one")
}

func TestBuildSpec_BuiltWorkload(t *testing.T) {
	const prompt = "---\nname: support-triage\n---\n\nTriage incoming support tickets.\n"
	inline := newInput()
	inline.Agent.Spec.Workload.Container.Files = []openchoreov1alpha1.FileVar{{Key: "prompt.md", MountPath: "/etc/agent", Value: prompt}}
	inline.Agent.Spec.SystemPrompt = &openchoreov1alpha1.AgentSystemPrompt{
		ValueFrom: &openchoreov1alpha1.AgentSystemPromptValueFrom{WorkloadFile: "prompt.md"},
	}
	inlineSpec, err := BuildSpec(inline)
	require.NoError(t, err)

	built := newInput()
	built.Agent.Spec.SystemPrompt = inline.Agent.Spec.SystemPrompt.DeepCopy()
	built.Workload = &openchoreov1alpha1.Workload{Spec: openchoreov1alpha1.WorkloadSpec{
		Owner:                openchoreov1alpha1.WorkloadOwner{ProjectName: "customer-support", AgentName: "support-triage"},
		WorkloadTemplateSpec: *inline.Agent.Spec.Workload.DeepCopy(),
	}}
	built.Workload.Name = "support-triage-workload"
	built.Agent.Spec.Workload = nil
	built.Agent.Spec.Workflow = &openchoreov1alpha1.ComponentWorkflowConfig{
		Kind: openchoreov1alpha1.WorkflowRefKindClusterWorkflow, Name: "dockerfile-builder",
	}
	builtSpec, err := BuildSpec(built)
	require.NoError(t, err)
	assert.Equal(t, "Triage incoming support tickets.\n", builtSpec.Agent.SystemPrompt, "the prompt comes from the built Workload's file")
	assert.Equal(t, built.Workload.Spec.Container.Image, builtSpec.Workload.Container.Image, "the release freezes the built workload")
	assert.Equal(t, ComputeHash(inlineSpec), ComputeHash(builtSpec),
		"the same workload releases the same content, inline or built")

	built.Workload.Spec.Container.Image = "acmecr.azurecr.io/agents/support-triage@sha256:4444"
	rebuilt, err := BuildSpec(built)
	require.NoError(t, err)
	assert.NotEqual(t, ComputeHash(builtSpec), ComputeHash(rebuilt), "a new image of a build cuts a new release")

	built.Workload = nil
	_, err = BuildSpec(built)
	assert.ErrorContains(t, err, `agent "support-triage" has no workload`)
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
		"system prompt": func(in *BuildInput) { in.Agent.Spec.SystemPrompt.Value = "Something else." },
		"tool":          func(in *BuildInput) { in.Agent.Spec.Tools.A2A[0].Agent.Endpoint = "a2a-v2" },
		"workspace volume": func(in *BuildInput) {
			in.Agent.Spec.Workspace.Volumes[0].Parameters.Raw = []byte(`{"image":"acmecr.azurecr.io/skills/refund-policy@sha256:3333"}`)
		},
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
	in.Agent.Spec.Traits = nil    // parameters without traits
	in.Agent.Spec.Workspace = nil // no workspace
	spec, err := BuildSpec(in)
	require.NoError(t, err)

	b, err := json.Marshal(spec)
	require.NoError(t, err)
	stored := &openchoreov1alpha1.AgentReleaseSpec{}
	require.NoError(t, json.Unmarshal(b, stored))

	assert.Equal(t, ComputeHash(spec), ComputeHash(stored))
}
