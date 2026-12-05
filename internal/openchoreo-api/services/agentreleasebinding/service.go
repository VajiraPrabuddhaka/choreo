// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agentreleasebinding

import (
	"context"
	"fmt"
	"log/slog"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/labels"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
)

// agentReleaseBindingService handles agent release binding business logic without authorization checks.
type agentReleaseBindingService struct {
	k8sClient client.Client
	logger    *slog.Logger
}

var agentReleaseBindingTypeMeta = metav1.TypeMeta{
	APIVersion: openchoreov1alpha1.GroupVersion.String(),
	Kind:       "AgentReleaseBinding",
}

var _ Service = (*agentReleaseBindingService)(nil)

// NewService creates a new agent release binding service without authorization.
func NewService(k8sClient client.Client, logger *slog.Logger) Service {
	return &agentReleaseBindingService{
		k8sClient: k8sClient,
		logger:    logger,
	}
}

func (s *agentReleaseBindingService) CreateAgentReleaseBinding(ctx context.Context, namespaceName string, rb *openchoreov1alpha1.AgentReleaseBinding) (*openchoreov1alpha1.AgentReleaseBinding, error) {
	if rb == nil {
		return nil, fmt.Errorf("agent release binding cannot be nil")
	}

	s.logger.Debug("Creating agent release binding", "namespace", namespaceName, "agentReleaseBinding", rb.Name)

	// Checked here, as the lookups below would fail on an empty name with an
	// error that is not a validation error.
	switch {
	case rb.Name == "":
		return nil, &services.ValidationError{Msg: "metadata.name is required"}
	case rb.Spec.Owner.ProjectName == "":
		return nil, &services.ValidationError{Msg: "spec.owner.projectName is required"}
	case rb.Spec.Owner.AgentName == "":
		return nil, &services.ValidationError{Msg: "spec.owner.agentName is required"}
	case rb.Spec.Environment == "":
		return nil, &services.ValidationError{Msg: "spec.environment is required"}
	}

	if err := s.validateAgent(ctx, namespaceName, rb.Spec.Owner); err != nil {
		return nil, err
	}

	exists, err := s.bindingExists(ctx, namespaceName, rb.Name)
	if err != nil {
		s.logger.Error("Failed to check binding existence", "error", err)
		return nil, fmt.Errorf("failed to check binding existence: %w", err)
	}
	if exists {
		s.logger.Warn("Agent release binding already exists", "namespace", namespaceName, "agentReleaseBinding", rb.Name)
		return nil, ErrAgentReleaseBindingAlreadyExists
	}

	if err := s.validateEnvironmentFree(ctx, namespaceName, rb); err != nil {
		return nil, err
	}

	// Set defaults
	rb.Namespace = namespaceName
	rb.Status = openchoreov1alpha1.AgentReleaseBindingStatus{}
	if rb.Labels == nil {
		rb.Labels = make(map[string]string)
	}
	rb.Labels[labels.LabelKeyProjectName] = rb.Spec.Owner.ProjectName
	rb.Labels[labels.LabelKeyAgentName] = rb.Spec.Owner.AgentName

	if err := s.k8sClient.Create(ctx, rb); err != nil {
		if apierrors.IsAlreadyExists(err) {
			s.logger.Warn("Agent release binding already exists", "namespace", namespaceName, "agentReleaseBinding", rb.Name)
			return nil, ErrAgentReleaseBindingAlreadyExists
		}
		if apierrors.IsInvalid(err) {
			return nil, &services.ValidationError{Msg: services.ExtractValidationMessage(err)}
		}
		s.logger.Error("Failed to create agent release binding CR", "error", err)
		return nil, fmt.Errorf("failed to create agent release binding: %w", err)
	}

	s.logger.Debug("Agent release binding created successfully", "namespace", namespaceName, "agentReleaseBinding", rb.Name)
	rb.TypeMeta = agentReleaseBindingTypeMeta
	return rb, nil
}

func (s *agentReleaseBindingService) UpdateAgentReleaseBinding(ctx context.Context, namespaceName string, rb *openchoreov1alpha1.AgentReleaseBinding) (*openchoreov1alpha1.AgentReleaseBinding, error) {
	if rb == nil {
		return nil, fmt.Errorf("agent release binding cannot be nil")
	}

	s.logger.Debug("Updating agent release binding", "namespace", namespaceName, "agentReleaseBinding", rb.Name)

	existing := &openchoreov1alpha1.AgentReleaseBinding{}
	if err := s.k8sClient.Get(ctx, client.ObjectKey{Name: rb.Name, Namespace: namespaceName}, existing); err != nil {
		if client.IgnoreNotFound(err) == nil {
			s.logger.Warn("Agent release binding not found", "namespace", namespaceName, "agentReleaseBinding", rb.Name)
			return nil, ErrAgentReleaseBindingNotFound
		}
		s.logger.Error("Failed to get agent release binding", "error", err)
		return nil, fmt.Errorf("failed to get agent release binding: %w", err)
	}

	// spec.owner and spec.environment are immutable per CRD CEL, but check
	// explicitly so we return a friendly validation error. The authz wrapper
	// checks the stored owner and environment, so they must not move.
	if rb.Spec.Owner != existing.Spec.Owner {
		return nil, &services.ValidationError{Msg: "spec.owner is immutable"}
	}
	if rb.Spec.Environment != existing.Spec.Environment {
		return nil, &services.ValidationError{Msg: "spec.environment is immutable"}
	}

	// Only apply user-mutable fields to the existing object, preserving server-managed fields
	existing.Spec = rb.Spec
	existing.Labels = rb.Labels
	existing.Annotations = rb.Annotations

	// Preserve special labels
	if existing.Labels == nil {
		existing.Labels = make(map[string]string)
	}
	existing.Labels[labels.LabelKeyProjectName] = existing.Spec.Owner.ProjectName
	existing.Labels[labels.LabelKeyAgentName] = existing.Spec.Owner.AgentName

	if err := s.k8sClient.Update(ctx, existing); err != nil {
		if apierrors.IsInvalid(err) {
			return nil, &services.ValidationError{Msg: services.ExtractValidationMessage(err)}
		}
		s.logger.Error("Failed to update agent release binding CR", "error", err)
		return nil, fmt.Errorf("failed to update agent release binding: %w", err)
	}

	s.logger.Debug("Agent release binding updated successfully", "namespace", namespaceName, "agentReleaseBinding", rb.Name)
	existing.TypeMeta = agentReleaseBindingTypeMeta
	return existing, nil
}

func (s *agentReleaseBindingService) ListAgentReleaseBindings(ctx context.Context, namespaceName, agentName string, opts services.ListOptions) (*services.ListResult[openchoreov1alpha1.AgentReleaseBinding], error) {
	s.logger.Debug("Listing agent release bindings", "namespace", namespaceName, "agent", agentName, "limit", opts.Limit, "cursor", opts.Cursor)

	listFn := func(ctx context.Context, pageOpts services.ListOptions) (*services.ListResult[openchoreov1alpha1.AgentReleaseBinding], error) {
		commonOpts, err := services.BuildListOptions(pageOpts)
		if err != nil {
			return nil, err
		}
		listOpts := append([]client.ListOption{client.InNamespace(namespaceName)}, commonOpts...)

		var rbList openchoreov1alpha1.AgentReleaseBindingList
		if err := s.k8sClient.List(ctx, &rbList, listOpts...); err != nil {
			s.logger.Error("Failed to list agent release bindings", "error", err)
			return nil, fmt.Errorf("failed to list agent release bindings: %w", err)
		}

		for i := range rbList.Items {
			rbList.Items[i].TypeMeta = agentReleaseBindingTypeMeta
		}

		result := &services.ListResult[openchoreov1alpha1.AgentReleaseBinding]{
			Items:      rbList.Items,
			NextCursor: rbList.Continue,
		}
		if rbList.RemainingItemCount != nil {
			remaining := *rbList.RemainingItemCount
			result.RemainingCount = &remaining
		}
		return result, nil
	}

	if agentName != "" {
		filteredFn := services.PreFilteredList(
			listFn,
			func(rb openchoreov1alpha1.AgentReleaseBinding) bool {
				return rb.Spec.Owner.AgentName == agentName
			},
		)
		return filteredFn(ctx, opts)
	}

	return listFn(ctx, opts)
}

func (s *agentReleaseBindingService) GetAgentReleaseBinding(ctx context.Context, namespaceName, agentReleaseBindingName string) (*openchoreov1alpha1.AgentReleaseBinding, error) {
	s.logger.Debug("Getting agent release binding", "namespace", namespaceName, "agentReleaseBinding", agentReleaseBindingName)

	rb := &openchoreov1alpha1.AgentReleaseBinding{}
	key := client.ObjectKey{
		Name:      agentReleaseBindingName,
		Namespace: namespaceName,
	}

	if err := s.k8sClient.Get(ctx, key, rb); err != nil {
		if client.IgnoreNotFound(err) == nil {
			s.logger.Warn("Agent release binding not found", "namespace", namespaceName, "agentReleaseBinding", agentReleaseBindingName)
			return nil, ErrAgentReleaseBindingNotFound
		}
		s.logger.Error("Failed to get agent release binding", "error", err)
		return nil, fmt.Errorf("failed to get agent release binding: %w", err)
	}

	rb.TypeMeta = agentReleaseBindingTypeMeta
	return rb, nil
}

func (s *agentReleaseBindingService) DeleteAgentReleaseBinding(ctx context.Context, namespaceName, agentReleaseBindingName string) error {
	s.logger.Debug("Deleting agent release binding", "namespace", namespaceName, "agentReleaseBinding", agentReleaseBindingName)

	rb := &openchoreov1alpha1.AgentReleaseBinding{}
	rb.Name = agentReleaseBindingName
	rb.Namespace = namespaceName

	if err := s.k8sClient.Delete(ctx, rb); err != nil {
		if apierrors.IsNotFound(err) {
			return ErrAgentReleaseBindingNotFound
		}
		s.logger.Error("Failed to delete agent release binding CR", "error", err)
		return fmt.Errorf("failed to delete agent release binding: %w", err)
	}

	s.logger.Debug("Agent release binding deleted successfully", "namespace", namespaceName, "agentReleaseBinding", agentReleaseBindingName)
	return nil
}

func (s *agentReleaseBindingService) bindingExists(ctx context.Context, namespaceName, name string) (bool, error) {
	rb := &openchoreov1alpha1.AgentReleaseBinding{}
	key := client.ObjectKey{Name: name, Namespace: namespaceName}

	err := s.k8sClient.Get(ctx, key, rb)
	if err != nil {
		if client.IgnoreNotFound(err) == nil {
			return false, nil
		}
		return false, fmt.Errorf("checking existence of agent release binding %s/%s: %w", namespaceName, name, err)
	}
	return true, nil
}

// validateAgent checks that the agent of a new binding exists and belongs to the
// binding's project. The binding is authorized against its project, so it must
// not name an agent of another project.
func (s *agentReleaseBindingService) validateAgent(ctx context.Context, namespaceName string, owner openchoreov1alpha1.AgentReleaseBindingOwner) error {
	agent := &openchoreov1alpha1.Agent{}
	if err := s.k8sClient.Get(ctx, client.ObjectKey{Name: owner.AgentName, Namespace: namespaceName}, agent); err != nil {
		if client.IgnoreNotFound(err) == nil {
			return ErrAgentNotFound
		}
		return fmt.Errorf("failed to validate agent: %w", err)
	}
	if agent.Spec.Owner.ProjectName != owner.ProjectName {
		return &services.ValidationError{Msg: fmt.Sprintf(
			"spec.owner.agentName: agent %q belongs to project %q, not %q",
			owner.AgentName, agent.Spec.Owner.ProjectName, owner.ProjectName)}
	}
	return nil
}

// validateEnvironmentFree checks that the agent has no other binding in the
// environment of a new binding.
func (s *agentReleaseBindingService) validateEnvironmentFree(ctx context.Context, namespaceName string, rb *openchoreov1alpha1.AgentReleaseBinding) error {
	var rbList openchoreov1alpha1.AgentReleaseBindingList
	if err := s.k8sClient.List(ctx, &rbList, client.InNamespace(namespaceName)); err != nil {
		return fmt.Errorf("failed to list agent release bindings: %w", err)
	}
	for i := range rbList.Items {
		other := &rbList.Items[i]
		if other.Spec.Owner == rb.Spec.Owner && other.Spec.Environment == rb.Spec.Environment {
			s.logger.Warn("Agent already has a binding in the environment", "namespace", namespaceName,
				"agent", rb.Spec.Owner.AgentName, "environment", rb.Spec.Environment, "agentReleaseBinding", other.Name)
			return ErrEnvironmentAlreadyBound
		}
	}
	return nil
}
