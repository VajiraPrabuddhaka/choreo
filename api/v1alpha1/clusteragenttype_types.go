// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ClusterAgentTypeSpec defines the desired state of ClusterAgentType.
// +kubebuilder:validation:XValidation:rule="self.workloadType != 'deployment' || self.resources.exists(r, r.id == 'deployment')",message="a deployment type needs a resource with the id deployment"
// +kubebuilder:validation:XValidation:rule="self.workloadType == 'deployment' || self.resources.exists(r, has(r.readyWhen))",message="an agent-sandbox or agent-substrate type needs at least one resource with readyWhen"
type ClusterAgentTypeSpec struct {
	// WorkloadType names where an agent of this type runs. With deployment, the
	// type renders one Deployment with the id deployment, and OpenChoreo reads its
	// health. With agent-sandbox and agent-substrate, the type renders no Kubernetes
	// workload kind, and readyWhen decides when the agent is ready.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:Enum=deployment;agent-sandbox;agent-substrate
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="spec.workloadType cannot be changed after creation"
	WorkloadType string `json:"workloadType"`

	// AllowedWorkflows are the ClusterWorkflows that a developer may use to build an
	// agent of this type. If empty, no workflows are allowed. An Agent with an inline
	// workload uses none.
	// +optional
	AllowedWorkflows []ClusterWorkflowRef `json:"allowedWorkflows,omitempty"`

	// Parameters defines what a developer may set in Agent.spec.parameters. The
	// release freezes the values.
	// +optional
	Parameters *SchemaSection `json:"parameters,omitempty"`

	// EnvironmentConfigs defines what is set per environment, on the
	// AgentReleaseBinding.
	// +optional
	EnvironmentConfigs *SchemaSection `json:"environmentConfigs,omitempty"`

	// Traits are ClusterTrait instances that every agent of this type gets. A
	// developer cannot remove them. Their values are literals or ${...} expressions,
	// which are evaluated against the context of this type.
	// +optional
	Traits []ClusterComponentTypeTrait `json:"traits,omitempty"`

	// AllowedTraits are the ClusterTraits that a developer may attach to an Agent,
	// beyond the embedded ones. A trait cannot be both embedded and allowed. If
	// empty, no trait may be attached.
	// +optional
	AllowedTraits []ClusterTraitRef `json:"allowedTraits,omitempty"`

	// AllowedEndpoints declares which ClusterEndpointType may expose a workload
	// endpoint of an agent of this type, keyed on the endpoint's protocol. At most
	// one default entry may match a protocol.
	// +optional
	// +listType=atomic
	// +kubebuilder:validation:MaxItems=32
	// +kubebuilder:validation:XValidation:rule="self.all(e, e.ref.kind == 'ClusterEndpointType')",message="ClusterAgentType may only reference ClusterEndpointType in allowedEndpoints"
	AllowedEndpoints []AllowedEndpointType `json:"allowedEndpoints,omitempty"`

	// PreRenderValidations are rules on the context, evaluated before rendering.
	// All of them must evaluate to true for the agent to render.
	// +optional
	PreRenderValidations []ValidationRule `json:"preRenderValidations,omitempty"`

	// PostRenderValidations are rules on the rendered objects, evaluated after all
	// traits are applied.
	// +optional
	PostRenderValidations []PostRenderValidation `json:"postRenderValidations,omitempty"`

	// Resources are the templates of the runtime objects. At least one is required.
	// +kubebuilder:validation:MinItems=1
	Resources []AgentResourceTemplate `json:"resources"`
}

// ToAgentTypeSpec converts a ClusterAgentTypeSpec into the equivalent AgentTypeSpec,
// mapping the cluster-scoped references to their namespace-scoped forms. The Agent
// controller freezes this form into an AgentRelease.
func (s *ClusterAgentTypeSpec) ToAgentTypeSpec() AgentTypeSpec {
	var allowedWorkflows []WorkflowRef
	if s.AllowedWorkflows != nil {
		allowedWorkflows = make([]WorkflowRef, len(s.AllowedWorkflows))
		for i, ref := range s.AllowedWorkflows {
			allowedWorkflows[i] = WorkflowRef{Kind: WorkflowRefKind(ref.Kind), Name: ref.Name}
		}
	}
	var traits []ComponentTypeTrait
	if s.Traits != nil {
		traits = make([]ComponentTypeTrait, len(s.Traits))
		for i, t := range s.Traits {
			traits[i] = ComponentTypeTrait{
				Kind:               TraitRefKind(t.Kind),
				Name:               t.Name,
				InstanceName:       t.InstanceName,
				Parameters:         t.Parameters,
				EnvironmentConfigs: t.EnvironmentConfigs,
			}
		}
	}
	var allowedTraits []TraitRef
	if s.AllowedTraits != nil {
		allowedTraits = make([]TraitRef, len(s.AllowedTraits))
		for i, ref := range s.AllowedTraits {
			allowedTraits[i] = TraitRef{Kind: TraitRefKind(ref.Kind), Name: ref.Name}
		}
	}
	var allowedEndpoints []AllowedEndpointType
	if s.AllowedEndpoints != nil {
		allowedEndpoints = make([]AllowedEndpointType, len(s.AllowedEndpoints))
		copy(allowedEndpoints, s.AllowedEndpoints)
	}
	return AgentTypeSpec{
		WorkloadType:          s.WorkloadType,
		AllowedWorkflows:      allowedWorkflows,
		Parameters:            s.Parameters,
		EnvironmentConfigs:    s.EnvironmentConfigs,
		Traits:                traits,
		AllowedTraits:         allowedTraits,
		AllowedEndpoints:      allowedEndpoints,
		PreRenderValidations:  s.PreRenderValidations,
		PostRenderValidations: s.PostRenderValidations,
		Resources:             s.Resources,
	}
}

// ClusterAgentTypeStatus defines the observed state of ClusterAgentType.
type ClusterAgentTypeStatus struct {
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Cluster,shortName=cagt;cagts
// +kubebuilder:printcolumn:name="WorkloadType",type=string,JSONPath=`.spec.workloadType`
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// ClusterAgentType is the Schema for the clusteragenttypes API. It is the
// cluster-scoped form of AgentType, which an Agent in any namespace can name. It may
// refer only to cluster-scoped kinds: ClusterWorkflow, ClusterTrait and
// ClusterEndpointType.
type ClusterAgentType struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   ClusterAgentTypeSpec   `json:"spec,omitempty"`
	Status ClusterAgentTypeStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ClusterAgentTypeList contains a list of ClusterAgentType.
type ClusterAgentTypeList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ClusterAgentType `json:"items"`
}

func init() {
	SchemeBuilder.Register(&ClusterAgentType{}, &ClusterAgentTypeList{})
}
