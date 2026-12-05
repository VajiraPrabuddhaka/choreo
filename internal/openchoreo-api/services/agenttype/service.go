// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agenttype

import (
	"context"
	"fmt"
	"log/slog"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
)

// agentTypeService handles agent type business logic without authorization checks.
// Other services within this layer should use this directly to avoid double authz.
type agentTypeService struct {
	k8sClient client.Client
	logger    *slog.Logger
}

var agentTypeTypeMeta = metav1.TypeMeta{
	APIVersion: openchoreov1alpha1.GroupVersion.String(),
	Kind:       "AgentType",
}

var _ Service = (*agentTypeService)(nil)

// NewService creates a new agent type service without authorization.
func NewService(k8sClient client.Client, logger *slog.Logger) Service {
	return &agentTypeService{
		k8sClient: k8sClient,
		logger:    logger,
	}
}

func (s *agentTypeService) ListAgentTypes(ctx context.Context, namespaceName string, opts services.ListOptions) (*services.ListResult[openchoreov1alpha1.AgentType], error) {
	s.logger.Debug("Listing agent types", "namespace", namespaceName, "limit", opts.Limit, "cursor", opts.Cursor)

	commonOpts, err := services.BuildListOptions(opts)
	if err != nil {
		return nil, err
	}
	listOpts := append([]client.ListOption{client.InNamespace(namespaceName)}, commonOpts...)

	var atList openchoreov1alpha1.AgentTypeList
	if err := s.k8sClient.List(ctx, &atList, listOpts...); err != nil {
		s.logger.Error("Failed to list agent types", "error", err)
		return nil, fmt.Errorf("failed to list agent types: %w", err)
	}

	for i := range atList.Items {
		atList.Items[i].TypeMeta = agentTypeTypeMeta
	}

	result := &services.ListResult[openchoreov1alpha1.AgentType]{
		Items:      atList.Items,
		NextCursor: atList.Continue,
	}
	if atList.RemainingItemCount != nil {
		remaining := *atList.RemainingItemCount
		result.RemainingCount = &remaining
	}

	s.logger.Debug("Listed agent types", "namespace", namespaceName, "count", len(atList.Items))
	return result, nil
}

func (s *agentTypeService) GetAgentType(ctx context.Context, namespaceName, agentTypeName string) (*openchoreov1alpha1.AgentType, error) {
	s.logger.Debug("Getting agent type", "namespace", namespaceName, "agentType", agentTypeName)

	at := &openchoreov1alpha1.AgentType{}
	key := client.ObjectKey{
		Name:      agentTypeName,
		Namespace: namespaceName,
	}

	if err := s.k8sClient.Get(ctx, key, at); err != nil {
		if client.IgnoreNotFound(err) == nil {
			s.logger.Warn("Agent type not found", "namespace", namespaceName, "agentType", agentTypeName)
			return nil, ErrAgentTypeNotFound
		}
		s.logger.Error("Failed to get agent type", "error", err)
		return nil, fmt.Errorf("failed to get agent type: %w", err)
	}

	at.TypeMeta = agentTypeTypeMeta
	return at, nil
}
