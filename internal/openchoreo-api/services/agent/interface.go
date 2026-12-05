// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
)

// Service defines the agent service interface.
// Both the core service (no authz) and the authz-wrapped service implement this.
// Methods accept and return Kubernetes CRD types directly for alignment with
// the K8s-native API design.
type Service interface {
	CreateAgent(ctx context.Context, namespaceName string, agent *openchoreov1alpha1.Agent) (*openchoreov1alpha1.Agent, error)
	UpdateAgent(ctx context.Context, namespaceName string, agent *openchoreov1alpha1.Agent) (*openchoreov1alpha1.Agent, error)
	ListAgents(ctx context.Context, namespaceName, projectName string, opts services.ListOptions) (*services.ListResult[openchoreov1alpha1.Agent], error)
	GetAgent(ctx context.Context, namespaceName, agentName string) (*openchoreov1alpha1.Agent, error)
	DeleteAgent(ctx context.Context, namespaceName, agentName string) error
}
