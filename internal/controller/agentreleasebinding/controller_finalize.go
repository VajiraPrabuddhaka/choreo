// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agentreleasebinding

import (
	"context"
	"fmt"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/log"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/controller"
	"github.com/openchoreo/openchoreo/internal/labels"
)

// AgentReleaseBindingFinalizer makes sure the binding's RenderedRelease, and with it the
// agent's objects on the data plane, are deleted before the binding.
const AgentReleaseBindingFinalizer = "openchoreo.dev/agentreleasebinding-cleanup"

func (r *Reconciler) ensureFinalizer(ctx context.Context, binding *openchoreov1alpha1.AgentReleaseBinding) (bool, error) {
	if !binding.DeletionTimestamp.IsZero() {
		return false, nil
	}
	if controllerutil.AddFinalizer(binding, AgentReleaseBindingFinalizer) {
		return true, r.Update(ctx, binding)
	}
	return false, nil
}

// finalize deletes the binding's RenderedReleases and removes the finalizer once
// they are gone.
func (r *Reconciler) finalize(ctx context.Context, old, binding *openchoreov1alpha1.AgentReleaseBinding) (ctrl.Result, error) {
	if !controllerutil.ContainsFinalizer(binding, AgentReleaseBindingFinalizer) {
		return ctrl.Result{}, nil
	}
	if meta.SetStatusCondition(&binding.Status.Conditions, NewFinalizingCondition(binding.Generation)) {
		return controller.UpdateStatusConditionsAndReturn(ctx, r.Client, old, binding)
	}

	owned, err := r.ownedReleases(ctx, binding)
	if err != nil {
		return ctrl.Result{}, err
	}
	if len(owned) > 0 {
		for i := range owned {
			if !owned[i].DeletionTimestamp.IsZero() {
				continue
			}
			if err := client.IgnoreNotFound(r.Delete(ctx, &owned[i])); err != nil {
				return ctrl.Result{}, fmt.Errorf("failed to delete RenderedRelease %q: %w", owned[i].Name, err)
			}
		}
		log.FromContext(ctx).Info("Waiting for the binding's RenderedReleases to be deleted", "count", len(owned))
		return ctrl.Result{RequeueAfter: 5 * time.Second}, nil
	}

	if controllerutil.RemoveFinalizer(binding, AgentReleaseBindingFinalizer) {
		if err := r.Update(ctx, binding); err != nil {
			return ctrl.Result{}, fmt.Errorf("failed to remove finalizer: %w", err)
		}
	}
	return ctrl.Result{}, nil
}

// ownedReleases returns the RenderedReleases that the binding controls.
func (r *Reconciler) ownedReleases(ctx context.Context, binding *openchoreov1alpha1.AgentReleaseBinding) ([]openchoreov1alpha1.RenderedRelease, error) {
	list := &openchoreov1alpha1.RenderedReleaseList{}
	if err := r.List(ctx, list, client.InNamespace(binding.Namespace), client.MatchingLabels{
		labels.LabelKeyProjectName:     binding.Spec.Owner.ProjectName,
		labels.LabelKeyAgentName:       binding.Spec.Owner.AgentName,
		labels.LabelKeyEnvironmentName: binding.Spec.Environment,
	}); err != nil {
		return nil, fmt.Errorf("failed to list RenderedReleases: %w", err)
	}
	var owned []openchoreov1alpha1.RenderedRelease
	for i := range list.Items {
		if metav1.IsControlledBy(&list.Items[i], binding) {
			owned = append(owned, list.Items[i])
		}
	}
	return owned, nil
}

// handleUndeploy deletes the binding's RenderedReleases, which removes the agent's
// objects from the data plane.
func (r *Reconciler) handleUndeploy(ctx context.Context, binding *openchoreov1alpha1.AgentReleaseBinding) (ctrl.Result, error) {
	binding.Status.Endpoints = nil
	binding.Status.EndpointsObservedGeneration = 0
	owned, err := r.ownedReleases(ctx, binding)
	if err != nil {
		return ctrl.Result{}, err
	}
	if len(owned) == 0 {
		controller.MarkFalseCondition(binding, ConditionReleaseSynced, ReasonResourcesUndeployed, "Resources undeployed")
		controller.MarkFalseCondition(binding, ConditionResourcesReady, ReasonResourcesUndeployed, "Resources undeployed")
		return ctrl.Result{}, nil
	}
	for i := range owned {
		if !owned[i].DeletionTimestamp.IsZero() {
			continue
		}
		if err := client.IgnoreNotFound(r.Delete(ctx, &owned[i])); err != nil {
			msg := fmt.Sprintf("Failed to delete RenderedRelease %q: %v", owned[i].Name, err)
			controller.MarkFalseCondition(binding, ConditionReleaseSynced, ReasonReleaseDeletionFailed, msg)
			return ctrl.Result{}, err
		}
	}
	controller.MarkFalseCondition(binding, ConditionReleaseSynced, ReasonResourcesUndeployed, "Resources being undeployed")
	controller.MarkFalseCondition(binding, ConditionResourcesReady, ReasonResourcesUndeployed, "Resources being undeployed")
	return ctrl.Result{RequeueAfter: 5 * time.Second}, nil
}
