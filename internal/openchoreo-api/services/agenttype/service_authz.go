// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agenttype

import (
	"context"
	"log/slog"

	"sigs.k8s.io/controller-runtime/pkg/client"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	authz "github.com/openchoreo/openchoreo/internal/authz/core"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
)

const (
	resourceTypeAgentType = "agenttype"
)

// agentTypeServiceWithAuthz wraps a Service and adds authorization checks.
// Handlers should use this. Other services should use the unwrapped Service directly.
type agentTypeServiceWithAuthz struct {
	internal Service
	authz    *services.AuthzChecker
}

var _ Service = (*agentTypeServiceWithAuthz)(nil)

// NewServiceWithAuthz creates an agent type service with authorization checks.
func NewServiceWithAuthz(k8sClient client.Client, authzPDP authz.PDP, logger *slog.Logger) Service {
	return &agentTypeServiceWithAuthz{
		internal: NewService(k8sClient, logger),
		authz:    services.NewAuthzChecker(authzPDP, logger),
	}
}

func viewRequest(namespaceName, agentTypeName string) services.CheckRequest {
	return services.CheckRequest{
		Action:       authz.ActionViewAgentType,
		ResourceType: resourceTypeAgentType,
		ResourceID:   agentTypeName,
		Hierarchy:    authz.ResourceHierarchy{Namespace: namespaceName},
	}
}

func (s *agentTypeServiceWithAuthz) ListAgentTypes(ctx context.Context, namespaceName string, opts services.ListOptions) (*services.ListResult[openchoreov1alpha1.AgentType], error) {
	return services.FilteredList(ctx, opts, s.authz,
		func(ctx context.Context, pageOpts services.ListOptions) (*services.ListResult[openchoreov1alpha1.AgentType], error) {
			return s.internal.ListAgentTypes(ctx, namespaceName, pageOpts)
		},
		func(at openchoreov1alpha1.AgentType) services.CheckRequest {
			return viewRequest(namespaceName, at.Name)
		},
	)
}

func (s *agentTypeServiceWithAuthz) GetAgentType(ctx context.Context, namespaceName, agentTypeName string) (*openchoreov1alpha1.AgentType, error) {
	if err := s.authz.Check(ctx, viewRequest(namespaceName, agentTypeName)); err != nil {
		return nil, err
	}
	return s.internal.GetAgentType(ctx, namespaceName, agentTypeName)
}
