// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// The workload types of an AgentType. Each names where an agent of the type runs.
const (
	// AgentWorkloadTypeDeployment runs the agent in the pods of a Kubernetes Deployment.
	AgentWorkloadTypeDeployment = "deployment"

	// AgentWorkloadTypeAgentSandbox runs the agent in sandboxes of agent-sandbox.
	AgentWorkloadTypeAgentSandbox = "agent-sandbox"

	// AgentWorkloadTypeAgentSubstrate runs the agent in a sandbox of Agent Substrate,
	// directly or through kagent.
	AgentWorkloadTypeAgentSubstrate = "agent-substrate"
)

// AgentTypeSpec defines the desired state of AgentType.
// +kubebuilder:validation:XValidation:rule="self.workloadType != 'deployment' || self.resources.exists(r, r.id == 'deployment')",message="a deployment type needs a resource with the id deployment"
// +kubebuilder:validation:XValidation:rule="self.workloadType == 'deployment' || self.resources.exists(r, has(r.readyWhen))",message="an agent-sandbox or agent-substrate type needs at least one resource with readyWhen"
type AgentTypeSpec struct {
	// WorkloadType names where an agent of this type runs. With deployment, the
	// type renders one Deployment with the id deployment, and OpenChoreo reads its
	// health. With agent-sandbox and agent-substrate, the type renders no Kubernetes
	// workload kind, and readyWhen decides when the agent is ready.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:Enum=deployment;agent-sandbox;agent-substrate
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="spec.workloadType cannot be changed after creation"
	WorkloadType string `json:"workloadType"`

	// AllowedWorkflows are the workflows that a developer may use to build an agent
	// of this type. If empty, no workflows are allowed. An Agent with an inline
	// workload uses none.
	// +optional
	AllowedWorkflows []WorkflowRef `json:"allowedWorkflows,omitempty"`

	// Parameters defines what a developer may set in Agent.spec.parameters. The
	// release freezes the values.
	// +optional
	Parameters *SchemaSection `json:"parameters,omitempty"`

	// EnvironmentConfigs defines what is set per environment, on the
	// AgentReleaseBinding.
	// +optional
	EnvironmentConfigs *SchemaSection `json:"environmentConfigs,omitempty"`

	// Traits are trait instances that every agent of this type gets. A developer
	// cannot remove them. Their values are literals or ${...} expressions, which
	// are evaluated against the context of this type.
	// +optional
	Traits []ComponentTypeTrait `json:"traits,omitempty"`

	// AllowedTraits are the traits that a developer may attach to an Agent, beyond
	// the embedded ones. A trait cannot be both embedded and allowed. If empty, no
	// trait may be attached.
	// +optional
	AllowedTraits []TraitRef `json:"allowedTraits,omitempty"`

	// AllowedEndpoints declares which EndpointType or ClusterEndpointType may expose
	// a workload endpoint of an agent of this type, keyed on the endpoint's protocol.
	// At most one default entry may match a protocol.
	// +optional
	// +listType=atomic
	// +kubebuilder:validation:MaxItems=32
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

// AgentResourceTemplate is a template of one runtime object of an AgentType.
// +kubebuilder:validation:XValidation:rule="!has(self.forEach) || has(self.var)",message="var is required when forEach is specified"
// +kubebuilder:validation:XValidation:rule="!(has(self.forEach) && has(self.readyWhen))",message="readyWhen cannot be set on a resource with forEach"
type AgentResourceTemplate struct {
	// ID uniquely identifies this resource within the type. In a deployment type,
	// the id of the Deployment is deployment. readyWhen reads the applied object
	// as applied.<id>.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	ID string `json:"id"`

	// TargetPlane specifies which plane this resource is deployed to.
	// +optional
	// +kubebuilder:validation:Enum=dataplane;observabilityplane
	// +kubebuilder:default=dataplane
	TargetPlane string `json:"targetPlane,omitempty"`

	// IncludeWhen is a ${...} boolean. The resource is rendered only when it is true.
	// +optional
	// +kubebuilder:validation:Pattern=`^\$\{[\s\S]+\}\s*$`
	IncludeWhen string `json:"includeWhen,omitempty"`

	// ForEach is a ${...} list or map. The resource is rendered once per item.
	// +optional
	// +kubebuilder:validation:Pattern=`^\$\{[\s\S]+\}\s*$`
	ForEach string `json:"forEach,omitempty"`

	// Var is the name of the loop variable when forEach is set.
	// +optional
	// +kubebuilder:validation:Pattern=`^[a-zA-Z_][a-zA-Z0-9_]*$`
	Var string `json:"var,omitempty"`

	// Template is the object, with ${...} expressions.
	// +kubebuilder:validation:Required
	// +kubebuilder:pruning:PreserveUnknownFields
	Template *runtime.RawExtension `json:"template"`

	// ReadyWhen is a ${...} boolean on the applied object, which it reads as
	// applied.<id>. It may also read metadata, parameters, environmentConfigs and
	// dataplane. An expression that cannot be evaluated yet (e.g., the object has no
	// status) counts as not ready. Without it, the resource falls back to the
	// health that OpenChoreo infers for its kind.
	// +optional
	// +kubebuilder:validation:Pattern=`^\$\{[\s\S]+\}\s*$`
	ReadyWhen string `json:"readyWhen,omitempty"`
}

// ToResourceTemplate returns the resource template without readyWhen, which is what
// the rendering pipeline takes.
func (t *AgentResourceTemplate) ToResourceTemplate() ResourceTemplate {
	return ResourceTemplate{
		ID:          t.ID,
		TargetPlane: t.TargetPlane,
		IncludeWhen: t.IncludeWhen,
		ForEach:     t.ForEach,
		Var:         t.Var,
		Template:    t.Template,
	}
}

// ToComponentTypeSpec returns the ComponentTypeSpec that renders an agent of this
// type. The rendering pipeline takes a ComponentTypeSpec. readyWhen has no place
// there and is read from the AgentTypeSpec when readiness is evaluated.
func (s *AgentTypeSpec) ToComponentTypeSpec() ComponentTypeSpec {
	resources := make([]ResourceTemplate, len(s.Resources))
	for i := range s.Resources {
		resources[i] = s.Resources[i].ToResourceTemplate()
	}
	return ComponentTypeSpec{
		WorkloadType:          s.WorkloadType,
		AllowedWorkflows:      s.AllowedWorkflows,
		Parameters:            s.Parameters,
		EnvironmentConfigs:    s.EnvironmentConfigs,
		Traits:                s.Traits,
		AllowedTraits:         s.AllowedTraits,
		AllowedEndpoints:      s.AllowedEndpoints,
		PreRenderValidations:  s.PreRenderValidations,
		PostRenderValidations: s.PostRenderValidations,
		Resources:             resources,
	}
}

// ReadyWhenByID returns the readyWhen expression of each resource that has one,
// keyed by the resource's id.
func (s *AgentTypeSpec) ReadyWhenByID() map[string]string {
	out := map[string]string{}
	for i := range s.Resources {
		if s.Resources[i].ReadyWhen != "" {
			out[s.Resources[i].ID] = s.Resources[i].ReadyWhen
		}
	}
	return out
}

// AgentTypeStatus defines the observed state of AgentType.
type AgentTypeStatus struct {
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Namespaced,shortName=agt;agts
// +kubebuilder:printcolumn:name="WorkloadType",type=string,JSONPath=`.spec.workloadType`
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// AgentType is the Schema for the agenttypes API. A platform engineer writes it to
// define one way of running AI agents: the templates that turn an Agent into runtime
// objects, what a developer may set, and the rules an agent of the type has to pass.
type AgentType struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   AgentTypeSpec   `json:"spec,omitempty"`
	Status AgentTypeStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// AgentTypeList contains a list of AgentType.
type AgentTypeList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []AgentType `json:"items"`
}

func init() {
	SchemeBuilder.Register(&AgentType{}, &AgentTypeList{})
}
