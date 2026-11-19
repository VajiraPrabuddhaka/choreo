// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"fmt"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/log"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/controller"
)

// AgentFinalizer makes sure the bindings, the releases and the built Workload of an
// Agent are deleted before the Agent. A binding removes the agent's objects from the
// data plane when it goes.
const AgentFinalizer = "openchoreo.dev/agent-cleanup"

// ensureFinalizer adds the finalizer. It reports whether the Agent was updated.
func (r *Reconciler) ensureFinalizer(ctx context.Context, agent *openchoreov1alpha1.Agent) (bool, error) {
	if !agent.DeletionTimestamp.IsZero() {
		return false, nil
	}
	if controllerutil.AddFinalizer(agent, AgentFinalizer) {
		return true, r.Update(ctx, agent)
	}
	return false, nil
}

// finalize deletes the AgentReleaseBindings, the AgentReleases and the Workloads of the
// Agent, and removes the finalizer once they are gone.
func (r *Reconciler) finalize(ctx context.Context, old, agent *openchoreov1alpha1.Agent) (ctrl.Result, error) {
	logger := log.FromContext(ctx).WithValues("agent", agent.Name)

	if !controllerutil.ContainsFinalizer(agent, AgentFinalizer) {
		return ctrl.Result{}, nil
	}

	// Report the deletion first. The status update triggers the next reconcile.
	if meta.SetStatusCondition(&agent.Status.Conditions, NewAgentFinalizingCondition(agent.Generation)) {
		return controller.UpdateStatusConditionsAndReturn(ctx, r.Client, old, agent)
	}

	ownerKey := controller.MakeAgentOwnerKey(agent.Spec.Owner.ProjectName, agent.Name)

	bindings := &openchoreov1alpha1.AgentReleaseBindingList{}
	if err := r.List(ctx, bindings, client.InNamespace(agent.Namespace),
		client.MatchingFields{controller.IndexKeyAgentReleaseBindingOwner: ownerKey}); err != nil {
		return ctrl.Result{}, fmt.Errorf("failed to list AgentReleaseBindings: %w", err)
	}
	releases := &openchoreov1alpha1.AgentReleaseList{}
	if err := r.List(ctx, releases, client.InNamespace(agent.Namespace),
		client.MatchingFields{controller.IndexKeyAgentReleaseOwner: ownerKey}); err != nil {
		return ctrl.Result{}, fmt.Errorf("failed to list AgentReleases: %w", err)
	}
	workloads := &openchoreov1alpha1.WorkloadList{}
	if err := r.List(ctx, workloads, client.InNamespace(agent.Namespace),
		client.MatchingFields{controller.IndexKeyWorkloadAgentOwner: ownerKey}); err != nil {
		return ctrl.Result{}, fmt.Errorf("failed to list Workloads: %w", err)
	}

	// The releases froze the workload, so the Workload that a build wrote can go first.
	for i := range workloads.Items {
		if err := deleteIfLive(ctx, r.Client, &workloads.Items[i]); err != nil {
			return ctrl.Result{}, err
		}
	}

	for i := range bindings.Items {
		if err := deleteIfLive(ctx, r.Client, &bindings.Items[i]); err != nil {
			return ctrl.Result{}, err
		}
	}
	// Releases go after the bindings, which render from them while they undeploy.
	if len(bindings.Items) == 0 {
		for i := range releases.Items {
			if err := deleteIfLive(ctx, r.Client, &releases.Items[i]); err != nil {
				return ctrl.Result{}, err
			}
		}
	}

	if len(bindings.Items) > 0 || len(releases.Items) > 0 || len(workloads.Items) > 0 {
		logger.Info("Waiting for the Agent's bindings, releases and Workloads to be deleted",
			"bindings", len(bindings.Items), "releases", len(releases.Items), "workloads", len(workloads.Items))
		return ctrl.Result{RequeueAfter: 5 * time.Second}, nil
	}

	if controllerutil.RemoveFinalizer(agent, AgentFinalizer) {
		if err := r.Update(ctx, agent); err != nil {
			return ctrl.Result{}, fmt.Errorf("failed to remove finalizer: %w", err)
		}
	}
	logger.Info("Finalized Agent")
	return ctrl.Result{}, nil
}

// deleteIfLive deletes obj unless it is already being deleted.
func deleteIfLive(ctx context.Context, c client.Client, obj client.Object) error {
	if !obj.GetDeletionTimestamp().IsZero() {
		return nil
	}
	if err := client.IgnoreNotFound(c.Delete(ctx, obj)); err != nil {
		return fmt.Errorf("failed to delete %s %q: %w", obj.GetObjectKind().GroupVersionKind().Kind, obj.GetName(), err)
	}
	return nil
}
