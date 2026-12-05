// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

// Package agentrelease assembles the AgentRelease of an Agent: a frozen copy of the
// type, the traits, the parameters, the workload, the entries and the workspace.
// It also reads the system prompt out of a workload file.
package agentrelease

import (
	"encoding/json"
	"fmt"

	"k8s.io/utils/dump"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/componentrelease"
	"github.com/openchoreo/openchoreo/internal/releaseline"
	"github.com/openchoreo/openchoreo/pkg/hash"
)

// BuildInput holds what an AgentRelease freezes. The caller fetches the type, the
// traits and the types of the model Resources.
type BuildInput struct {
	// Agent is the Agent to release.
	Agent *openchoreov1alpha1.Agent

	// Workload is the Workload object that the build of the Agent wrote. It is nil for
	// an Agent that holds its workload inline. WorkloadOf picks the one to release.
	Workload *openchoreov1alpha1.Workload

	// AgentType is the type of the Agent, in its namespace-scoped form.
	AgentType openchoreov1alpha1.AgentReleaseAgentType

	// Traits and ClusterTraits are the specs of the embedded traits and of the
	// traits that the Agent attaches, keyed by name.
	Traits        map[string]openchoreov1alpha1.TraitSpec
	ClusterTraits map[string]openchoreov1alpha1.ClusterTraitSpec

	// ModelResourceTypes maps the name of each model Resource to the name of its
	// ResourceType or ClusterResourceType.
	ModelResourceTypes map[string]string
}

// BuildSpec assembles the spec of the AgentRelease of an Agent.
func BuildSpec(in BuildInput) (*openchoreov1alpha1.AgentReleaseSpec, error) {
	if in.Agent == nil {
		return nil, fmt.Errorf("agent cannot be nil")
	}
	if in.AgentType.Name == "" {
		return nil, fmt.Errorf("agent type name cannot be empty")
	}
	workload := WorkloadOf(in.Agent, in.Workload)
	if workload == nil {
		return nil, fmt.Errorf("agent %q has no workload: neither spec.workload nor a Workload that its build wrote", in.Agent.Name)
	}
	for _, et := range in.AgentType.Spec.Traits {
		if !hasTrait(in, et.Kind, et.Name) {
			return nil, fmt.Errorf("embedded trait %q required by the agent type is missing", et.Name)
		}
	}
	for _, t := range in.Agent.Spec.Traits {
		if !hasTrait(in, t.Kind, t.Name) {
			return nil, fmt.Errorf("agent trait %q is missing", t.Name)
		}
	}

	agentType := in.AgentType
	if agentType.Kind == "" {
		agentType.Kind = openchoreov1alpha1.AgentTypeRefKindAgentType
	}
	entries, err := buildEntries(in.Agent, in.Workload, in.ModelResourceTypes)
	if err != nil {
		return nil, err
	}

	return &openchoreov1alpha1.AgentReleaseSpec{
		Owner: openchoreov1alpha1.AgentReleaseOwner{
			ProjectName: in.Agent.Spec.Owner.ProjectName,
			AgentName:   in.Agent.Name,
		},
		AgentType:    *agentType.DeepCopy(),
		Traits:       componentrelease.MergeTraits(in.Traits, in.ClusterTraits),
		AgentProfile: buildProfile(in.Agent),
		Workload:     *workload.DeepCopy(),
		Agent:        entries,
		Workspace:    workspaceOf(in.Agent),
	}, nil
}

// workspaceOf returns a copy of the workspace of an Agent, which is empty when the
// Agent has none.
func workspaceOf(agent *openchoreov1alpha1.Agent) openchoreov1alpha1.AgentWorkspace {
	if agent.Spec.Workspace == nil {
		return openchoreov1alpha1.AgentWorkspace{}
	}
	return *agent.Spec.Workspace.DeepCopy()
}

// WorkloadOf returns the workload of an Agent: its inline spec.workload, or, for an
// Agent that builds through spec.workflow, the spec of the Workload object that its
// build wrote. It is nil when the Agent has neither. The release, the system prompt
// and the checks of the controller all read the workload through it.
func WorkloadOf(agent *openchoreov1alpha1.Agent, built *openchoreov1alpha1.Workload) *openchoreov1alpha1.WorkloadTemplateSpec {
	if agent.Spec.Workload != nil {
		return agent.Spec.Workload
	}
	if built != nil {
		return &built.Spec.WorkloadTemplateSpec
	}
	return nil
}

// ComputeHash returns the hash of everything a release freezes except its owner, so
// the same Agent content always maps to the same release. It hashes the spec as the
// API server stores it, so a spec that is built and the same spec read back from a
// stored AgentRelease hash alike.
func ComputeHash(spec *openchoreov1alpha1.AgentReleaseSpec) string {
	s := asStored(spec)
	s.Owner = openchoreov1alpha1.AgentReleaseOwner{}
	return hash.ComputeHashOfString(dump.ForHash(*s), nil)
}

// asStored returns the spec after a round trip through JSON, which is how the API
// server stores it: an empty list or map that JSON leaves out reads back as nil.
func asStored(spec *openchoreov1alpha1.AgentReleaseSpec) *openchoreov1alpha1.AgentReleaseSpec {
	b, err := json.Marshal(spec)
	if err != nil {
		return spec.DeepCopy()
	}
	out := &openchoreov1alpha1.AgentReleaseSpec{}
	if err := json.Unmarshal(b, out); err != nil {
		return spec.DeepCopy()
	}
	return out
}

// ReleaseName returns the name of an agent's AgentRelease with the given hash.
func ReleaseName(agentName, releaseHash string) string {
	return releaseline.ReleaseName(agentName, "", releaseHash)
}

func hasTrait(in BuildInput, kind openchoreov1alpha1.TraitRefKind, name string) bool {
	if kind == openchoreov1alpha1.TraitRefKindClusterTrait {
		_, ok := in.ClusterTraits[name]
		return ok
	}
	_, ok := in.Traits[name]
	return ok
}

// buildProfile freezes the parameters and the trait instances of the Agent. It is nil
// when the Agent has neither.
func buildProfile(agent *openchoreov1alpha1.Agent) *openchoreov1alpha1.ComponentProfile {
	if agent.Spec.Parameters == nil && len(agent.Spec.Traits) == 0 {
		return nil
	}
	var traits []openchoreov1alpha1.ComponentProfileTrait
	for _, t := range agent.Spec.Traits {
		kind := t.Kind
		if kind == "" {
			kind = openchoreov1alpha1.TraitRefKindTrait
		}
		traits = append(traits, openchoreov1alpha1.ComponentProfileTrait{
			Kind:         kind,
			Name:         t.Name,
			InstanceName: t.InstanceName,
			Parameters:   t.Parameters,
		})
	}
	return &openchoreov1alpha1.ComponentProfile{
		Parameters: agent.Spec.Parameters.DeepCopy(),
		Traits:     traits,
	}
}

// buildEntries freezes the system prompt, the model Resources and the tools of the
// Agent. The system prompt is read from its workload file when it names one, and each
// model Resource carries the type of its Resource. The model Endpoints are not frozen
// yet: a release takes them once an Endpoint publishes the outputs that they bind.
func buildEntries(agent *openchoreov1alpha1.Agent, built *openchoreov1alpha1.Workload,
	resourceTypes map[string]string) (openchoreov1alpha1.AgentReleaseEntries, error) {
	systemPrompt, err := ResolveSystemPrompt(agent, built)
	if err != nil {
		return openchoreov1alpha1.AgentReleaseEntries{}, fmt.Errorf("system prompt of agent %q: %w", agent.Name, err)
	}
	entries := openchoreov1alpha1.AgentReleaseEntries{SystemPrompt: systemPrompt}
	if models := agent.Spec.Models; models != nil {
		for _, r := range models.Resources {
			entries.Models.Resources = append(entries.Models.Resources, openchoreov1alpha1.AgentReleaseModelResource{
				WorkloadResourceDependency: *r.DeepCopy(),
				ResourceType:               resourceTypes[r.Ref],
			})
		}
	}
	if agent.Spec.Tools != nil {
		entries.Tools = *agent.Spec.Tools.DeepCopy()
	}
	return entries, nil
}
