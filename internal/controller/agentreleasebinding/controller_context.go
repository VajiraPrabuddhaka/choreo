// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agentreleasebinding

import (
	"encoding/json"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/controller"
	dpkubernetes "github.com/openchoreo/openchoreo/internal/dataplane/kubernetes"
	pipelinecontext "github.com/openchoreo/openchoreo/internal/pipeline/component/context"
)

// metadataInput holds the objects the metadata of an agent's render comes from.
type metadataInput struct {
	release     *openchoreov1alpha1.AgentRelease
	agent       *openchoreov1alpha1.Agent
	project     *openchoreov1alpha1.Project
	dataPlane   *openchoreov1alpha1.DataPlane
	environment *openchoreov1alpha1.Environment
}

// buildMetadataContext names and labels the objects of an agent in an environment.
// The names and the namespace are those of a component of the same name. The labels
// and the pod selectors carry the agent's name and UID in place of a component's, so
// an egress rule selects an agent's pods by openchoreo.dev/agent. componentName and
// componentNamespace hold the agent's, for traits written for Components.
func buildMetadataContext(in metadataInput) pipelinecontext.MetadataContext {
	namespaceName := in.release.Namespace
	projectName := in.release.Spec.Owner.ProjectName
	agentName := in.release.Spec.Owner.AgentName
	environmentName := in.environment.Name

	selectors := controller.AgentPodSelectors(controller.AgentPodSelectorInput{
		NamespaceName:   namespaceName,
		ProjectName:     projectName,
		AgentName:       agentName,
		EnvironmentName: environmentName,
		AgentUID:        string(in.agent.UID),
		EnvironmentUID:  string(in.environment.UID),
		ProjectUID:      string(in.project.UID),
	})
	standardLabels := make(map[string]string, len(selectors))
	for k, v := range selectors {
		standardLabels[k] = v
	}

	return pipelinecontext.MetadataContext{
		Name: dpkubernetes.GenerateK8sName(agentName, environmentName),
		Namespace: dpkubernetes.GenerateK8sNameWithLengthLimit(dpkubernetes.MaxNamespaceNameLength,
			"dp", namespaceName, projectName, environmentName),
		ComponentNamespace: namespaceName,
		Labels:             standardLabels,
		Annotations:        map[string]string{},
		PodSelectors:       selectors,
		ComponentName:      agentName,
		ComponentUID:       string(in.agent.UID),
		ProjectName:        projectName,
		ProjectUID:         string(in.project.UID),
		DataPlaneName:      in.dataPlane.Name,
		DataPlaneUID:       string(in.dataPlane.UID),
		EnvironmentName:    environmentName,
		EnvironmentUID:     string(in.environment.UID),
	}
}

// agentID returns the ID of an agent, a tool or a model in an environment:
// <namespace>/<project>/<name>@<environment>.
func agentID(namespace, project, name, environment string) string {
	return namespace + "/" + project + "/" + name + "@" + environment
}

// buildAgentContext builds the context that the Agent adds, from its release and its
// resolved dependencies. An entry under agent holds what the developer wrote and what
// the binding resolved for it, and dependencies holds the dependencies of the workload
// alone. Every list is non-nil, so a template can take its size.
func buildAgentContext(
	release *openchoreov1alpha1.AgentRelease,
	deps []resolvedDependency,
	resources []resolvedResource,
) *pipelinecontext.AgentContext {
	data := pipelinecontext.AgentData{
		SystemPrompt: release.Spec.Agent.SystemPrompt,
		Models: pipelinecontext.AgentModelsData{
			Resources: []pipelinecontext.AgentModelResourceData{},
			Endpoints: []pipelinecontext.AgentModelEndpointData{},
		},
		Tools: pipelinecontext.AgentToolsData{
			MCP: []pipelinecontext.AgentMCPToolData{},
			A2A: []pipelinecontext.AgentA2AToolData{},
		},
	}
	dependencies := pipelinecontext.AgentDependencies{
		Items:     []pipelinecontext.AgentDependencyItem{},
		Resources: []pipelinecontext.AgentResourceDependencyItem{},
	}

	// An MCP server or an agent behind an Endpoint is not resolved yet, so it is not
	// among the dependencies, and has no entry.
	for i := range deps {
		d := &deps[i]
		t := d.target
		switch d.kind {
		case dependencyKindModel:
			data.Models.Endpoints = append(data.Models.Endpoints, pipelinecontext.AgentModelEndpointData{
				Project:          t.Project,
				Component:        t.Component,
				ReleaseLine:      t.ReleaseLine,
				Endpoint:         t.Endpoint,
				Visibility:       string(t.Visibility),
				EnvBindings:      envBindingsData(d.envBindings),
				ResolvedEndpoint: d.endpoint,
			})
		case dependencyKindMCP:
			data.Tools.MCP = append(data.Tools.MCP, pipelinecontext.AgentMCPToolData{
				Project:          t.Project,
				Component:        t.Component,
				ReleaseLine:      t.ReleaseLine,
				Endpoint:         t.Endpoint,
				Visibility:       string(t.Visibility),
				EnvBindings:      envBindingsData(d.envBindings),
				Tools:            nonNil(d.tools),
				ResolvedEndpoint: d.endpoint,
			})
		case dependencyKindA2A:
			data.Tools.A2A = append(data.Tools.A2A, pipelinecontext.AgentA2AToolData{
				Project:          t.Project,
				Agent:            t.Agent,
				Endpoint:         t.Endpoint,
				Visibility:       string(t.Visibility),
				EnvBindings:      envBindingsData(d.envBindings),
				ResolvedEndpoint: d.endpoint,
			})
		case dependencyKindWorkload:
			// A dependency on another agent is named in component, as an item of a
			// component's dependencies is.
			dependencies.Items = append(dependencies.Items, pipelinecontext.AgentDependencyItem{
				Project:          t.Project,
				Component:        d.name(),
				Endpoint:         t.Endpoint,
				Visibility:       string(t.Visibility),
				ResolvedEndpoint: d.endpoint,
			})
		}
	}

	for i := range resources {
		r := &resources[i]
		if !r.model {
			// A Resource of the workload is in the list once it is ready, as it is for a
			// component.
			if r.item != nil {
				dependencies.Resources = append(dependencies.Resources, *r.item)
			}
			continue
		}
		model := pipelinecontext.AgentModelResourceData{
			Ref:          r.dep.Ref,
			EnvBindings:  r.dep.EnvBindings,
			FileBindings: r.dep.FileBindings,
			ResourceType: r.resourceType,
			Audience:     r.audience,
			Outputs:      map[string]string{},
			EnvVars:      []pipelinecontext.EnvVarEntry{},
			VolumeMounts: []pipelinecontext.VolumeMountEntry{},
			Volumes:      []pipelinecontext.VolumeEntry{},
		}
		if r.item != nil {
			model.Ready = true
			model.Outputs = r.item.Outputs
			model.EnvVars = nonNil(r.item.EnvVars)
			model.VolumeMounts = nonNil(r.item.VolumeMounts)
			model.Volumes = nonNil(r.item.Volumes)
		}
		data.Models.Resources = append(data.Models.Resources, model)
	}

	volumes := make([]pipelinecontext.WorkspaceVolumeData, 0, len(release.Spec.Workspace.Volumes))
	for _, v := range release.Spec.Workspace.Volumes {
		volumes = append(volumes, pipelinecontext.WorkspaceVolumeData{
			Name: v.Name, Type: v.Type, Parameters: volumeParameters(v.Parameters),
		})
	}

	return &pipelinecontext.AgentContext{
		Metadata: pipelinecontext.AgentMetadata{
			AgentName:      release.Spec.Owner.AgentName,
			AgentNamespace: release.Namespace,
		},
		Agent:        data,
		Workspace:    pipelinecontext.WorkspaceData{Volumes: volumes},
		Dependencies: dependencies,
	}
}

// volumeParameters returns the parameters of a workspace volume as a map, so a
// template can read a value with has(). It is empty when the Agent set none. The CRD
// admits an object only, so a stored value always decodes.
func volumeParameters(raw *runtime.RawExtension) map[string]any {
	if raw == nil || len(raw.Raw) == 0 {
		return map[string]any{}
	}
	var out map[string]any
	if err := json.Unmarshal(raw.Raw, &out); err != nil || out == nil {
		return map[string]any{}
	}
	return out
}

// renderObjects returns the Component, the ComponentType, the traits and the Workload
// that the pipeline renders an agent from. They hold what the release froze.
func renderObjects(release *openchoreov1alpha1.AgentRelease) (
	*openchoreov1alpha1.Component, *openchoreov1alpha1.ComponentType, []openchoreov1alpha1.Trait, *openchoreov1alpha1.Workload) {
	meta := metav1.ObjectMeta{Name: release.Spec.Owner.AgentName, Namespace: release.Namespace}

	component := &openchoreov1alpha1.Component{ObjectMeta: meta}
	component.Spec.Owner.ProjectName = release.Spec.Owner.ProjectName
	if profile := release.Spec.AgentProfile; profile != nil {
		component.Spec.Parameters = profile.Parameters
		for _, t := range profile.Traits {
			component.Spec.Traits = append(component.Spec.Traits, openchoreov1alpha1.ComponentTrait(t))
		}
	}

	componentType := &openchoreov1alpha1.ComponentType{
		ObjectMeta: metav1.ObjectMeta{Name: release.Spec.AgentType.Name, Namespace: release.Namespace},
		Spec:       release.Spec.AgentType.Spec.ToComponentTypeSpec(),
	}

	traits := make([]openchoreov1alpha1.Trait, 0, len(release.Spec.Traits))
	for _, t := range release.Spec.Traits {
		traits = append(traits, openchoreov1alpha1.Trait{
			TypeMeta:   metav1.TypeMeta{Kind: string(t.Kind), APIVersion: openchoreov1alpha1.GroupVersion.String()},
			ObjectMeta: metav1.ObjectMeta{Name: t.Name, Namespace: release.Namespace},
			Spec:       t.Spec,
		})
	}

	workload := &openchoreov1alpha1.Workload{ObjectMeta: meta}
	workload.Spec.Owner = openchoreov1alpha1.WorkloadOwner{
		ProjectName:   release.Spec.Owner.ProjectName,
		ComponentName: release.Spec.Owner.AgentName,
	}
	workload.Spec.WorkloadTemplateSpec = release.Spec.Workload
	return component, componentType, traits, workload
}

// bindingSettings returns a ReleaseBinding that carries the per-environment settings
// of an AgentReleaseBinding, which is how the pipeline takes them.
func bindingSettings(binding *openchoreov1alpha1.AgentReleaseBinding) *openchoreov1alpha1.ReleaseBinding {
	rb := &openchoreov1alpha1.ReleaseBinding{ObjectMeta: binding.ObjectMeta}
	rb.Spec.Owner = openchoreov1alpha1.ReleaseBindingOwner{
		ProjectName:   binding.Spec.Owner.ProjectName,
		ComponentName: binding.Spec.Owner.AgentName,
	}
	rb.Spec.Environment = binding.Spec.Environment
	rb.Spec.ReleaseName = binding.Spec.ReleaseName
	rb.Spec.ComponentTypeEnvironmentConfigs = binding.Spec.AgentTypeEnvironmentConfigs
	rb.Spec.TraitEnvironmentConfigs = binding.Spec.TraitEnvironmentConfigs
	rb.Spec.WorkloadOverrides = binding.Spec.WorkloadOverrides
	return rb
}

func envBindingsData(b openchoreov1alpha1.ConnectionEnvBindings) pipelinecontext.ConnectionEnvBindingsData {
	return pipelinecontext.ConnectionEnvBindingsData{Address: b.Address, Host: b.Host, Port: b.Port, BasePath: b.BasePath}
}

func orDefault(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

// consumedVisibility returns the visibility level at which an agent of project
// consumes an endpoint of targetProject: project for its own project, which an empty
// targetProject also means, and namespace for another project.
func consumedVisibility(targetProject, project string) string {
	if targetProject == "" || targetProject == project {
		return string(openchoreov1alpha1.EndpointVisibilityProject)
	}
	return string(openchoreov1alpha1.EndpointVisibilityNamespace)
}

func nonNil[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}
