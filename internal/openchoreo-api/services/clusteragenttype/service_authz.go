// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package clusteragenttype

import (
	"context"
	"log/slog"

	"sigs.k8s.io/controller-runtime/pkg/client"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	authz "github.com/openchoreo/openchoreo/internal/authz/core"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
)

const (
	resourceTypeClusterAgentType = "clusteragenttype"
)

// clusterAgentTypeServiceWithAuthz wraps a Service and adds authorization checks.
// Handlers should use this. Other services should use the unwrapped Service directly.
type clusterAgentTypeServiceWithAuthz struct {
	internal Service
	authz    *services.AuthzChecker
}

var _ Service = (*clusterAgentTypeServiceWithAuthz)(nil)

// NewServiceWithAuthz creates a cluster agent type service with authorization checks.
func NewServiceWithAuthz(k8sClient client.Client, authzPDP authz.PDP, logger *slog.Logger) Service {
	return &clusterAgentTypeServiceWithAuthz{
		internal: NewService(k8sClient, logger),
		authz:    services.NewAuthzChecker(authzPDP, logger),
	}
}

func viewRequest(clusterAgentTypeName string) services.CheckRequest {
	return services.CheckRequest{
		Action:       authz.ActionViewClusterAgentType,
		ResourceType: resourceTypeClusterAgentType,
		ResourceID:   clusterAgentTypeName,
		Hierarchy:    authz.ResourceHierarchy{},
	}
}

func (s *clusterAgentTypeServiceWithAuthz) ListClusterAgentTypes(ctx context.Context, opts services.ListOptions) (*services.ListResult[openchoreov1alpha1.ClusterAgentType], error) {
	return services.FilteredList(ctx, opts, s.authz,
		func(ctx context.Context, pageOpts services.ListOptions) (*services.ListResult[openchoreov1alpha1.ClusterAgentType], error) {
			return s.internal.ListClusterAgentTypes(ctx, pageOpts)
		},
		func(cat openchoreov1alpha1.ClusterAgentType) services.CheckRequest {
			return viewRequest(cat.Name)
		},
	)
}

func (s *clusterAgentTypeServiceWithAuthz) GetClusterAgentType(ctx context.Context, clusterAgentTypeName string) (*openchoreov1alpha1.ClusterAgentType, error) {
	if err := s.authz.Check(ctx, viewRequest(clusterAgentTypeName)); err != nil {
		return nil, err
	}
	return s.internal.GetClusterAgentType(ctx, clusterAgentTypeName)
}
