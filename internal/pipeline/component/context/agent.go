// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package context

// The roles of an agent's dependencies, as dependencies.items[].role and
// dependencies.resources[].role.
//
// The role of an entry under tools is the name of its list (tools.mcp gives mcp).
// A list that is added under tools later gets a role of its own, so a type can
// tell the lists apart, and can refuse a role that it does not know.
const (
	// DependencyRoleModel is a model: a Resource under models.resources, or a
	// Component endpoint under models.endpoints.
	DependencyRoleModel = "model"

	// DependencyRoleMCP is an MCP server under tools.mcp.
	DependencyRoleMCP = "mcp"

	// DependencyRoleA2A is another Agent under tools.a2a.
	DependencyRoleA2A = "a2a"
)

// AgentContext is the template context that an Agent adds to that of a Component. The
// AgentReleaseBinding controller builds it from the AgentRelease and the resolved
// dependencies. The pipeline merges it into the component context before any rule or
// template is evaluated: maps merge key by key, and any other value replaces. Its
// metadata is also merged into the context of each trait.
type AgentContext struct {
	// Metadata adds agentName and agentNamespace to metadata.
	Metadata AgentMetadata `json:"metadata"`

	// Agent holds the entries of the Agent as the release froze them. Rules read it,
	// because it shows what the developer wrote.
	Agent AgentData `json:"agent"`

	// Skills holds the skills of the Agent as the release pinned them.
	Skills SkillsData `json:"skills"`

	// Dependencies replaces dependencies.items and dependencies.resources with the
	// agent's dependencies, which carry the agent fields. The merged lists (envVars,
	// volumeMounts and volumes) stay those of the component context.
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

// AgentModelResourceData is a model Resource of an agent.
type AgentModelResourceData struct {
	// Ref is the name of the Resource.
	Ref string `json:"ref"`

	// EnvBindings maps an output of the Resource to the name of an env var.
	EnvBindings map[string]string `json:"envBindings,omitempty"`

	// FileBindings maps an output of the Resource to a mount path.
	FileBindings map[string]string `json:"fileBindings,omitempty"`

	// ResourceType is the name of the type of the Resource.
	ResourceType string `json:"resourceType"`
}

// ConnectionEnvBindingsData names the env vars that receive a resolved address.
type ConnectionEnvBindingsData struct {
	Address  string `json:"address,omitempty"`
	Host     string `json:"host,omitempty"`
	Port     string `json:"port,omitempty"`
	BasePath string `json:"basePath,omitempty"`
}

// AgentModelEndpointData is a model that another Component serves. Project is the
// agent's own when the Agent leaves it out.
type AgentModelEndpointData struct {
	Project     string                    `json:"project"`
	Component   string                    `json:"component"`
	ReleaseLine string                    `json:"releaseLine,omitempty"`
	Name        string                    `json:"name"`
	Visibility  string                    `json:"visibility"`
	EnvBindings ConnectionEnvBindingsData `json:"envBindings"`
}

// AgentToolsData lists what the model of an agent can call.
type AgentToolsData struct {
	// MCP are the MCP servers that the agent calls.
	MCP []AgentMCPToolData `json:"mcp"`

	// A2A are the other agents that the agent calls.
	A2A []AgentA2AToolData `json:"a2a"`
}

// AgentMCPToolData is an MCP server that an agent calls. Project is the agent's own
// when the Agent leaves it out.
type AgentMCPToolData struct {
	Project     string                    `json:"project"`
	Component   string                    `json:"component"`
	ReleaseLine string                    `json:"releaseLine,omitempty"`
	Name        string                    `json:"name"`
	Visibility  string                    `json:"visibility"`
	EnvBindings ConnectionEnvBindingsData `json:"envBindings"`

	// Tools are the tools of the server that the agent uses. Empty when the Agent
	// lists none.
	Tools []string `json:"tools"`

	// OnBehalfOf is self or caller.
	OnBehalfOf string `json:"onBehalfOf"`
}

// AgentA2AToolData is another agent that an agent calls. Project is the agent's own
// when the Agent leaves it out.
type AgentA2AToolData struct {
	Project     string                    `json:"project"`
	Agent       string                    `json:"agent"`
	ReleaseLine string                    `json:"releaseLine,omitempty"`
	Name        string                    `json:"name"`
	Visibility  string                    `json:"visibility"`
	EnvBindings ConnectionEnvBindingsData `json:"envBindings"`

	// OnBehalfOf is self or caller.
	OnBehalfOf string `json:"onBehalfOf"`
}

// SkillsData holds the skills of an agent: ${skills.items}.
type SkillsData struct {
	Items []SkillData `json:"items"`
}

// SkillData is a skill of an agent, as the release pinned it.
type SkillData struct {
	// Name is the name of the skill.
	Name string `json:"name"`

	// Ref is an image pinned by digest that holds the skill's files.
	Ref string `json:"ref"`

	// HasScripts is true when the skill has a scripts/ directory.
	HasScripts bool `json:"hasScripts"`
}

// AgentDependencies holds the dependencies of an agent, with their agent fields.
type AgentDependencies struct {
	// Items are the endpoint dependencies: model endpoints, then MCP servers, then
	// other agents, then the workload's own.
	Items []AgentDependencyItem `json:"items"`

	// Resources are the Resource dependencies that are ready: model Resources, then
	// the workload's own.
	Resources []AgentResourceDependencyItem `json:"resources"`
}

// AgentDependencyItem is an endpoint dependency of an agent. An item that is not
// resolved yet has no env vars, no targetPort and no url.
type AgentDependencyItem struct {
	// Namespace is the control plane namespace of the target.
	Namespace string `json:"namespace"`

	// Project is the project of the target.
	Project string `json:"project"`

	// Component is the target Component. Absent when the target is an Agent.
	Component string `json:"component,omitempty"`

	// Agent is the target Agent, set in place of component.
	Agent string `json:"agent,omitempty"`

	// Endpoint is the name of the endpoint on the target.
	Endpoint string `json:"endpoint"`

	// Visibility is the visibility level at which the agent consumes the endpoint.
	Visibility string `json:"visibility"`

	// EnvVars are the env vars with the resolved address.
	EnvVars []EnvVarEntry `json:"envVars"`

	// Role is model, mcp or a2a, and empty for a dependency of the workload.
	Role string `json:"role"`

	// Audience is the target's own ID, <namespace>/<project>/<name>@<environment>. A
	// token for this dependency names it.
	Audience string `json:"audience"`

	// OnBehalfOf is self or caller. A model is always self.
	OnBehalfOf string `json:"onBehalfOf"`

	// Tools are the MCP tools that the Agent lists. Empty for a model or an agent.
	Tools []string `json:"tools"`

	// TargetPort is the pod port behind the target's Service. Absent until the
	// dependency resolves.
	TargetPort int32 `json:"targetPort,omitempty"`

	// URL is the resolved address. Absent until the dependency resolves.
	URL *DependencyURL `json:"url,omitempty"`
}

// ConnectionItem returns the item as the component context holds it, which is what
// the pipeline merges the dependencies' env vars from.
func (i *AgentDependencyItem) ConnectionItem() ConnectionItem {
	component := i.Component
	if component == "" {
		component = i.Agent
	}
	return ConnectionItem{
		Namespace:  i.Namespace,
		Project:    i.Project,
		Component:  component,
		Endpoint:   i.Endpoint,
		Visibility: i.Visibility,
		EnvVars:    i.EnvVars,
	}
}

// DependencyURL is the resolved address of a dependency.
type DependencyURL struct {
	// Scheme is the scheme of the address (e.g., http).
	Scheme string `json:"scheme"`

	// Origin is scheme://host:port.
	Origin string `json:"origin"`

	// Path is the base path of the endpoint.
	Path string `json:"path"`
}

// AgentResourceDependencyItem is a Resource dependency of an agent.
type AgentResourceDependencyItem struct {
	ResourceDependencyItem

	// Role is model for a model Resource, and empty for a dependency of the workload.
	Role string `json:"role"`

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
	Skills             SkillsData              `json:"skills"`
}

// AgentTypeMetadata is the metadata of a component with the fields an Agent adds.
type AgentTypeMetadata struct {
	MetadataContext
	AgentMetadata
}

// AgentTypeDependencies is the dependencies context of an agent: its items and
// resources, and the lists merged from them.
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
