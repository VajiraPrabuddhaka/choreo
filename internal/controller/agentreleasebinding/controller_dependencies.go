// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agentreleasebinding

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/controller"
	"github.com/openchoreo/openchoreo/internal/controller/releasebinding"
	"github.com/openchoreo/openchoreo/internal/controller/resourcereleasebinding"
	pipelinecontext "github.com/openchoreo/openchoreo/internal/pipeline/component/context"
)

// dependency is one endpoint dependency of an agent, in the order of the render
// context: model endpoints, MCP servers, other agents, then the workload's own.
type dependency struct {
	target      openchoreov1alpha1.AgentConnectionTarget
	envBindings openchoreov1alpha1.ConnectionEnvBindings
	role        string
	onBehalfOf  string
	tools       []string
}

// name returns the name of the target, a Component or an Agent.
func (d *dependency) name() string {
	if d.target.Agent != "" {
		return d.target.Agent
	}
	return d.target.Component
}

// resolution is the address of a dependency that resolved.
type resolution struct {
	url        openchoreov1alpha1.EndpointURL
	targetPort int32
}

// collectDependencies lists the endpoint dependencies that the release froze, in
// order. A dependency without a project is in the agent's own project.
func collectDependencies(binding *openchoreov1alpha1.AgentReleaseBinding, release *openchoreov1alpha1.AgentRelease) []dependency {
	project := binding.Spec.Owner.ProjectName
	target := func(targetProject, component, agent, releaseLine, endpoint, visibility string) openchoreov1alpha1.AgentConnectionTarget {
		return openchoreov1alpha1.AgentConnectionTarget{
			Namespace:   binding.Namespace,
			Project:     orDefault(targetProject, project),
			Component:   component,
			Agent:       agent,
			ReleaseLine: releaseLine,
			Endpoint:    endpoint,
			Visibility:  openchoreov1alpha1.EndpointVisibility(visibility),
			Environment: binding.Spec.Environment,
		}
	}

	entries := release.Spec.Agent
	workloadDeps := release.Spec.Workload.GetDependencyEndpoints()
	deps := make([]dependency, 0, len(entries.Models.Endpoints)+len(entries.Tools.MCP)+len(entries.Tools.A2A)+len(workloadDeps))
	for _, m := range entries.Models.Endpoints {
		deps = append(deps, dependency{
			target:      target(m.Project, m.Component, "", m.ReleaseLine, m.Name, m.Visibility),
			envBindings: m.EnvBindings,
			role:        pipelinecontext.DependencyRoleModel,
			onBehalfOf:  string(openchoreov1alpha1.OnBehalfOfSelf),
		})
	}
	for _, t := range entries.Tools.MCP {
		deps = append(deps, dependency{
			target:      target(t.Project, t.Component, "", t.ReleaseLine, t.Name, t.Visibility),
			envBindings: t.EnvBindings,
			role:        pipelinecontext.DependencyRoleTool,
			onBehalfOf:  onBehalfOf(t.OnBehalfOf),
			tools:       t.Tools,
		})
	}
	for _, a := range entries.Tools.A2A {
		deps = append(deps, dependency{
			target:      target(a.Project, "", a.Agent, a.ReleaseLine, a.Name, a.Visibility),
			envBindings: a.EnvBindings,
			role:        pipelinecontext.DependencyRoleSubAgent,
			onBehalfOf:  onBehalfOf(a.OnBehalfOf),
		})
	}
	for _, c := range workloadDeps {
		deps = append(deps, dependency{
			target:      target(c.Project, c.Component, "", c.ReleaseLine, c.Name, c.Visibility),
			envBindings: c.EnvBindings,
			onBehalfOf:  string(openchoreov1alpha1.OnBehalfOfSelf),
		})
	}
	return deps
}

// resolveDependencies resolves the endpoint dependencies of the release. It records
// them in the binding's status, and returns them as the render context's items: a
// dependency that does not resolve yet stays in the list without env vars, targetPort
// and url. It returns an error only for a failure to read from the API server.
func (r *Reconciler) resolveDependencies(ctx context.Context, binding *openchoreov1alpha1.AgentReleaseBinding,
	release *openchoreov1alpha1.AgentRelease) ([]pipelinecontext.AgentDependencyItem, error) {
	deps := collectDependencies(binding, release)

	targets := make([]openchoreov1alpha1.AgentConnectionTarget, 0, len(deps))
	var resolved []openchoreov1alpha1.AgentResolvedConnection
	var pending []openchoreov1alpha1.AgentPendingConnection
	items := make([]pipelinecontext.AgentDependencyItem, 0, len(deps))

	for i := range deps {
		dep := &deps[i]
		targets = append(targets, dep.target)
		res, reason, err := r.resolveDependency(ctx, dep)
		if err != nil {
			return nil, err
		}

		item := pipelinecontext.AgentDependencyItem{
			Namespace:  dep.target.Namespace,
			Project:    dep.target.Project,
			Component:  dep.target.Component,
			Agent:      dep.target.Agent,
			Endpoint:   dep.target.Endpoint,
			Visibility: string(dep.target.Visibility),
			EnvVars:    []pipelinecontext.EnvVarEntry{},
			Role:       dep.role,
			Audience:   agentID(dep.target.Namespace, dep.target.Project, dep.name(), dep.target.Environment),
			OnBehalfOf: dep.onBehalfOf,
			Tools:      nonNil(dep.tools),
		}

		if res == nil {
			pending = append(pending, openchoreov1alpha1.AgentPendingConnection{
				Namespace: dep.target.Namespace, Project: dep.target.Project,
				Component: dep.target.Component, Agent: dep.target.Agent, ReleaseLine: dep.target.ReleaseLine,
				Endpoint: dep.target.Endpoint, Reason: reason,
			})
			items = append(items, item)
			continue
		}

		resolved = append(resolved, openchoreov1alpha1.AgentResolvedConnection{
			Namespace: dep.target.Namespace, Project: dep.target.Project,
			Component: dep.target.Component, Agent: dep.target.Agent, ReleaseLine: dep.target.ReleaseLine,
			Endpoint: dep.target.Endpoint, Visibility: dep.target.Visibility,
			URL: res.url, TargetPort: res.targetPort,
		})
		item.EnvVars = releasebinding.ConnectionEnvVars(dep.envBindings, res.url)
		item.TargetPort = res.targetPort
		item.URL = &pipelinecontext.DependencyURL{Scheme: res.url.Scheme, Origin: origin(res.url), Path: res.url.Path}
		items = append(items, item)
	}

	binding.Status.ConnectionTargets = nilIfEmpty(targets)
	binding.Status.ResolvedConnections = resolved
	binding.Status.PendingConnections = pending
	return items, nil
}

// origin returns scheme://host:port of an address.
func origin(u openchoreov1alpha1.EndpointURL) string {
	o := u.Host
	if u.Scheme != "" {
		o = u.Scheme + "://" + o
	}
	if u.Port != 0 {
		o += ":" + strconv.Itoa(int(u.Port))
	}
	return o
}

// resolveDependency finds the binding of the target in the agent's environment and
// reads the address of the endpoint from its status, and the pod port behind it from
// its release. It returns the reason when the dependency does not resolve yet.
func (r *Reconciler) resolveDependency(ctx context.Context, dep *dependency) (*resolution, string, error) {
	if dep.target.Agent != "" {
		return r.resolveAgentDependency(ctx, dep)
	}
	return r.resolveComponentDependency(ctx, dep)
}

func (r *Reconciler) resolveComponentDependency(ctx context.Context, dep *dependency) (*resolution, string, error) {
	t := dep.target
	bindings := &openchoreov1alpha1.ReleaseBindingList{}
	if err := r.List(ctx, bindings, client.InNamespace(t.Namespace), client.MatchingFields{
		controller.IndexKeyReleaseBindingOwnerEnv: controller.MakeReleaseBindingOwnerEnvKey(t.Project, t.Component, t.Environment),
	}); err != nil {
		return nil, "", fmt.Errorf("failed to list ReleaseBindings of component %s/%s: %w", t.Project, t.Component, err)
	}
	items := controller.FilterReleaseBindingsByLine(bindings.Items, t.ReleaseLine)
	switch {
	case len(items) == 0:
		return nil, fmt.Sprintf("ReleaseBinding not found for component %s/%s in environment %s", t.Project, t.Component, t.Environment), nil
	case len(items) > 1:
		return nil, fmt.Sprintf("multiple ReleaseBindings found for component %s/%s in environment %s", t.Project, t.Component, t.Environment), nil
	}
	rb := &items[0]
	if rb.Spec.State == openchoreov1alpha1.ReleaseStateUndeploy {
		return nil, "component is undeployed", nil
	}
	url, reason := endpointURL(rb.Status.Endpoints, t)
	if url == nil {
		return nil, reason, nil
	}

	release := &openchoreov1alpha1.ComponentRelease{}
	if err := r.Get(ctx, types.NamespacedName{Name: rb.Spec.ReleaseName, Namespace: t.Namespace}, release); err != nil {
		if client.IgnoreNotFound(err) == nil {
			return nil, fmt.Sprintf("ComponentRelease %q of the ReleaseBinding not found", rb.Spec.ReleaseName), nil
		}
		return nil, "", fmt.Errorf("failed to get ComponentRelease %q: %w", rb.Spec.ReleaseName, err)
	}
	return &resolution{url: *url, targetPort: targetPort(release.Spec.Workload, t.Endpoint)}, "", nil
}

func (r *Reconciler) resolveAgentDependency(ctx context.Context, dep *dependency) (*resolution, string, error) {
	t := dep.target
	if t.ReleaseLine != "" {
		return nil, "an Agent has no release lines; leave releaseLine out", nil
	}
	bindings := &openchoreov1alpha1.AgentReleaseBindingList{}
	if err := r.List(ctx, bindings, client.InNamespace(t.Namespace), client.MatchingFields{
		controller.IndexKeyAgentReleaseBindingOwnerEnv: controller.MakeAgentReleaseBindingOwnerEnvKey(t.Project, t.Agent, t.Environment),
	}); err != nil {
		return nil, "", fmt.Errorf("failed to list AgentReleaseBindings of agent %s/%s: %w", t.Project, t.Agent, err)
	}
	switch {
	case len(bindings.Items) == 0:
		return nil, fmt.Sprintf("AgentReleaseBinding not found for agent %s/%s in environment %s", t.Project, t.Agent, t.Environment), nil
	case len(bindings.Items) > 1:
		return nil, fmt.Sprintf("multiple AgentReleaseBindings found for agent %s/%s in environment %s", t.Project, t.Agent, t.Environment), nil
	}
	b := &bindings.Items[0]
	if b.Spec.State == openchoreov1alpha1.ReleaseStateUndeploy {
		return nil, "agent is undeployed", nil
	}
	url, reason := endpointURL(b.Status.Endpoints, t)
	if url == nil {
		return nil, reason, nil
	}

	release := &openchoreov1alpha1.AgentRelease{}
	if err := r.Get(ctx, types.NamespacedName{Name: b.Spec.ReleaseName, Namespace: t.Namespace}, release); err != nil {
		if client.IgnoreNotFound(err) == nil {
			return nil, fmt.Sprintf("AgentRelease %q of the AgentReleaseBinding not found", b.Spec.ReleaseName), nil
		}
		return nil, "", fmt.Errorf("failed to get AgentRelease %q: %w", b.Spec.ReleaseName, err)
	}
	return &resolution{url: *url, targetPort: targetPort(release.Spec.Workload, t.Endpoint)}, "", nil
}

// endpointURL returns the address of the target's endpoint for the visibility the
// agent consumes it at, or the reason it has none yet.
func endpointURL(endpoints []openchoreov1alpha1.EndpointURLStatus, t openchoreov1alpha1.AgentConnectionTarget) (*openchoreov1alpha1.EndpointURL, string) {
	for _, ep := range endpoints {
		if ep.Name != t.Endpoint {
			continue
		}
		if url := releasebinding.ResolveURLForVisibility(ep, t.Visibility); url != nil {
			return url, ""
		}
		return nil, fmt.Sprintf("endpoint %q has no URL for visibility %s", t.Endpoint, t.Visibility)
	}
	return nil, fmt.Sprintf("endpoint %q not yet resolved", t.Endpoint)
}

// targetPort returns the pod port of an endpoint: its targetPort, or its port.
func targetPort(workload openchoreov1alpha1.WorkloadTemplateSpec, endpoint string) int32 {
	ep, ok := workload.Endpoints[endpoint]
	if !ok {
		return 0
	}
	if ep.TargetPort != 0 {
		return ep.TargetPort
	}
	return ep.Port
}

// resourceDependency is one Resource dependency of an agent.
type resourceDependency struct {
	dep  openchoreov1alpha1.WorkloadResourceDependency
	role string
}

// resolveResourceDependencies resolves the model Resources and the workload's own
// Resource dependencies from their ResourceReleaseBindings in the agent's environment.
// It records them in the binding's status, and returns the ready ones. A Resource that
// is not ready is left out.
func (r *Reconciler) resolveResourceDependencies(ctx context.Context, binding *openchoreov1alpha1.AgentReleaseBinding,
	release *openchoreov1alpha1.AgentRelease) ([]pipelinecontext.AgentResourceDependencyItem, error) {
	workloadResources := release.Spec.Workload.GetDependencyResources()
	deps := make([]resourceDependency, 0, len(release.Spec.Agent.Models.Resources)+len(workloadResources))
	for _, m := range release.Spec.Agent.Models.Resources {
		deps = append(deps, resourceDependency{dep: m.WorkloadResourceDependency, role: pipelinecontext.DependencyRoleModel})
	}
	for _, d := range workloadResources {
		deps = append(deps, resourceDependency{dep: d})
	}

	project, env := binding.Spec.Owner.ProjectName, binding.Spec.Environment
	targets := make([]openchoreov1alpha1.ResourceDependencyTarget, 0, len(deps))
	var pending []openchoreov1alpha1.PendingResourceDependency
	items := make([]pipelinecontext.AgentResourceDependencyItem, 0, len(deps))

	for _, d := range deps {
		targets = append(targets, openchoreov1alpha1.ResourceDependencyTarget{
			Namespace: binding.Namespace, Project: project, ResourceName: d.dep.Ref, Environment: env,
		})
		item, reason, err := r.resolveResourceDependency(ctx, binding, d.dep)
		if err != nil {
			return nil, err
		}
		if item == nil {
			pending = append(pending, openchoreov1alpha1.PendingResourceDependency{
				Namespace: binding.Namespace, Project: project, ResourceName: d.dep.Ref, Reason: reason,
			})
			continue
		}
		item.Role = d.role
		item.Audience = agentID(binding.Namespace, project, d.dep.Ref, env)
		items = append(items, *item)
	}

	binding.Status.ResourceDependencyTargets = nilIfEmpty(targets)
	binding.Status.PendingResourceDependencies = pending
	return items, nil
}

func (r *Reconciler) resolveResourceDependency(ctx context.Context, binding *openchoreov1alpha1.AgentReleaseBinding,
	dep openchoreov1alpha1.WorkloadResourceDependency) (*pipelinecontext.AgentResourceDependencyItem, string, error) {
	project, env := binding.Spec.Owner.ProjectName, binding.Spec.Environment
	rrbs := &openchoreov1alpha1.ResourceReleaseBindingList{}
	if err := r.List(ctx, rrbs, client.InNamespace(binding.Namespace), client.MatchingFields{
		controller.IndexKeyResourceReleaseBindingOwnerEnv: controller.MakeResourceReleaseBindingOwnerEnvKey(project, dep.Ref, env),
	}); err != nil {
		return nil, "", fmt.Errorf("failed to list ResourceReleaseBindings of %s/%s: %w", project, dep.Ref, err)
	}
	switch {
	case len(rrbs.Items) == 0:
		return nil, fmt.Sprintf("ResourceReleaseBinding not found for %s/%s in environment %s", project, dep.Ref, env), nil
	case len(rrbs.Items) > 1:
		return nil, fmt.Sprintf("multiple ResourceReleaseBindings found for %s/%s in environment %s", project, dep.Ref, env), nil
	}
	rrb := &rrbs.Items[0]
	if !isReady(rrb.Status.Conditions, string(resourcereleasebinding.ConditionReady), rrb.Generation) {
		return nil, fmt.Sprintf("ResourceReleaseBinding %q not ready", rrb.Name), nil
	}

	item, err := pipelinecontext.BuildResourceDependencyItem(dep, rrb.Status.Outputs)
	if err != nil {
		if errors.Is(err, pipelinecontext.ErrOutputNotResolved) || errors.Is(err, pipelinecontext.ErrInvalidFileBinding) {
			return nil, err.Error(), nil
		}
		return nil, "", fmt.Errorf("failed to build resource dependency item for %s: %w", dep.Ref, err)
	}
	outputs := map[string]string{}
	for _, o := range rrb.Status.Outputs {
		if o.Value != "" {
			outputs[o.Name] = o.Value
		}
	}
	return &pipelinecontext.AgentResourceDependencyItem{ResourceDependencyItem: item, Outputs: outputs}, "", nil
}

// isReady reports whether the condition is True for the object's current generation.
func isReady(conditions []metav1.Condition, conditionType string, generation int64) bool {
	c := meta.FindStatusCondition(conditions, conditionType)
	return c != nil && c.Status == metav1.ConditionTrue && c.ObservedGeneration == generation
}

func nilIfEmpty[T any](list []T) []T {
	if len(list) == 0 {
		return nil
	}
	return list
}

// setConnectionsCondition reports whether every endpoint dependency resolved.
func setConnectionsCondition(binding *openchoreov1alpha1.AgentReleaseBinding) bool {
	if len(binding.Status.ConnectionTargets) == 0 {
		controller.MarkTrueCondition(binding, ConditionConnectionsResolved, ReasonNoConnections, "No connections to resolve")
		return true
	}
	if len(binding.Status.PendingConnections) == 0 {
		controller.MarkTrueCondition(binding, ConditionConnectionsResolved, ReasonAllConnectionsResolved,
			fmt.Sprintf("All %d connections resolved", len(binding.Status.ResolvedConnections)))
		return true
	}
	controller.MarkFalseCondition(binding, ConditionConnectionsResolved, ReasonConnectionsPending,
		fmt.Sprintf("%d connections pending, %d resolved", len(binding.Status.PendingConnections), len(binding.Status.ResolvedConnections)))
	return false
}

// setResourceDependenciesCondition reports whether every Resource dependency is ready.
func setResourceDependenciesCondition(binding *openchoreov1alpha1.AgentReleaseBinding) bool {
	total := len(binding.Status.ResourceDependencyTargets)
	if total == 0 {
		controller.MarkTrueCondition(binding, ConditionResourceDependenciesReady, ReasonNoResourceDependencies,
			"No resource dependencies to resolve")
		return true
	}
	if len(binding.Status.PendingResourceDependencies) == 0 {
		controller.MarkTrueCondition(binding, ConditionResourceDependenciesReady, ReasonAllResourceDependenciesReady,
			fmt.Sprintf("All %d resource dependencies resolved", total))
		return true
	}
	controller.MarkFalseCondition(binding, ConditionResourceDependenciesReady, ReasonResourceDependenciesPending,
		fmt.Sprintf("%d resource dependencies pending, %d resolved", len(binding.Status.PendingResourceDependencies),
			total-len(binding.Status.PendingResourceDependencies)))
	return false
}

// connectionItems returns the endpoint dependencies as the component context holds
// them, which is what the pipeline merges dependencies.envVars from.
func connectionItems(items []pipelinecontext.AgentDependencyItem) []pipelinecontext.ConnectionItem {
	out := make([]pipelinecontext.ConnectionItem, 0, len(items))
	for i := range items {
		out = append(out, items[i].ConnectionItem())
	}
	return out
}

// resourceItems returns the Resource dependencies as the component context holds
// them, which is what the pipeline merges the env vars, mounts and volumes from.
func resourceItems(items []pipelinecontext.AgentResourceDependencyItem) []pipelinecontext.ResourceDependencyItem {
	out := make([]pipelinecontext.ResourceDependencyItem, 0, len(items))
	for i := range items {
		out = append(out, items[i].ResourceDependencyItem)
	}
	return out
}
