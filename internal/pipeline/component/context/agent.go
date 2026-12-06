// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package context

// AgentContext is the template context that an Agent adds to that of a Component. The
// AgentReleaseBinding controller builds it from the AgentRelease and the resolved
// dependencies. The pipeline merges it into the component context before any rule or
// template is evaluated: maps merge key by key, and any other value replaces. Its
// metadata is also merged into the context of each trait.
type AgentContext struct {
	// Metadata adds agentName and agentNamespace to metadata.
	Metadata AgentMetadata `json:"metadata"`

	// Agent holds the entries of the Agent as the release froze them, each with what
	// the binding resolved for it in the environment. A rule reads what the developer
	// wrote, and a template reads the resolved address next to it.
	Agent AgentData `json:"agent"`

	// Workspace holds the workspace of the Agent as the release froze it.
	Workspace WorkspaceData `json:"workspace"`

	// Dependencies replaces dependencies.items and dependencies.resources with the
	// dependencies of the workload alone: the models and the tools of the agent are
	// under agent. The merged lists (envVars, volumeMounts and volumes) stay those of
	// the component context, which hold the env vars, mounts and volumes of every
	// dependency, those of the models and the tools included.
	Dependencies AgentDependencies `json:"dependencies"`
}

// AgentMetadata holds the metadata fields that an Agent adds.
type AgentMetadata struct {
	// AgentName is the name of the Agent.
	AgentName string `json:"agentName"`

	// AgentNamespace is the control plane namespace of the Agent.
	AgentNamespace string `json:"agentNamespace"`
}

// AgentData holds the entries of an Agent: ${agent.*}.
type AgentData struct {
	// SystemPrompt is the system prompt of the agent.
	SystemPrompt string `json:"systemPrompt"`

	// Models are the models that the agent calls.
	Models AgentModelsData `json:"models"`

	// Tools are the MCP servers and the other agents that the agent calls.
	Tools AgentToolsData `json:"tools"`
}

// AgentModelsData lists the models of an agent.
type AgentModelsData struct {
	// Resources are models that Resources of the agent's project provide.
	Resources []AgentModelResourceData `json:"resources"`

	// Endpoints are models that another Component serves.
	Endpoints []AgentModelEndpointData `json:"endpoints"`
}

// AgentModelResourceData is a model Resource of an agent: the entry as the Agent wrote
// it, and what the binding resolved for it. The entry is in the list whether the
// Resource is ready or not, so a rule always sees it. Until the Resource is ready,
// ready is false, and outputs, envVars, volumeMounts and volumes are empty.
type AgentModelResourceData struct {
	// Ref is the name of the Resource.
	Ref string `json:"ref"`

	// EnvBindings maps an output of the Resource to the name of an env var.
	EnvBindings map[string]string `json:"envBindings,omitempty"`

	// FileBindings maps an output of the Resource to a mount path.
	FileBindings map[string]string `json:"fileBindings,omitempty"`

	// ResourceType is the name of the type of the Resource.
	ResourceType string `json:"resourceType"`

	// Ready says whether the Resource is ready in the environment.
	Ready bool `json:"ready"`

	// Audience is the Resource's own ID, <namespace>/<project>/<name>@<environment>. A
	// token for the model names it.
	Audience string `json:"audience"`

	// Outputs are the outputs of the Resource that have a value, by name.
	Outputs map[string]string `json:"outputs"`

	// EnvVars are the env vars that the envBindings give.
	EnvVars []EnvVarEntry `json:"envVars"`

	// VolumeMounts and Volumes are the mounts and the volumes that the fileBindings
	// give.
	VolumeMounts []VolumeMountEntry `json:"volumeMounts"`
	Volumes      []VolumeEntry      `json:"volumes"`
}

// ConnectionEnvBindingsData names the env vars that receive a resolved address.
type ConnectionEnvBindingsData struct {
	Address  string `json:"address,omitempty"`
	Host     string `json:"host,omitempty"`
	Port     string `json:"port,omitempty"`
	BasePath string `json:"basePath,omitempty"`
}

// ResolvedEndpoint holds what the binding resolves for an endpoint that an agent
// calls. Until the endpoint resolves, envVars is empty, and targetPort and url are
// absent, so has() tells the two apart.
type ResolvedEndpoint struct {
	// Namespace is the control plane namespace of the target.
	Namespace string `json:"namespace"`

	// Audience is the target's own ID, <namespace>/<project>/<name>@<environment>. A
	// token for the call names it.
	Audience string `json:"audience"`

	// EnvVars are the env vars with the resolved address.
	EnvVars []EnvVarEntry `json:"envVars"`

	// TargetPort is the pod port behind the target's Service.
	TargetPort int32 `json:"targetPort,omitempty"`

	// URL is the resolved address.
	URL *DependencyURL `json:"url,omitempty"`
}

// DependencyURL is the resolved address of an endpoint.
type DependencyURL struct {
	// Scheme is the scheme of the address (e.g., http).
	Scheme string `json:"scheme"`

	// Origin is scheme://host:port.
	Origin string `json:"origin"`

	// Path is the base path of the endpoint.
	Path string `json:"path"`
}

// AgentModelEndpointData is a model that another Component serves, with what the
// binding resolved for it. Project is the agent's own when the Agent leaves it out.
type AgentModelEndpointData struct {
	Project     string                    `json:"project"`
	Component   string                    `json:"component"`
	ReleaseLine string                    `json:"releaseLine,omitempty"`
	Endpoint    string                    `json:"endpoint"`
	Visibility  string                    `json:"visibility"`
	EnvBindings ConnectionEnvBindingsData `json:"envBindings"`

	ResolvedEndpoint
}

// AgentToolsData lists what the model of an agent can call.
type AgentToolsData struct {
	// MCP are the MCP servers that the agent calls.
	MCP []AgentMCPToolData `json:"mcp"`

	// A2A are the other agents that the agent calls.
	A2A []AgentA2AToolData `json:"a2a"`
}

// AgentMCPToolData is an MCP server that an agent calls, with what the binding
// resolved for it. Project is the agent's own when the Agent leaves it out.
type AgentMCPToolData struct {
	Project     string                    `json:"project"`
	Component   string                    `json:"component"`
	ReleaseLine string                    `json:"releaseLine,omitempty"`
	Endpoint    string                    `json:"endpoint"`
	Visibility  string                    `json:"visibility"`
	EnvBindings ConnectionEnvBindingsData `json:"envBindings"`

	// Tools are the tools of the server that the agent uses. Empty when the Agent
	// lists none.
	Tools []string `json:"tools"`

	ResolvedEndpoint
}

// AgentA2AToolData is another agent that an agent calls, with what the binding
// resolved for it. Project is the agent's own when the Agent leaves it out.
type AgentA2AToolData struct {
	Project     string                    `json:"project"`
	Agent       string                    `json:"agent"`
	Endpoint    string                    `json:"endpoint"`
	Visibility  string                    `json:"visibility"`
	EnvBindings ConnectionEnvBindingsData `json:"envBindings"`

	ResolvedEndpoint
}

// WorkspaceData holds the workspace of an agent: ${workspace.volumes}.
type WorkspaceData struct {
	Volumes []WorkspaceVolumeData `json:"volumes"`
}

// WorkspaceVolumeData is a file or a folder that an agent works with, as the Agent
// wrote it. A type decides how the data plane fetches and mounts it.
type WorkspaceVolumeData struct {
	// Name is the name of the volume.
	Name string `json:"name"`

	// Type says what the volume is, such as skill or git.
	Type string `json:"type"`

	// Parameters are the values of the volume as the Agent wrote them. Empty when the
	// Agent set none.
	Parameters map[string]any `json:"parameters"`
}

// AgentDependencies holds the dependencies of the workload of an agent, which are
// those under workload.dependencies. They are the items and the resources of a
// component's dependencies, each with what the binding resolved for it.
type AgentDependencies struct {
	// Items are the endpoint dependencies of the workload.
	Items []AgentDependencyItem `json:"items"`

	// Resources are the Resource dependencies of the workload that are ready.
	Resources []AgentResourceDependencyItem `json:"resources"`
}

// AgentDependencyItem is an endpoint dependency of the workload of an agent: an item
// of a component's dependencies, with what the binding resolved for it.
type AgentDependencyItem struct {
	// Project is the project of the target.
	Project string `json:"project"`

	// Component is the target Component, or the target Agent of a dependency on an
	// agent.
	Component string `json:"component"`

	// Endpoint is the name of the endpoint on the target.
	Endpoint string `json:"endpoint"`

	// Visibility is the visibility level at which the agent consumes the endpoint.
	Visibility string `json:"visibility"`

	ResolvedEndpoint
}

// AgentResourceDependencyItem is a Resource dependency of the workload of an agent: an
// item of a component's dependencies, with the ID and the outputs of the Resource.
type AgentResourceDependencyItem struct {
	ResourceDependencyItem

	// Audience is the Resource's own ID, <namespace>/<project>/<name>@<environment>.
	Audience string `json:"audience"`

	// Outputs are the outputs of the Resource that have a value, by name.
	Outputs map[string]string `json:"outputs"`
}

// ToMap returns the context as a map for CEL evaluation. Every number becomes a
// double, as in the rest of the context.
func (a *AgentContext) ToMap() map[string]any {
	result, err := structToMap(a)
	if err != nil {
		return map[string]any{}
	}
	return result
}

// MetadataMap returns only the metadata of the context, which is what a trait context
// gets.
func (a *AgentContext) MetadataMap() map[string]any {
	result, err := structToMap(struct {
		Metadata AgentMetadata `json:"metadata"`
	}{a.Metadata})
	if err != nil {
		return map[string]any{}
	}
	return result
}

// MergeContext merges src into dst: maps merge key by key, and any other value
// replaces. Lists are values, so a list in src replaces the list in dst.
func MergeContext(dst, src map[string]any) {
	for k, v := range src {
		if sm, ok := v.(map[string]any); ok {
			if dm, ok := dst[k].(map[string]any); ok {
				MergeContext(dm, sm)
				continue
			}
		}
		dst[k] = v
	}
}

// AgentTypeContext is the full context that the expressions of an AgentType read:
// the component context with the fields of an AgentContext merged in. It is not built
// at render time. Admission reflects over it to type-check an AgentType, so it has to
// list every field of ComponentContext.
type AgentTypeContext struct {
	Metadata           AgentTypeMetadata       `json:"metadata"`
	DataPlane          DataPlaneData           `json:"dataplane"`
	Environment        EnvironmentData         `json:"environment"`
	Gateway            *GatewayData            `json:"gateway,omitempty"`
	Parameters         map[string]any          `json:"parameters"`
	EnvironmentConfigs map[string]any          `json:"environmentConfigs"`
	Workload           WorkloadData            `json:"workload"`
	Configurations     ContainerConfigurations `json:"configurations"`
	Dependencies       AgentTypeDependencies   `json:"dependencies"`
	Derived            DerivedContext          `json:"derived"`
	Agent              AgentData               `json:"agent"`
	Workspace          WorkspaceData           `json:"workspace"`
}

// AgentTypeMetadata is the metadata of a component with the fields an Agent adds.
type AgentTypeMetadata struct {
	MetadataContext
	AgentMetadata
}

// AgentTypeDependencies is the dependencies context of an agent: the items and the
// resources of its workload, and the lists merged from every dependency, those of its
// models and tools included.
type AgentTypeDependencies struct {
	Items        []AgentDependencyItem         `json:"items"`
	Resources    []AgentResourceDependencyItem `json:"resources"`
	EnvVars      []EnvVarEntry                 `json:"envVars"`
	VolumeMounts []VolumeMountEntry            `json:"volumeMounts"`
	Volumes      []VolumeEntry                 `json:"volumes"`
}

// ReadyWhenContext is the context that a readyWhen expression reads, besides
// parameters and environmentConfigs. Applied maps the id of each resource to the
// object as the data plane reports it. Admission reflects over it to type-check a
// readyWhen expression.
type ReadyWhenContext struct {
	Metadata  AgentTypeMetadata `json:"metadata"`
	DataPlane DataPlaneData     `json:"dataplane"`
	Applied   map[string]any    `json:"applied"`
}

// ReadyWhenContextKeys are the keys of a render context that a readyWhen expression
// may read, besides applied.
var ReadyWhenContextKeys = []string{"metadata", "parameters", "environmentConfigs", "dataplane"}
