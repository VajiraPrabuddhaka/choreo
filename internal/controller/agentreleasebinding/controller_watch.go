// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agentreleasebinding

import (
	"context"
	"maps"

	apiequality "k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/controller"
)

// Field indexes of AgentReleaseBindings, local to this controller.
const (
	// releaseNameIndex indexes a binding by the AgentRelease it binds.
	releaseNameIndex = "agentreleasebinding.spec.releaseName"

	// connectionTargetsIndex indexes a binding by the endpoints it depends on, so a
	// provider whose endpoints change finds its consumers.
	connectionTargetsIndex = "agentreleasebinding.status.connectionTargets"

	// resourceDependencyTargetsIndex indexes a binding by the Resources it uses.
	resourceDependencyTargetsIndex = "agentreleasebinding.status.resourceDependencyTargets"
)

// componentTargetKey and agentTargetKey name a provider in one environment.
func componentTargetKey(namespace, project, component, environment string) string {
	return "component/" + namespace + "/" + project + "/" + component + "/" + environment
}

func agentTargetKey(namespace, project, agent, environment string) string {
	return "agent/" + namespace + "/" + project + "/" + agent + "/" + environment
}

func resourceTargetKey(namespace, project, resource, environment string) string {
	return namespace + "/" + project + "/" + resource + "/" + environment
}

func indexReleaseName(obj client.Object) []string {
	b := obj.(*openchoreov1alpha1.AgentReleaseBinding)
	if b.Spec.ReleaseName == "" {
		return nil
	}
	return []string{b.Spec.ReleaseName}
}

func indexConnectionTargets(obj client.Object) []string {
	b := obj.(*openchoreov1alpha1.AgentReleaseBinding)
	seen := map[string]bool{}
	var keys []string
	for _, t := range b.Status.ConnectionTargets {
		key := componentTargetKey(t.Namespace, t.Project, t.Component, t.Environment)
		if t.Agent != "" {
			key = agentTargetKey(t.Namespace, t.Project, t.Agent, t.Environment)
		}
		if !seen[key] {
			seen[key] = true
			keys = append(keys, key)
		}
	}
	return keys
}

func indexResourceDependencyTargets(obj client.Object) []string {
	b := obj.(*openchoreov1alpha1.AgentReleaseBinding)
	seen := map[string]bool{}
	var keys []string
	for _, t := range b.Status.ResourceDependencyTargets {
		key := resourceTargetKey(t.Namespace, t.Project, t.ResourceName, t.Environment)
		if !seen[key] {
			seen[key] = true
			keys = append(keys, key)
		}
	}
	return keys
}

func (r *Reconciler) setupIndexes(ctx context.Context, mgr ctrl.Manager) error {
	indexer := mgr.GetFieldIndexer()
	binding := &openchoreov1alpha1.AgentReleaseBinding{}
	if err := indexer.IndexField(ctx, binding, releaseNameIndex, indexReleaseName); err != nil {
		return err
	}
	if err := indexer.IndexField(ctx, binding, connectionTargetsIndex, indexConnectionTargets); err != nil {
		return err
	}
	return indexer.IndexField(ctx, binding, resourceDependencyTargetsIndex, indexResourceDependencyTargets)
}

// listBindings returns a request for each binding that matches opts.
func (r *Reconciler) listBindings(ctx context.Context, opts ...client.ListOption) []reconcile.Request {
	list := &openchoreov1alpha1.AgentReleaseBindingList{}
	if err := r.List(ctx, list, opts...); err != nil {
		log.FromContext(ctx).Error(err, "Failed to list AgentReleaseBindings")
		return nil
	}
	requests := make([]reconcile.Request, 0, len(list.Items))
	for _, b := range list.Items {
		requests = append(requests, reconcile.Request{NamespacedName: types.NamespacedName{Name: b.Name, Namespace: b.Namespace}})
	}
	return requests
}

// bindingsForRelease maps an AgentRelease to the bindings that bind it, so a binding
// that names a release before it exists renders once it does.
func (r *Reconciler) bindingsForRelease(ctx context.Context, obj client.Object) []reconcile.Request {
	return r.listBindings(ctx, client.InNamespace(obj.GetNamespace()), client.MatchingFields{releaseNameIndex: obj.GetName()})
}

// bindingsForAgent maps an Agent to its bindings.
func (r *Reconciler) bindingsForAgent(ctx context.Context, obj client.Object) []reconcile.Request {
	a := obj.(*openchoreov1alpha1.Agent)
	return r.listBindings(ctx, client.InNamespace(a.Namespace), client.MatchingFields{
		controller.IndexKeyAgentReleaseBindingOwner: controller.MakeAgentOwnerKey(a.Spec.Owner.ProjectName, a.Name),
	})
}

// consumersOfComponent maps a component's ReleaseBinding to the agents that call it.
func (r *Reconciler) consumersOfComponent(ctx context.Context, obj client.Object) []reconcile.Request {
	rb := obj.(*openchoreov1alpha1.ReleaseBinding)
	return r.listBindings(ctx, client.MatchingFields{connectionTargetsIndex: componentTargetKey(
		rb.Namespace, rb.Spec.Owner.ProjectName, rb.Spec.Owner.ComponentName, rb.Spec.Environment)})
}

// consumersOfAgent maps an agent's binding to the agents that call it.
func (r *Reconciler) consumersOfAgent(ctx context.Context, obj client.Object) []reconcile.Request {
	b := obj.(*openchoreov1alpha1.AgentReleaseBinding)
	return r.listBindings(ctx, client.MatchingFields{connectionTargetsIndex: agentTargetKey(
		b.Namespace, b.Spec.Owner.ProjectName, b.Spec.Owner.AgentName, b.Spec.Environment)})
}

// consumersOfResource maps a ResourceReleaseBinding to the agents that use it.
func (r *Reconciler) consumersOfResource(ctx context.Context, obj client.Object) []reconcile.Request {
	rrb := obj.(*openchoreov1alpha1.ResourceReleaseBinding)
	return r.listBindings(ctx, client.MatchingFields{resourceDependencyTargetsIndex: resourceTargetKey(
		rrb.Namespace, rrb.Spec.Owner.ProjectName, rrb.Spec.Owner.ResourceName, rrb.Spec.Environment)})
}

// bindingsInScope returns the bindings of the object's namespace, or of every
// namespace for a cluster-scoped object. Data planes and environments change rarely.
func (r *Reconciler) bindingsInScope(ctx context.Context, obj client.Object) []reconcile.Request {
	if obj.GetNamespace() == "" {
		return r.listBindings(ctx)
	}
	return r.listBindings(ctx, client.InNamespace(obj.GetNamespace()))
}

// changedPredicate passes a create or a delete, and an update where watched differs
// between the old and the new object. A consumer only needs to know when what it
// reads from a provider changes.
func changedPredicate(watched func(client.Object) any) predicate.Predicate {
	return predicate.Funcs{
		CreateFunc: func(event.CreateEvent) bool { return true },
		DeleteFunc: func(event.DeleteEvent) bool { return true },
		UpdateFunc: func(e event.UpdateEvent) bool {
			return !apiequality.Semantic.DeepEqual(watched(e.ObjectOld), watched(e.ObjectNew))
		},
		GenericFunc: func(event.GenericEvent) bool { return false },
	}
}

// componentEndpoints is what a consumer reads from a component's ReleaseBinding.
func componentEndpoints(obj client.Object) any {
	rb := obj.(*openchoreov1alpha1.ReleaseBinding)
	return []any{rb.Spec.State, rb.Spec.ReleaseName, rb.Status.Endpoints}
}

// agentEndpoints is what a consumer reads from an agent's binding.
func agentEndpoints(obj client.Object) any {
	b := obj.(*openchoreov1alpha1.AgentReleaseBinding)
	return []any{b.Spec.State, b.Spec.ReleaseName, b.Status.Endpoints}
}

// resourceOutputs is what a consumer reads from a ResourceReleaseBinding.
func resourceOutputs(obj client.Object) any {
	rrb := obj.(*openchoreov1alpha1.ResourceReleaseBinding)
	return []any{rrb.Status.Outputs, rrb.Status.Conditions}
}

// renderInputs is what a render reads from a data plane: its spec and annotations.
func renderInputs(obj client.Object) any {
	annotations := maps.Clone(obj.GetAnnotations())
	switch dp := obj.(type) {
	case *openchoreov1alpha1.DataPlane:
		return []any{dp.Spec, annotations}
	case *openchoreov1alpha1.ClusterDataPlane:
		return []any{dp.Spec, annotations}
	}
	return annotations
}
