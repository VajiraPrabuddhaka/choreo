// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agentreleasebinding

import (
	"context"
	"log/slog"

	"sigs.k8s.io/controller-runtime/pkg/client"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	authz "github.com/openchoreo/openchoreo/internal/authz/core"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
)

const (
	resourceTypeAgentReleaseBinding = "agentreleasebinding"
)

// agentReleaseBindingServiceWithAuthz wraps a Service and adds authorization checks.
// Handlers should use this. Other services should use the unwrapped Service directly.
//
// Bindings are checked at the project scope of their agent, with the binding's
// environment as the resource.environment attribute.
type agentReleaseBindingServiceWithAuthz struct {
	internal Service
	authz    *services.AuthzChecker
}

var _ Service = (*agentReleaseBindingServiceWithAuthz)(nil)

// NewServiceWithAuthz creates an agent release binding service with authorization checks.
func NewServiceWithAuthz(k8sClient client.Client, authzPDP authz.PDP, logger *slog.Logger) Service {
	return &agentReleaseBindingServiceWithAuthz{
		internal: NewService(k8sClient, logger),
		authz:    services.NewAuthzChecker(authzPDP, logger),
	}
}

func checkRequest(action, namespaceName string, rb *openchoreov1alpha1.AgentReleaseBinding) services.CheckRequest {
	return services.CheckRequest{
		Action:       action,
		ResourceType: resourceTypeAgentReleaseBinding,
		ResourceID:   rb.Name,
		Hierarchy: authz.ResourceHierarchy{
			Namespace: namespaceName,
			Project:   rb.Spec.Owner.ProjectName,
		},
		Context: authz.Context{
			Resource: authz.ResourceAttribute{Environment: services.FormatDualScopedResourceName(namespaceName, rb.Spec.Environment, false)},
		},
	}
}

func (s *agentReleaseBindingServiceWithAuthz) CreateAgentReleaseBinding(ctx context.Context, namespaceName string, rb *openchoreov1alpha1.AgentReleaseBinding) (*openchoreov1alpha1.AgentReleaseBinding, error) {
	if rb == nil {
		return s.internal.CreateAgentReleaseBinding(ctx, namespaceName, rb)
	}
	if err := s.authz.Check(ctx, checkRequest(authz.ActionCreateAgentReleaseBinding, namespaceName, rb)); err != nil {
		return nil, err
	}
	return s.internal.CreateAgentReleaseBinding(ctx, namespaceName, rb)
}

// UpdateAgentReleaseBinding authorizes against the stored binding's project and
// environment, not the request body's, so a caller cannot gain access by naming
// a project or an environment they hold rights in. Both are immutable, so the
// two only differ on a rejected update.
func (s *agentReleaseBindingServiceWithAuthz) UpdateAgentReleaseBinding(ctx context.Context, namespaceName string, rb *openchoreov1alpha1.AgentReleaseBinding) (*openchoreov1alpha1.AgentReleaseBinding, error) {
	if rb == nil {
		return s.internal.UpdateAgentReleaseBinding(ctx, namespaceName, rb)
	}
	existing, err := s.internal.GetAgentReleaseBinding(ctx, namespaceName, rb.Name)
	if err != nil {
		return nil, err
	}
	if err := s.authz.Check(ctx, checkRequest(authz.ActionUpdateAgentReleaseBinding, namespaceName, existing)); err != nil {
		return nil, err
	}
	return s.internal.UpdateAgentReleaseBinding(ctx, namespaceName, rb)
}

func (s *agentReleaseBindingServiceWithAuthz) ListAgentReleaseBindings(ctx context.Context, namespaceName, agentName string, opts services.ListOptions) (*services.ListResult[openchoreov1alpha1.AgentReleaseBinding], error) {
	return services.FilteredList(ctx, opts, s.authz,
		func(ctx context.Context, pageOpts services.ListOptions) (*services.ListResult[openchoreov1alpha1.AgentReleaseBinding], error) {
			return s.internal.ListAgentReleaseBindings(ctx, namespaceName, agentName, pageOpts)
		},
		func(rb openchoreov1alpha1.AgentReleaseBinding) services.CheckRequest {
			return checkRequest(authz.ActionViewAgentReleaseBinding, namespaceName, &rb)
		},
	)
}

func (s *agentReleaseBindingServiceWithAuthz) GetAgentReleaseBinding(ctx context.Context, namespaceName, agentReleaseBindingName string) (*openchoreov1alpha1.AgentReleaseBinding, error) {
	// Fetch first to get owner info for authz hierarchy
	rb, err := s.internal.GetAgentReleaseBinding(ctx, namespaceName, agentReleaseBindingName)
	if err != nil {
		return nil, err
	}
	if err := s.authz.Check(ctx, checkRequest(authz.ActionViewAgentReleaseBinding, namespaceName, rb)); err != nil {
		return nil, err
	}
	return rb, nil
}

func (s *agentReleaseBindingServiceWithAuthz) DeleteAgentReleaseBinding(ctx context.Context, namespaceName, agentReleaseBindingName string) error {
	// Fetch first to get owner info for authz hierarchy
	rb, err := s.internal.GetAgentReleaseBinding(ctx, namespaceName, agentReleaseBindingName)
	if err != nil {
		return err
	}
	if err := s.authz.Check(ctx, checkRequest(authz.ActionDeleteAgentReleaseBinding, namespaceName, rb)); err != nil {
		return err
	}
	return s.internal.DeleteAgentReleaseBinding(ctx, namespaceName, agentReleaseBindingName)
}
