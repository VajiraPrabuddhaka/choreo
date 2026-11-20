// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// AgentReleaseBindingSpec defines the desired state of AgentReleaseBinding.
type AgentReleaseBindingSpec struct {
	// Owner identifies the agent and project this binding belongs to.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="spec.owner is immutable"
	Owner AgentReleaseBindingOwner `json:"owner"`

	// Environment is the name of the environment this binds the AgentRelease to.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="spec.environment is immutable"
	Environment string `json:"environment"`

	// ReleaseName is the name of the AgentRelease to bind. With autoDeploy, the
	// Agent controller sets it in the first environment.
	// +optional
	ReleaseName string `json:"releaseName,omitempty"`

	// AgentTypeEnvironmentConfigs are values for the type's environmentConfigs
	// schema in this environment.
	// +optional
	// +kubebuilder:pruning:PreserveUnknownFields
	AgentTypeEnvironmentConfigs *runtime.RawExtension `json:"agentTypeEnvironmentConfigs,omitempty"`

	// TraitEnvironmentConfigs are per-environment values for the traits that the
	// developer attached, keyed by instance name. They do not reach an embedded
	// trait, which reads the type's own environmentConfigs.
	// +optional
	TraitEnvironmentConfigs map[string]runtime.RawExtension `json:"traitEnvironmentConfigs,omitempty"`

	// WorkloadOverrides overrides the env and files of the frozen workload in this
	// environment.
	// +optional
	WorkloadOverrides *WorkloadOverrideTemplateSpec `json:"workloadOverrides,omitempty"`

	// State controls whether the agent runs in this environment. Undeploy removes
	// its objects from the data plane.
	// +kubebuilder:default=Active
	// +kubebuilder:validation:Enum=Active;Undeploy
	// +optional
	State ReleaseState `json:"state,omitempty"`
}

// AgentReleaseBindingOwner identifies the agent an AgentReleaseBinding belongs to.
type AgentReleaseBindingOwner struct {
	// ProjectName is the name of the project of the agent.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	ProjectName string `json:"projectName"`

	// AgentName is the name of the agent.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	AgentName string `json:"agentName"`
}

// AgentConnectionTarget is an endpoint that an agent calls: a model endpoint or an
// MCP server on a Component, or another Agent.
type AgentConnectionTarget struct {
	// Namespace is the control plane namespace of the target.
	// +kubebuilder:validation:MinLength=1
	Namespace string `json:"namespace"`

	// Project is the project of the target.
	// +kubebuilder:validation:MinLength=1
	Project string `json:"project"`

	// Component is the target Component. Empty when the target is an Agent.
	// +optional
	Component string `json:"component,omitempty"`

	// Agent is the target Agent. Empty when the target is a Component.
	// +optional
	Agent string `json:"agent,omitempty"`

	// ReleaseLine is the target's release line. Empty for its main line.
	// +optional
	ReleaseLine string `json:"releaseLine,omitempty"`

	// Endpoint is the name of the endpoint on the target.
	// +kubebuilder:validation:MinLength=1
	Endpoint string `json:"endpoint"`

	// Visibility is the visibility level at which the agent consumes the endpoint.
	Visibility EndpointVisibility `json:"visibility"`

	// Environment is the environment of the target, which is the agent's own.
	// +optional
	Environment string `json:"environment,omitempty"`
}

// AgentResolvedConnection is a dependency of an agent whose address is known.
type AgentResolvedConnection struct {
	// Namespace is the control plane namespace of the target.
	// +kubebuilder:validation:MinLength=1
	Namespace string `json:"namespace"`

	// Project is the project of the target.
	// +kubebuilder:validation:MinLength=1
	Project string `json:"project"`

	// Component is the target Component. Empty when the target is an Agent.
	// +optional
	Component string `json:"component,omitempty"`

	// Agent is the target Agent. Empty when the target is a Component.
	// +optional
	Agent string `json:"agent,omitempty"`

	// ReleaseLine is the target's release line. Empty for its main line.
	// +optional
	ReleaseLine string `json:"releaseLine,omitempty"`

	// Endpoint is the name of the endpoint on the target.
	// +kubebuilder:validation:MinLength=1
	Endpoint string `json:"endpoint"`

	// Visibility is the visibility level at which the endpoint was resolved.
	Visibility EndpointVisibility `json:"visibility"`

	// URL is the resolved address of the endpoint.
	URL EndpointURL `json:"url"`

	// TargetPort is the pod port behind the target's Service.
	// +optional
	TargetPort int32 `json:"targetPort,omitempty"`
}

// AgentPendingConnection is a dependency of an agent whose address is not known yet.
type AgentPendingConnection struct {
	// Namespace is the control plane namespace of the target.
	// +kubebuilder:validation:MinLength=1
	Namespace string `json:"namespace"`

	// Project is the project of the target.
	// +kubebuilder:validation:MinLength=1
	Project string `json:"project"`

	// Component is the target Component. Empty when the target is an Agent.
	// +optional
	Component string `json:"component,omitempty"`

	// Agent is the target Agent. Empty when the target is a Component.
	// +optional
	Agent string `json:"agent,omitempty"`

	// ReleaseLine is the target's release line. Empty for its main line.
	// +optional
	ReleaseLine string `json:"releaseLine,omitempty"`

	// Endpoint is the name of the endpoint on the target.
	// +kubebuilder:validation:MinLength=1
	Endpoint string `json:"endpoint"`

	// Reason says why the address is not known yet.
	Reason string `json:"reason"`
}

// AgentReleaseBindingStatus defines the observed state of AgentReleaseBinding.
type AgentReleaseBindingStatus struct {
	// ObservedGeneration is the most recent generation observed by the controller.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// LastSpecUpdateTime is the time of the last spec change the controller saw.
	// +optional
	LastSpecUpdateTime *metav1.Time `json:"lastSpecUpdateTime,omitempty"`

	// Conditions hold ReleaseSynced, ConnectionsResolved, ResourceDependenciesReady,
	// ResourcesReady and the aggregated Ready.
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// Endpoints are the resolved URLs of the agent's workload endpoints. Other
	// agents resolve their dependencies on this agent from them.
	// +optional
	Endpoints []EndpointURLStatus `json:"endpoints,omitempty"`

	// EndpointsObservedGeneration is the generation whose rendered release endpoints
	// was last computed from, as on a ReleaseBinding. It is recorded as soon as the
	// release is rendered, before the binding waits on its connections and resource
	// dependencies. When it matches the generation, an endpoint listed without a
	// serviceURL has no Service from the AgentType, rather than one not reported yet,
	// so an Endpoint routing to the agent can render its own. Zero while the binding
	// renders nothing: before its first render, and when undeployed.
	// +optional
	EndpointsObservedGeneration int64 `json:"endpointsObservedGeneration,omitempty"`

	// ConnectionTargets are the endpoints that the agent calls, in the order of the
	// render context: model endpoints, MCP servers, other agents, then the
	// workload's own dependencies.
	// +optional
	ConnectionTargets []AgentConnectionTarget `json:"connectionTargets,omitempty"`

	// ResolvedConnections are the connection targets whose addresses are known.
	// +optional
	ResolvedConnections []AgentResolvedConnection `json:"resolvedConnections,omitempty"`

	// PendingConnections are the connection targets whose addresses are not known
	// yet.
	// +optional
	PendingConnections []AgentPendingConnection `json:"pendingConnections,omitempty"`

	// ResourceDependencyTargets are the Resources that the agent uses: its model
	// Resources, then the workload's own Resource dependencies.
	// +optional
	ResourceDependencyTargets []ResourceDependencyTarget `json:"resourceDependencyTargets,omitempty"`

	// PendingResourceDependencies are the Resource dependencies that are not ready
	// yet.
	// +optional
	PendingResourceDependencies []PendingResourceDependency `json:"pendingResourceDependencies,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Project",type=string,JSONPath=`.spec.owner.projectName`
// +kubebuilder:printcolumn:name="Agent",type=string,JSONPath=`.spec.owner.agentName`
// +kubebuilder:printcolumn:name="Environment",type=string,JSONPath=`.spec.environment`
// +kubebuilder:printcolumn:name="Release",type=string,JSONPath=`.spec.releaseName`
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// AgentReleaseBinding is the Schema for the agentreleasebindings API. It binds an
// AgentRelease to one environment, with the settings of that environment.
type AgentReleaseBinding struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   AgentReleaseBindingSpec   `json:"spec,omitempty"`
	Status AgentReleaseBindingStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// AgentReleaseBindingList contains a list of AgentReleaseBinding.
type AgentReleaseBindingList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []AgentReleaseBinding `json:"items"`
}

// GetConditions returns the conditions of the AgentReleaseBinding.
func (b *AgentReleaseBinding) GetConditions() []metav1.Condition {
	return b.Status.Conditions
}

// SetConditions sets the conditions of the AgentReleaseBinding.
func (b *AgentReleaseBinding) SetConditions(conditions []metav1.Condition) {
	b.Status.Conditions = conditions
}

func init() {
	SchemeBuilder.Register(&AgentReleaseBinding{}, &AgentReleaseBindingList{})
}
