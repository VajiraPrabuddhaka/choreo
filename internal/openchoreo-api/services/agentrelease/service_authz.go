// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agentrelease

import (
	"context"
	"log/slog"

	"sigs.k8s.io/controller-runtime/pkg/client"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	authz "github.com/openchoreo/openchoreo/internal/authz/core"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
)

const (
	resourceTypeAgentRelease = "agentrelease"
)

// agentReleaseServiceWithAuthz wraps a Service and adds authorization checks.
// Handlers should use this. Other services should use the unwrapped Service directly.
//
// Releases are checked at the project scope of the agent they belong to.
type agentReleaseServiceWithAuthz struct {
	internal Service
	authz    *services.AuthzChecker
}

var _ Service = (*agentReleaseServiceWithAuthz)(nil)

// NewServiceWithAuthz creates an agent release service with authorization checks.
func NewServiceWithAuthz(k8sClient client.Client, authzPDP authz.PDP, logger *slog.Logger) Service {
	return &agentReleaseServiceWithAuthz{
		internal: NewService(k8sClient, logger),
		authz:    services.NewAuthzChecker(authzPDP, logger),
	}
}

func viewRequest(namespaceName string, ar *openchoreov1alpha1.AgentRelease) services.CheckRequest {
	return services.CheckRequest{
		Action:       authz.ActionViewAgentRelease,
		ResourceType: resourceTypeAgentRelease,
		ResourceID:   ar.Name,
		Hierarchy: authz.ResourceHierarchy{
			Namespace: namespaceName,
			Project:   ar.Spec.Owner.ProjectName,
		},
	}
}

func (s *agentReleaseServiceWithAuthz) ListAgentReleases(ctx context.Context, namespaceName, agentName string, opts services.ListOptions) (*services.ListResult[openchoreov1alpha1.AgentRelease], error) {
	return services.FilteredList(ctx, opts, s.authz,
		func(ctx context.Context, pageOpts services.ListOptions) (*services.ListResult[openchoreov1alpha1.AgentRelease], error) {
			return s.internal.ListAgentReleases(ctx, namespaceName, agentName, pageOpts)
		},
		func(ar openchoreov1alpha1.AgentRelease) services.CheckRequest {
			return viewRequest(namespaceName, &ar)
		},
	)
}

func (s *agentReleaseServiceWithAuthz) GetAgentRelease(ctx context.Context, namespaceName, agentReleaseName string) (*openchoreov1alpha1.AgentRelease, error) {
	// Fetch the agent release first to get owner info for authz
	ar, err := s.internal.GetAgentRelease(ctx, namespaceName, agentReleaseName)
	if err != nil {
		return nil, err
	}

	if err := s.authz.Check(ctx, viewRequest(namespaceName, ar)); err != nil {
		return nil, err
	}
	return ar, nil
}
