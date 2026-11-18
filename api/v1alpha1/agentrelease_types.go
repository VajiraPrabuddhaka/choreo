// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// AgentReleaseSpec defines the desired state of AgentRelease.
type AgentReleaseSpec struct {
	// Owner identifies the agent and project this AgentRelease belongs to.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="spec.owner is immutable"
	Owner AgentReleaseOwner `json:"owner"`

	// AgentType is the frozen copy of the AgentType or ClusterAgentType at the time
	// of the release. A binding renders from it, not from the live type.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="spec.agentType is immutable"
	AgentType AgentReleaseAgentType `json:"agentType"`

	// Traits are the frozen specs of the embedded traits and of the traits that the
	// developer attached.
	// +optional
	// +kubebuilder:validation:MaxItems=100
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="spec.traits is immutable"
	Traits []ComponentReleaseTrait `json:"traits,omitempty"`

	// AgentProfile holds the parameter values and the trait instances of the Agent at
	// the time of the release.
	// +optional
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="spec.agentProfile is immutable"
	AgentProfile *ComponentProfile `json:"agentProfile,omitempty"`

	// Workload is the frozen workload of the agent, from the Agent's inline workload.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="spec.workload is immutable"
	Workload WorkloadTemplateSpec `json:"workload"`

	// Agent holds the frozen entries of the Agent: its system prompt, models and
	// tools.
	// +optional
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="spec.agent is immutable"
	Agent AgentReleaseEntries `json:"agent,omitempty"`

	// Skills are the skills of the agent, each pinned as an image with a digest.
	// +optional
	// +kubebuilder:validation:MaxItems=50
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="spec.skills is immutable"
	Skills []AgentReleaseSkill `json:"skills,omitempty"`
}

// AgentReleaseOwner identifies the agent an AgentRelease belongs to.
type AgentReleaseOwner struct {
	// ProjectName is the name of the project of the agent.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	ProjectName string `json:"projectName"`

	// AgentName is the name of the agent.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	AgentName string `json:"agentName"`
}

// AgentReleaseAgentType is the frozen copy of an AgentType or ClusterAgentType. A
// ClusterAgentType is stored in its namespace-scoped form.
type AgentReleaseAgentType struct {
	// Kind identifies whether the type is an AgentType or a ClusterAgentType.
	// +kubebuilder:validation:Required
	Kind AgentTypeRefKind `json:"kind"`

	// Name is the name of the type.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// Spec is the frozen spec of the type.
	// +kubebuilder:validation:Required
	Spec AgentTypeSpec `json:"spec"`
}

// AgentReleaseEntries are the entries of an Agent as a release froze them.
type AgentReleaseEntries struct {
	// SystemPrompt is the system prompt of the agent.
	// +optional
	SystemPrompt string `json:"systemPrompt,omitempty"`

	// Models are the models that the agent calls.
	// +optional
	Models AgentReleaseModels `json:"models,omitempty"`

	// Tools are the MCP servers and the other agents that the agent calls.
	// +optional
	Tools AgentTools `json:"tools,omitempty"`
}

// AgentReleaseModels are the models of an Agent as a release froze them.
type AgentReleaseModels struct {
	// Resources are models that Resources of the agent's project provide, each with
	// the type of its Resource.
	// +optional
	// +kubebuilder:validation:MaxItems=20
	Resources []AgentReleaseModelResource `json:"resources,omitempty"`

	// Endpoints are models that another Component serves.
	// +optional
	// +kubebuilder:validation:MaxItems=20
	Endpoints []WorkloadConnection `json:"endpoints,omitempty"`
}

// AgentReleaseModelResource is a model Resource of an Agent, with the type of the
// Resource at the time of the release.
type AgentReleaseModelResource struct {
	WorkloadResourceDependency `json:",inline"`

	// ResourceType is the name of the ResourceType or ClusterResourceType of the
	// Resource. A type's rules read it to limit the models an agent may use.
	// +optional
	ResourceType string `json:"resourceType,omitempty"`
}

// AgentReleaseSkill is a skill of an Agent, pinned as an image with a digest.
type AgentReleaseSkill struct {
	// Name is the name of the skill.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// Ref is the image that holds the skill's files, pinned by digest.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	Ref string `json:"ref"`

	// HasScripts is true when the skill has a scripts/ directory.
	// +optional
	HasScripts bool `json:"hasScripts,omitempty"`

	// Source is the source that the Agent named, as it was when the skill was
	// pinned.
	// +kubebuilder:validation:Required
	Source AgentSkillSource `json:"source"`
}

// AgentReleaseStatus defines the observed state of AgentRelease.
type AgentReleaseStatus struct {
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Project",type=string,JSONPath=`.spec.owner.projectName`
// +kubebuilder:printcolumn:name="Agent",type=string,JSONPath=`.spec.owner.agentName`
// +kubebuilder:printcolumn:name="AgentType",type=string,JSONPath=`.spec.agentType.name`
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// AgentRelease is the Schema for the agentreleases API. It is an immutable snapshot
// of an Agent: the type, the traits, the parameters, the workload, the system prompt,
// the models, the tools and the pinned skills. A binding renders an agent from it.
type AgentRelease struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   AgentReleaseSpec   `json:"spec,omitempty"`
	Status AgentReleaseStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// AgentReleaseList contains a list of AgentRelease.
type AgentReleaseList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []AgentRelease `json:"items"`
}

func init() {
	SchemeBuilder.Register(&AgentRelease{}, &AgentReleaseList{})
}
