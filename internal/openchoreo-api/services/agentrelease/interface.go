// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agentrelease

import (
	"context"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
)

// Service defines the agent release service interface. AgentReleases are cut by
// the Agent controller, so the service only reads them.
type Service interface {
	ListAgentReleases(ctx context.Context, namespaceName, agentName string, opts services.ListOptions) (*services.ListResult[openchoreov1alpha1.AgentRelease], error)
	GetAgentRelease(ctx context.Context, namespaceName, agentReleaseName string) (*openchoreov1alpha1.AgentRelease, error)
}
