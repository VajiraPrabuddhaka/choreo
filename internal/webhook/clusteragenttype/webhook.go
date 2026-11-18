// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package clusteragenttype

import (
	"context"
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/validation/field"
	ctrl "sigs.k8s.io/controller-runtime"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/webhook"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/validation/component"
)

var clusteragenttypelog = logf.Log.WithName("clusteragenttype-resource")

// SetupClusterAgentTypeWebhookWithManager registers the webhook for ClusterAgentType in the manager.
func SetupClusterAgentTypeWebhookWithManager(mgr ctrl.Manager) error {
	return ctrl.NewWebhookManagedBy(mgr, &openchoreov1alpha1.ClusterAgentType{}).
		WithCustomValidator(&Validator{}).
		Complete()
}

// +kubebuilder:webhook:path=/validate-openchoreo-dev-v1alpha1-clusteragenttype,mutating=false,failurePolicy=fail,sideEffects=None,groups=openchoreo.dev,resources=clusteragenttypes,verbs=create;update,versions=v1alpha1,name=vclusteragenttype-v1alpha1.kb.io,admissionReviewVersions=v1

// Validator validates ClusterAgentType resources.
// +kubebuilder:object:generate=false
type Validator struct{}

var _ webhook.CustomValidator = &Validator{}

// ValidateCreate implements webhook.CustomValidator.
func (v *Validator) ValidateCreate(_ context.Context, obj runtime.Object) (admission.Warnings, error) {
	cat, ok := obj.(*openchoreov1alpha1.ClusterAgentType)
	if !ok {
		return nil, fmt.Errorf("expected a ClusterAgentType object but got %T", obj)
	}
	clusteragenttypelog.Info("Validation for ClusterAgentType upon creation", "name", cat.GetName())
	return nil, validate(cat)
}

// ValidateUpdate implements webhook.CustomValidator. The immutability of
// spec.workloadType is enforced by a CEL rule in the CRD schema.
func (v *Validator) ValidateUpdate(_ context.Context, oldObj, newObj runtime.Object) (admission.Warnings, error) {
	if _, ok := oldObj.(*openchoreov1alpha1.ClusterAgentType); !ok {
		return nil, fmt.Errorf("expected a ClusterAgentType object for the oldObj but got %T", oldObj)
	}
	cat, ok := newObj.(*openchoreov1alpha1.ClusterAgentType)
	if !ok {
		return nil, fmt.Errorf("expected a ClusterAgentType object for the newObj but got %T", newObj)
	}
	clusteragenttypelog.Info("Validation for ClusterAgentType upon update", "name", cat.GetName())
	return nil, validate(cat)
}

// ValidateDelete implements webhook.CustomValidator. Releases hold a copy of the type,
// so deleting it needs no check.
func (v *Validator) ValidateDelete(_ context.Context, _ runtime.Object) (admission.Warnings, error) {
	return nil, nil
}

// validate checks the type in its namespace-scoped form. The CRD schema restricts its
// trait, workflow and endpoint type references to cluster-scoped kinds.
func validate(cat *openchoreov1alpha1.ClusterAgentType) error {
	spec := cat.Spec.ToAgentTypeSpec()
	allErrs := component.ValidateAgentTypeSpec(&spec, field.NewPath("spec"))
	if len(allErrs) > 0 {
		return apierrors.NewInvalid(cat.GroupVersionKind().GroupKind(), cat.GetName(), allErrs)
	}
	return nil
}
