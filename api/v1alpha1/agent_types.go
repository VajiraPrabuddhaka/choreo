// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// AgentTypeRefKind defines the kind of agent type referenced by an AgentTypeRef.
// +kubebuilder:validation:Enum=AgentType;ClusterAgentType
type AgentTypeRefKind string

const (
	// AgentTypeRefKindAgentType references a namespace-scoped AgentType.
	AgentTypeRefKindAgentType AgentTypeRefKind = "AgentType"

	// AgentTypeRefKindClusterAgentType references a cluster-scoped ClusterAgentType.
	AgentTypeRefKindClusterAgentType AgentTypeRefKind = "ClusterAgentType"
)

// AgentTypeRef references the AgentType or ClusterAgentType of an Agent.
type AgentTypeRef struct {
	// Kind is the kind of the type (AgentType or ClusterAgentType).
	// +optional
	// +kubebuilder:default=AgentType
	Kind AgentTypeRefKind `json:"kind,omitempty"`

	// Name is the name of the type (e.g., agent-service).
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`
	Name string `json:"name"`
}

// AgentSpec defines the desired state of Agent.
// +kubebuilder:validation:XValidation:rule="!(has(self.workload) && has(self.workflow))",message="spec.workload and spec.workflow cannot both be set; a build writes a Workload object"
// +kubebuilder:validation:XValidation:rule="!has(self.autoBuild) || !self.autoBuild || has(self.workflow)",message="spec.autoBuild needs spec.workflow"
type AgentSpec struct {
	// Owner is the project of the agent.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="spec.owner is immutable"
	Owner AgentOwner `json:"owner"`

	// AgentType is the type of the agent. To run the agent on another type, delete
	// the Agent and create it again under the same name.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="spec.agentType cannot be changed after creation"
	AgentType AgentTypeRef `json:"agentType"`

	// AutoDeploy deploys each new release to the first environment of the project's
	// deployment pipeline.
	// +optional
	AutoDeploy bool `json:"autoDeploy,omitempty"`

	// AutoBuild builds when code is pushed to the repository. It needs workflow.
	// Agents do not build on a push yet, so start a build with a WorkflowRun.
	// +optional
	AutoBuild *bool `json:"autoBuild,omitempty"`

	// Workflow is the workflow that builds the image. It has to be in the type's
	// allowedWorkflows. A build writes a Workload object named <agent>-workload,
	// owned by the Agent, and the Agent takes its workload from that object. It
	// cannot be set together with workload.
	// +optional
	Workflow *ComponentWorkflowConfig `json:"workflow,omitempty"`

	// Parameters are values for the type's parameters schema.
	// +optional
	// +kubebuilder:pruning:PreserveUnknownFields
	// +kubebuilder:validation:Schemaless
	Parameters *runtime.RawExtension `json:"parameters,omitempty"`

	// Traits are traits that the developer attaches. Each has to be in the type's
	// allowedTraits.
	// +optional
	Traits []ComponentTrait `json:"traits,omitempty"`

	// SystemPrompt is the system prompt of the agent, inline in value or read from a
	// file of the workload with valueFrom. The release freezes the text, and the type
	// decides how it reaches the runtime.
	// +optional
	SystemPrompt *AgentSystemPrompt `json:"systemPrompt,omitempty"`

	// Models are the models that the agent calls. A model is always called as the
	// agent itself.
	// +optional
	Models *AgentModels `json:"models,omitempty"`

	// Tools are the MCP servers and the other agents that the agent calls.
	// +optional
	Tools *AgentTools `json:"tools,omitempty"`

	// Workspace is the content that the agent works with: its files and folders,
	// such as its skills.
	// +optional
	Workspace *AgentWorkspace `json:"workspace,omitempty"`

	// Workload is the workload of the agent, inline, for an agent that is not built
	// by OpenChoreo. It takes the place of the Workload object that a build writes,
	// and it cannot be set together with workflow.
	// +optional
	Workload *WorkloadTemplateSpec `json:"workload,omitempty"`
}

// AgentOwner names the project of an Agent.
type AgentOwner struct {
	// ProjectName is the name of the project.
	// +kubebuilder:validation:MinLength=1
	ProjectName string `json:"projectName"`
}

// AgentSystemPrompt is the system prompt of an Agent. Exactly one of value and
// valueFrom is set.
// +kubebuilder:validation:XValidation:rule="has(self.value) != has(self.valueFrom)",message="set exactly one of value and valueFrom"
type AgentSystemPrompt struct {
	// Value is the text of the prompt.
	// +optional
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=65536
	Value string `json:"value,omitempty"`

	// ValueFrom reads the prompt from a file of the Agent's workload.
	// +optional
	ValueFrom *AgentSystemPromptValueFrom `json:"valueFrom,omitempty"`
}

// AgentSystemPromptValueFrom is where the system prompt of an Agent is read from.
type AgentSystemPromptValueFrom struct {
	// WorkloadFile is the key of a file of the Agent's workload (container.files of
	// spec.workload, or of the Workload object that a build writes) that holds the
	// prompt, such as a prompt.md of the agent's source. The file needs an inline
	// value, as a file from secretKeyRef cannot be read. When the text starts with a
	// YAML frontmatter block (a first line of "---" up to the next "---" line), the
	// block is removed and the text after it is the prompt. The prompt cannot be empty
	// or larger than 65536 bytes.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	WorkloadFile string `json:"workloadFile"`
}

// AgentModels lists the models that an agent calls.
type AgentModels struct {
	// Resources are models that Resources of the agent's project provide. The
	// outputs of each Resource reach the agent under the env names in envBindings.
	// +optional
	// +listType=map
	// +listMapKey=ref
	// +kubebuilder:validation:MaxItems=20
	Resources []WorkloadResourceDependency `json:"resources,omitempty"`

	// Endpoints are models that Endpoints serve, such as a proxy in front of a hosted
	// provider that holds the provider's key. The outputs of each Endpoint reach the
	// agent under the env names in envBindings. An Endpoint does not publish outputs
	// yet, so a model Endpoint has no effect for now.
	// +optional
	// +listType=map
	// +listMapKey=ref
	// +kubebuilder:validation:MaxItems=20
	Endpoints []AgentModelEndpoint `json:"endpoints,omitempty"`
}

// AgentModelEndpoint is a model that an Endpoint serves.
type AgentModelEndpoint struct {
	// Ref is the name of the Endpoint.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	Ref string `json:"ref"`

	// Project is the project of the Endpoint. If empty, it is the agent's project.
	// +optional
	Project string `json:"project,omitempty"`

	// Visibility is the visibility level at which the agent consumes the Endpoint. An
	// Endpoint has an address for each of its visibilities, and the agent gets the one
	// of this level.
	// +kubebuilder:validation:Required
	Visibility EndpointVisibility `json:"visibility"`

	// EnvBindings maps an output of the Endpoint to the name of an env var.
	// +optional
	// +kubebuilder:validation:MaxProperties=50
	// +kubebuilder:validation:XValidation:rule="self.all(k, k.size() > 0 && self[k].size() > 0)",message="envBindings keys (output names) and values (env var names) cannot be empty"
	EnvBindings map[string]string `json:"envBindings,omitempty"`
}

// AgentTools lists what the model of an agent can call.
type AgentTools struct {
	// MCP are the MCP servers that the agent calls.
	// +optional
	// +kubebuilder:validation:MaxItems=50
	MCP []AgentMCPTool `json:"mcp,omitempty"`

	// A2A are the other agents that the agent calls over A2A.
	// +optional
	// +kubebuilder:validation:MaxItems=50
	A2A []AgentA2ATool `json:"a2a,omitempty"`
}

// AgentMCPTool is an MCP server that an agent calls: an endpoint of a Component, or
// an Endpoint, such as one that a gateway serves in front of several MCP servers.
// Exactly one of component and endpoint is set. Each entry asks for a credential for
// the server and a network path to it. The owners of the server decide whether to
// accept the agent.
// +kubebuilder:validation:XValidation:rule="has(self.component) != has(self.endpoint)",message="set exactly one of component and endpoint"
type AgentMCPTool struct {
	// Component is an endpoint of a Component that serves the MCP server.
	// +optional
	Component *AgentMCPComponentTarget `json:"component,omitempty"`

	// Endpoint is an Endpoint that serves the MCP server. An MCP server behind an
	// Endpoint is not resolved yet, so the entry has no effect for now.
	// +optional
	Endpoint *AgentToolEndpointTarget `json:"endpoint,omitempty"`

	// EnvBindings names the env vars that receive the resolved address.
	// +kubebuilder:validation:Required
	EnvBindings ConnectionEnvBindings `json:"envBindings"`

	// Tools are the tools of the server that the agent uses. A type can require the
	// list.
	// +optional
	// +listType=set
	// +kubebuilder:validation:MaxItems=100
	Tools []string `json:"tools,omitempty"`
}

// AgentMCPComponentTarget is an endpoint of a Component that serves an MCP server.
type AgentMCPComponentTarget struct {
	// Project is the project of the Component. If empty, it is the agent's project.
	// +optional
	Project string `json:"project,omitempty"`

	// Name is the name of the Component.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// ReleaseLine is the Component's release line. Empty targets its main line.
	// +optional
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:XValidation:rule="self != 'main'",message="main is the implicit line; omit releaseLine for it"
	// +kubebuilder:validation:XValidation:rule="self != 'default'",message="default is a reserved name; omit releaseLine for the main line"
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`
	ReleaseLine string `json:"releaseLine,omitempty"`

	// Endpoint is the name of the endpoint on the Component.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	Endpoint string `json:"endpoint"`
}

// AgentToolEndpointTarget is an Endpoint that serves a tool of an agent: an MCP
// server, or another agent.
type AgentToolEndpointTarget struct {
	// Project is the project of the Endpoint. If empty, it is the agent's project.
	// +optional
	Project string `json:"project,omitempty"`

	// Name is the name of the Endpoint.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// Visibility is the visibility level at which the agent consumes the Endpoint. An
	// Endpoint has an address for each of its visibilities, and the agent gets the one
	// of this level.
	// +kubebuilder:validation:Required
	Visibility EndpointVisibility `json:"visibility"`
}

// AgentA2ATool is another agent that an agent calls over A2A: an endpoint of an
// Agent, or an Endpoint that routes to one. Exactly one of agent and endpoint is set.
// +kubebuilder:validation:XValidation:rule="has(self.agent) != has(self.endpoint)",message="set exactly one of agent and endpoint"
type AgentA2ATool struct {
	// Agent is an endpoint of the Agent to call.
	// +optional
	Agent *AgentA2AAgentTarget `json:"agent,omitempty"`

	// Endpoint is an Endpoint that routes to the Agent to call. An agent behind an
	// Endpoint is not resolved yet, so the entry has no effect for now.
	// +optional
	Endpoint *AgentToolEndpointTarget `json:"endpoint,omitempty"`

	// EnvBindings names the env vars that receive the resolved address.
	// +kubebuilder:validation:Required
	EnvBindings ConnectionEnvBindings `json:"envBindings"`
}

// AgentA2AAgentTarget is an endpoint of an Agent that another agent calls.
type AgentA2AAgentTarget struct {
	// Project is the project of the Agent. If empty, it is the calling agent's
	// project.
	// +optional
	Project string `json:"project,omitempty"`

	// Name is the name of the Agent.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// Endpoint is the name of the endpoint on the Agent.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	Endpoint string `json:"endpoint"`
}

// AgentWorkspace is the content that an agent works with.
type AgentWorkspace struct {
	// Volumes are the files and folders that the agent works with, such as its
	// skills. The AgentType decides how each one is fetched and mounted, and only
	// the data plane fetches it.
	// +optional
	// +listType=map
	// +listMapKey=name
	// +kubebuilder:validation:MaxItems=50
	Volumes []AgentWorkspaceVolume `json:"volumes,omitempty"`
}

// AgentWorkspaceVolume is a file or a folder that an agent works with.
type AgentWorkspaceVolume struct {
	// Name is unique in the Agent.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`
	Name string `json:"name"`

	// Type says what the volume is, such as skill or git. The AgentType gives each
	// type its meaning, and a rule of the AgentType can refuse a type that it does
	// not handle.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`
	Type string `json:"type"`

	// Parameters are the values that the AgentType reads for the volume, such as the
	// image of a skill. They are kept as written.
	// +optional
	// +kubebuilder:pruning:PreserveUnknownFields
	// +kubebuilder:validation:Type=object
	Parameters *runtime.RawExtension `json:"parameters,omitempty"`
}

// AgentStatus defines the observed state of Agent.
type AgentStatus struct {
	// ObservedGeneration is the generation that the controller has seen.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// Conditions hold Ready, with a reason when it is False.
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// LatestRelease is the name and the hash of the latest AgentRelease.
	// +optional
	LatestRelease *LatestRelease `json:"latestRelease,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Project",type=string,JSONPath=`.spec.owner.projectName`
// +kubebuilder:printcolumn:name="AgentType",type=string,JSONPath=`.spec.agentType.name`
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`
// +kubebuilder:printcolumn:name="Release",type=string,JSONPath=`.status.latestRelease.name`
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// Agent is the Schema for the agents API. A developer writes it to run an AI agent:
// it names an AgentType and says what the agent is, with its system prompt, models,
// tools and workspace. The AgentType decides how the agent runs.
type Agent struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   AgentSpec   `json:"spec,omitempty"`
	Status AgentStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// AgentList contains a list of Agent.
type AgentList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Agent `json:"items"`
}

// GetConditions returns the conditions of the Agent.
func (a *Agent) GetConditions() []metav1.Condition {
	return a.Status.Conditions
}

// SetConditions sets the conditions of the Agent.
func (a *Agent) SetConditions(conditions []metav1.Condition) {
	a.Status.Conditions = conditions
}

func init() {
	SchemeBuilder.Register(&Agent{}, &AgentList{})
}
