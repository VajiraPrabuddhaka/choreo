// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"

	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
)

// Field indexes of Agents, local to this controller.
const (
	// agentTypeRefIndex indexes an Agent by "<kind>:<name>" of its type.
	agentTypeRefIndex = "agent.spec.agentType"

	// agentModelResourceIndex indexes an Agent by the names of its model Resources.
	agentModelResourceIndex = "agent.spec.models.resources"

	// agentProjectIndex indexes an Agent by its project.
	agentProjectIndex = "agent.spec.owner.projectName"

	// agentSystemPromptConfigMapIndex indexes an Agent by the ConfigMap that holds its
	// system prompt.
	agentSystemPromptConfigMapIndex = "agent.spec.systemPromptFrom.configMapKeyRef.name"
)

// agentTypeRefKey returns the index key of an agent type reference.
func agentTypeRefKey(kind openchoreov1alpha1.AgentTypeRefKind, name string) string {
	if kind == "" {
		kind = openchoreov1alpha1.AgentTypeRefKindAgentType
	}
	return string(kind) + ":" + name
}

func indexAgentTypeRef(obj client.Object) []string {
	a := obj.(*openchoreov1alpha1.Agent)
	return []string{agentTypeRefKey(a.Spec.AgentType.Kind, a.Spec.AgentType.Name)}
}

func indexAgentModelResources(obj client.Object) []string {
	a := obj.(*openchoreov1alpha1.Agent)
	if a.Spec.Models == nil {
		return nil
	}
	refs := make([]string, 0, len(a.Spec.Models.Resources))
	for _, r := range a.Spec.Models.Resources {
		refs = append(refs, r.Ref)
	}
	return refs
}

func indexAgentProject(obj client.Object) []string {
	return []string{obj.(*openchoreov1alpha1.Agent).Spec.Owner.ProjectName}
}

func indexAgentSystemPromptConfigMap(obj client.Object) []string {
	a := obj.(*openchoreov1alpha1.Agent)
	if a.Spec.SystemPromptFrom == nil {
		return nil
	}
	return []string{a.Spec.SystemPromptFrom.ConfigMapKeyRef.Name}
}

func (r *Reconciler) setupIndexes(ctx context.Context, mgr ctrl.Manager) error {
	indexer := mgr.GetFieldIndexer()
	if err := indexer.IndexField(ctx, &openchoreov1alpha1.Agent{}, agentTypeRefIndex, indexAgentTypeRef); err != nil {
		return err
	}
	if err := indexer.IndexField(ctx, &openchoreov1alpha1.Agent{}, agentModelResourceIndex, indexAgentModelResources); err != nil {
		return err
	}
	if err := indexer.IndexField(ctx, &openchoreov1alpha1.Agent{}, agentProjectIndex, indexAgentProject); err != nil {
		return err
	}
	return indexer.IndexField(ctx, &openchoreov1alpha1.Agent{}, agentSystemPromptConfigMapIndex, indexAgentSystemPromptConfigMap)
}

// listAgents returns a request for each Agent that matches opts.
func (r *Reconciler) listAgents(ctx context.Context, opts ...client.ListOption) []reconcile.Request {
	agents := &openchoreov1alpha1.AgentList{}
	if err := r.List(ctx, agents, opts...); err != nil {
		log.FromContext(ctx).Error(err, "Failed to list Agents")
		return nil
	}
	requests := make([]reconcile.Request, 0, len(agents.Items))
	for _, a := range agents.Items {
		requests = append(requests, reconcile.Request{NamespacedName: types.NamespacedName{Name: a.Name, Namespace: a.Namespace}})
	}
	return requests
}

func (r *Reconciler) agentsForAgentType(ctx context.Context, obj client.Object) []reconcile.Request {
	return r.listAgents(ctx, client.InNamespace(obj.GetNamespace()),
		client.MatchingFields{agentTypeRefIndex: agentTypeRefKey(openchoreov1alpha1.AgentTypeRefKindAgentType, obj.GetName())})
}

func (r *Reconciler) agentsForClusterAgentType(ctx context.Context, obj client.Object) []reconcile.Request {
	return r.listAgents(ctx,
		client.MatchingFields{agentTypeRefIndex: agentTypeRefKey(openchoreov1alpha1.AgentTypeRefKindClusterAgentType, obj.GetName())})
}

// agentsInScope returns the Agents of the object's namespace, or of every namespace
// for a cluster-scoped object. Traits, workflows and pipelines change rarely, so their
// watches re-check every Agent that could use them rather than keep an index per use.
func (r *Reconciler) agentsInScope(ctx context.Context, obj client.Object) []reconcile.Request {
	if obj.GetNamespace() == "" {
		return r.listAgents(ctx)
	}
	return r.listAgents(ctx, client.InNamespace(obj.GetNamespace()))
}

func (r *Reconciler) agentsForResource(ctx context.Context, obj client.Object) []reconcile.Request {
	return r.listAgents(ctx, client.InNamespace(obj.GetNamespace()),
		client.MatchingFields{agentModelResourceIndex: obj.GetName()})
}

func (r *Reconciler) agentsForProject(ctx context.Context, obj client.Object) []reconcile.Request {
	return r.listAgents(ctx, client.InNamespace(obj.GetNamespace()),
		client.MatchingFields{agentProjectIndex: obj.GetName()})
}

// agentsForConfigMap maps a ConfigMap to the Agents that read their system prompt from
// it. The watch passes only the ConfigMap's metadata, which is enough to find them.
func (r *Reconciler) agentsForConfigMap(ctx context.Context, obj client.Object) []reconcile.Request {
	return r.listAgents(ctx, client.InNamespace(obj.GetNamespace()),
		client.MatchingFields{agentSystemPromptConfigMapIndex: obj.GetName()})
}

// agentWithSameName maps a Component to the Agent of the same name, which cannot
// coexist with it.
func (r *Reconciler) agentWithSameName(_ context.Context, obj client.Object) []reconcile.Request {
	return []reconcile.Request{{NamespacedName: types.NamespacedName{Name: obj.GetName(), Namespace: obj.GetNamespace()}}}
}

func (r *Reconciler) agentForRelease(_ context.Context, obj client.Object) []reconcile.Request {
	ar, ok := obj.(*openchoreov1alpha1.AgentRelease)
	if !ok || ar.Spec.Owner.AgentName == "" {
		return nil
	}
	return []reconcile.Request{{NamespacedName: types.NamespacedName{Name: ar.Spec.Owner.AgentName, Namespace: ar.Namespace}}}
}

func (r *Reconciler) agentForBinding(_ context.Context, obj client.Object) []reconcile.Request {
	b, ok := obj.(*openchoreov1alpha1.AgentReleaseBinding)
	if !ok || b.Spec.Owner.AgentName == "" {
		return nil
	}
	return []reconcile.Request{{NamespacedName: types.NamespacedName{Name: b.Spec.Owner.AgentName, Namespace: b.Namespace}}}
}
