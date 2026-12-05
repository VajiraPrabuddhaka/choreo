// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"log/slog"

	"sigs.k8s.io/controller-runtime/pkg/client"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	authz "github.com/openchoreo/openchoreo/internal/authz/core"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
)

const (
	resourceTypeAgent = "agent"
)

// agentServiceWithAuthz wraps a Service and adds authorization checks.
// Handlers should use this. Other services should use the unwrapped Service directly.
//
// Agent actions are evaluated at project scope: the authz hierarchy has no
// agent level, so the check names the owning project.
type agentServiceWithAuthz struct {
	internal Service
	authz    *services.AuthzChecker
}

var _ Service = (*agentServiceWithAuthz)(nil)

// NewServiceWithAuthz creates an agent service with authorization checks.
func NewServiceWithAuthz(k8sClient client.Client, authzPDP authz.PDP, logger *slog.Logger) Service {
	return &agentServiceWithAuthz{
		internal: NewService(k8sClient, logger),
		authz:    services.NewAuthzChecker(authzPDP, logger),
	}
}

func checkRequest(action, namespaceName, projectName, agentName string) services.CheckRequest {
	return services.CheckRequest{
		Action:       action,
		ResourceType: resourceTypeAgent,
		ResourceID:   agentName,
		Hierarchy: authz.ResourceHierarchy{
			Namespace: namespaceName,
			Project:   projectName,
		},
	}
}

func (s *agentServiceWithAuthz) CreateAgent(ctx context.Context, namespaceName string, agent *openchoreov1alpha1.Agent) (*openchoreov1alpha1.Agent, error) {
	if agent == nil {
		return s.internal.CreateAgent(ctx, namespaceName, agent)
	}
	if err := s.authz.Check(ctx, checkRequest(authz.ActionCreateAgent,
		namespaceName, agent.Spec.Owner.ProjectName, agent.Name)); err != nil {
		return nil, err
	}
	return s.internal.CreateAgent(ctx, namespaceName, agent)
}

// UpdateAgent authorizes against the stored Agent's project, not the request
// body's, so a caller cannot gain access by naming a project they hold rights
// in. spec.owner is immutable, so the two only differ on a rejected update.
func (s *agentServiceWithAuthz) UpdateAgent(ctx context.Context, namespaceName string, agent *openchoreov1alpha1.Agent) (*openchoreov1alpha1.Agent, error) {
	if agent == nil {
		return s.internal.UpdateAgent(ctx, namespaceName, agent)
	}
	existing, err := s.internal.GetAgent(ctx, namespaceName, agent.Name)
	if err != nil {
		return nil, err
	}
	if err := s.authz.Check(ctx, checkRequest(authz.ActionUpdateAgent,
		namespaceName, existing.Spec.Owner.ProjectName, agent.Name)); err != nil {
		return nil, err
	}
	return s.internal.UpdateAgent(ctx, namespaceName, agent)
}

func (s *agentServiceWithAuthz) ListAgents(ctx context.Context, namespaceName, projectName string, opts services.ListOptions) (*services.ListResult[openchoreov1alpha1.Agent], error) {
	return services.FilteredList(ctx, opts, s.authz,
		func(ctx context.Context, pageOpts services.ListOptions) (*services.ListResult[openchoreov1alpha1.Agent], error) {
			return s.internal.ListAgents(ctx, namespaceName, projectName, pageOpts)
		},
		func(a openchoreov1alpha1.Agent) services.CheckRequest {
			return checkRequest(authz.ActionViewAgent, namespaceName, a.Spec.Owner.ProjectName, a.Name)
		},
	)
}

func (s *agentServiceWithAuthz) GetAgent(ctx context.Context, namespaceName, agentName string) (*openchoreov1alpha1.Agent, error) {
	// Fetch first to get the project for the authz hierarchy.
	agent, err := s.internal.GetAgent(ctx, namespaceName, agentName)
	if err != nil {
		return nil, err
	}
	if err := s.authz.Check(ctx, checkRequest(authz.ActionViewAgent,
		namespaceName, agent.Spec.Owner.ProjectName, agentName)); err != nil {
		return nil, err
	}
	return agent, nil
}

func (s *agentServiceWithAuthz) DeleteAgent(ctx context.Context, namespaceName, agentName string) error {
	// Fetch first to get the project for the authz hierarchy.
	agent, err := s.internal.GetAgent(ctx, namespaceName, agentName)
	if err != nil {
		return err
	}
	if err := s.authz.Check(ctx, checkRequest(authz.ActionDeleteAgent,
		namespaceName, agent.Spec.Owner.ProjectName, agentName)); err != nil {
		return err
	}
	return s.internal.DeleteAgent(ctx, namespaceName, agentName)
}
