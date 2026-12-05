// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agentreleasebinding

import (
	"context"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
)

// Service defines the agent release binding service interface.
type Service interface {
	CreateAgentReleaseBinding(ctx context.Context, namespaceName string, rb *openchoreov1alpha1.AgentReleaseBinding) (*openchoreov1alpha1.AgentReleaseBinding, error)
	UpdateAgentReleaseBinding(ctx context.Context, namespaceName string, rb *openchoreov1alpha1.AgentReleaseBinding) (*openchoreov1alpha1.AgentReleaseBinding, error)
	ListAgentReleaseBindings(ctx context.Context, namespaceName, agentName string, opts services.ListOptions) (*services.ListResult[openchoreov1alpha1.AgentReleaseBinding], error)
	GetAgentReleaseBinding(ctx context.Context, namespaceName, agentReleaseBindingName string) (*openchoreov1alpha1.AgentReleaseBinding, error)
	DeleteAgentReleaseBinding(ctx context.Context, namespaceName, agentReleaseBindingName string) error
}
