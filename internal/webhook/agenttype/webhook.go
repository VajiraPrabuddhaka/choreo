// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agenttype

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

var agenttypelog = logf.Log.WithName("agenttype-resource")

// SetupAgentTypeWebhookWithManager registers the webhook for AgentType in the manager.
func SetupAgentTypeWebhookWithManager(mgr ctrl.Manager) error {
	return ctrl.NewWebhookManagedBy(mgr, &openchoreov1alpha1.AgentType{}).
		WithCustomValidator(&Validator{}).
		Complete()
}

// +kubebuilder:webhook:path=/validate-openchoreo-dev-v1alpha1-agenttype,mutating=false,failurePolicy=fail,sideEffects=None,groups=openchoreo.dev,resources=agenttypes,verbs=create;update,versions=v1alpha1,name=vagenttype-v1alpha1.kb.io,admissionReviewVersions=v1

// Validator validates AgentType resources.
// +kubebuilder:object:generate=false
type Validator struct{}

var _ webhook.CustomValidator = &Validator{}

// ValidateCreate implements webhook.CustomValidator.
func (v *Validator) ValidateCreate(_ context.Context, obj runtime.Object) (admission.Warnings, error) {
	at, ok := obj.(*openchoreov1alpha1.AgentType)
	if !ok {
		return nil, fmt.Errorf("expected an AgentType object but got %T", obj)
	}
	agenttypelog.Info("Validation for AgentType upon creation", "name", at.GetName())
	return nil, validate(at)
}

// ValidateUpdate implements webhook.CustomValidator. The immutability of
// spec.workloadType is enforced by a CEL rule in the CRD schema.
func (v *Validator) ValidateUpdate(_ context.Context, oldObj, newObj runtime.Object) (admission.Warnings, error) {
	if _, ok := oldObj.(*openchoreov1alpha1.AgentType); !ok {
		return nil, fmt.Errorf("expected an AgentType object for the oldObj but got %T", oldObj)
	}
	at, ok := newObj.(*openchoreov1alpha1.AgentType)
	if !ok {
		return nil, fmt.Errorf("expected an AgentType object for the newObj but got %T", newObj)
	}
	agenttypelog.Info("Validation for AgentType upon update", "name", at.GetName())
	return nil, validate(at)
}

// ValidateDelete implements webhook.CustomValidator. Releases hold a copy of the type,
// so deleting it needs no check.
func (v *Validator) ValidateDelete(_ context.Context, _ runtime.Object) (admission.Warnings, error) {
	return nil, nil
}

func validate(at *openchoreov1alpha1.AgentType) error {
	allErrs := component.ValidateAgentTypeSpec(&at.Spec, field.NewPath("spec"))
	if len(allErrs) > 0 {
		return apierrors.NewInvalid(at.GroupVersionKind().GroupKind(), at.GetName(), allErrs)
	}
	return nil
}
