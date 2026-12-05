// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agenta2a

import (
	"context"
	"fmt"
	"log/slog"

	"sigs.k8s.io/controller-runtime/pkg/client"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	authz "github.com/openchoreo/openchoreo/internal/authz/core"
	"github.com/openchoreo/openchoreo/internal/clients/gateway"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
	"github.com/openchoreo/openchoreo/internal/server/middleware/audit"
)

const resourceTypeAgent = "agent"

// agentA2AServiceWithAuthz wraps a Service and adds authorization checks. Both the
// agent card and the JSON-RPC requests need agent:invoke on the agent of the binding,
// at its project, as an Agent has no level of its own in the authz hierarchy, and with
// the binding's environment as the resource.environment attribute.
type agentA2AServiceWithAuthz struct {
	internal  Service
	k8sClient client.Client
	authz     *services.AuthzChecker
}

var _ Service = (*agentA2AServiceWithAuthz)(nil)

// NewServiceWithAuthz creates an agent A2A service with authorization checks.
func NewServiceWithAuthz(k8sClient client.Client, gatewayClient *gateway.Client, authzPDP authz.PDP, logger *slog.Logger) Service {
	return &agentA2AServiceWithAuthz{
		internal:  NewService(k8sClient, gatewayClient, logger),
		k8sClient: k8sClient,
		authz:     services.NewAuthzChecker(authzPDP, logger),
	}
}

func (s *agentA2AServiceWithAuthz) GetAgentCard(ctx context.Context, namespaceName, agentReleaseBindingName string) (map[string]any, error) {
	if err := s.authorize(ctx, namespaceName, agentReleaseBindingName); err != nil {
		return nil, err
	}
	return s.internal.GetAgentCard(ctx, namespaceName, agentReleaseBindingName)
}

// Invoke records the JSON-RPC method, and the task of a task request, for the audit
// record. It never records a message, which the caller wrote for the agent.
func (s *agentA2AServiceWithAuthz) Invoke(ctx context.Context, namespaceName, agentReleaseBindingName string, request map[string]any) (map[string]any, error) {
	params := map[string]any{}
	if method, ok := request["method"].(string); ok {
		params["method"] = method
	}
	if p, ok := request["params"].(map[string]any); ok {
		if taskID, ok := p["id"].(string); ok {
			params["taskId"] = taskID
		}
	}
	audit.SetRequest(ctx, params)

	if err := s.authorize(ctx, namespaceName, agentReleaseBindingName); err != nil {
		return nil, err
	}
	return s.internal.Invoke(ctx, namespaceName, agentReleaseBindingName, request)
}

// authorize checks agent:invoke on the agent of a binding.
func (s *agentA2AServiceWithAuthz) authorize(ctx context.Context, namespaceName, agentReleaseBindingName string) error {
	binding := &openchoreov1alpha1.AgentReleaseBinding{}
	if err := s.k8sClient.Get(ctx, client.ObjectKey{Namespace: namespaceName, Name: agentReleaseBindingName}, binding); err != nil {
		if client.IgnoreNotFound(err) == nil {
			return ErrAgentReleaseBindingNotFound
		}
		return fmt.Errorf("failed to get agent release binding: %w", err)
	}
	return s.authz.Check(ctx, services.CheckRequest{
		Action:       authz.ActionInvokeAgent,
		ResourceType: resourceTypeAgent,
		ResourceID:   binding.Spec.Owner.AgentName,
		Hierarchy: authz.ResourceHierarchy{
			Namespace: namespaceName,
			Project:   binding.Spec.Owner.ProjectName,
		},
		Context: authz.Context{
			Resource: authz.ResourceAttribute{
				Environment: services.FormatDualScopedResourceName(namespaceName, binding.Spec.Environment, false),
			},
		},
	})
}
