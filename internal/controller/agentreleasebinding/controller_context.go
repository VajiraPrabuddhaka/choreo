// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agentreleasebinding

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	dpkubernetes "github.com/openchoreo/openchoreo/internal/dataplane/kubernetes"
	"github.com/openchoreo/openchoreo/internal/labels"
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

	selectors := map[string]string{
		labels.LabelKeyNamespaceName:   namespaceName,
		labels.LabelKeyProjectName:     projectName,
		labels.LabelKeyAgentName:       agentName,
		labels.LabelKeyEnvironmentName: environmentName,
		labels.LabelKeyAgentUID:        string(in.agent.UID),
		labels.LabelKeyEnvironmentUID:  string(in.environment.UID),
		labels.LabelKeyProjectUID:      string(in.project.UID),
	}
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
// resolved dependencies. Every list is non-nil, so a template can take its size.
func buildAgentContext(
	release *openchoreov1alpha1.AgentRelease,
	items []pipelinecontext.AgentDependencyItem,
	resources []pipelinecontext.AgentResourceDependencyItem,
) *pipelinecontext.AgentContext {
	project := release.Spec.Owner.ProjectName
	entries := release.Spec.Agent

	data := pipelinecontext.AgentData{
		SystemPrompt: entries.SystemPrompt,
		Models: pipelinecontext.AgentModelsData{
			Resources: make([]pipelinecontext.AgentModelResourceData, 0, len(entries.Models.Resources)),
			Endpoints: make([]pipelinecontext.AgentModelEndpointData, 0, len(entries.Models.Endpoints)),
		},
		Tools: pipelinecontext.AgentToolsData{
			MCP: make([]pipelinecontext.AgentMCPToolData, 0, len(entries.Tools.MCP)),
			A2A: make([]pipelinecontext.AgentA2AToolData, 0, len(entries.Tools.A2A)),
		},
	}
	for _, r := range entries.Models.Resources {
		data.Models.Resources = append(data.Models.Resources, pipelinecontext.AgentModelResourceData{
			Ref:          r.Ref,
			EnvBindings:  r.EnvBindings,
			FileBindings: r.FileBindings,
			ResourceType: r.ResourceType,
		})
	}
	for _, e := range entries.Models.Endpoints {
		data.Models.Endpoints = append(data.Models.Endpoints, pipelinecontext.AgentModelEndpointData{
			Project:     orDefault(e.Project, project),
			Component:   e.Component,
			ReleaseLine: e.ReleaseLine,
			Name:        e.Name,
			Visibility:  e.Visibility,
			EnvBindings: envBindingsData(e.EnvBindings),
		})
	}
	for _, t := range entries.Tools.MCP {
		data.Tools.MCP = append(data.Tools.MCP, pipelinecontext.AgentMCPToolData{
			Project:     orDefault(t.Project, project),
			Component:   t.Component,
			ReleaseLine: t.ReleaseLine,
			Name:        t.Name,
			Visibility:  t.Visibility,
			EnvBindings: envBindingsData(t.EnvBindings),
			Tools:       nonNil(t.Tools),
			OnBehalfOf:  onBehalfOf(t.OnBehalfOf),
		})
	}
	for _, a := range entries.Tools.A2A {
		data.Tools.A2A = append(data.Tools.A2A, pipelinecontext.AgentA2AToolData{
			Project:     orDefault(a.Project, project),
			Agent:       a.Agent,
			ReleaseLine: a.ReleaseLine,
			Name:        a.Name,
			Visibility:  a.Visibility,
			EnvBindings: envBindingsData(a.EnvBindings),
			OnBehalfOf:  onBehalfOf(a.OnBehalfOf),
		})
	}

	skills := make([]pipelinecontext.SkillData, 0, len(release.Spec.Skills))
	for _, s := range release.Spec.Skills {
		skills = append(skills, pipelinecontext.SkillData{Name: s.Name, Ref: s.Ref, HasScripts: s.HasScripts})
	}

	if items == nil {
		items = []pipelinecontext.AgentDependencyItem{}
	}
	if resources == nil {
		resources = []pipelinecontext.AgentResourceDependencyItem{}
	}
	return &pipelinecontext.AgentContext{
		Metadata: pipelinecontext.AgentMetadata{
			AgentName:      release.Spec.Owner.AgentName,
			AgentNamespace: release.Namespace,
		},
		Agent:        data,
		Skills:       pipelinecontext.SkillsData{Items: skills},
		Dependencies: pipelinecontext.AgentDependencies{Items: items, Resources: resources},
	}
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

func nonNil(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}

func onBehalfOf(v openchoreov1alpha1.OnBehalfOf) string {
	if v == "" {
		return string(openchoreov1alpha1.OnBehalfOfSelf)
	}
	return string(v)
}
