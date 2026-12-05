// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package clusteragenttype

import (
	"context"
	"fmt"
	"log/slog"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
)

// clusterAgentTypeService handles cluster agent type business logic without authorization checks.
type clusterAgentTypeService struct {
	k8sClient client.Client
	logger    *slog.Logger
}

var _ Service = (*clusterAgentTypeService)(nil)

var clusterAgentTypeTypeMeta = metav1.TypeMeta{
	APIVersion: openchoreov1alpha1.GroupVersion.String(),
	Kind:       "ClusterAgentType",
}

// NewService creates a new cluster agent type service without authorization.
func NewService(k8sClient client.Client, logger *slog.Logger) Service {
	return &clusterAgentTypeService{
		k8sClient: k8sClient,
		logger:    logger,
	}
}

func (s *clusterAgentTypeService) ListClusterAgentTypes(ctx context.Context, opts services.ListOptions) (*services.ListResult[openchoreov1alpha1.ClusterAgentType], error) {
	s.logger.Debug("Listing cluster agent types", "limit", opts.Limit, "cursor", opts.Cursor)

	listOpts, err := services.BuildListOptions(opts)
	if err != nil {
		return nil, err
	}

	var catList openchoreov1alpha1.ClusterAgentTypeList
	if err := s.k8sClient.List(ctx, &catList, listOpts...); err != nil {
		s.logger.Error("Failed to list cluster agent types", "error", err)
		return nil, fmt.Errorf("failed to list cluster agent types: %w", err)
	}

	for i := range catList.Items {
		catList.Items[i].TypeMeta = clusterAgentTypeTypeMeta
	}

	result := &services.ListResult[openchoreov1alpha1.ClusterAgentType]{
		Items:      catList.Items,
		NextCursor: catList.Continue,
	}
	if catList.RemainingItemCount != nil {
		remaining := *catList.RemainingItemCount
		result.RemainingCount = &remaining
	}

	s.logger.Debug("Listed cluster agent types", "count", len(catList.Items))
	return result, nil
}

func (s *clusterAgentTypeService) GetClusterAgentType(ctx context.Context, clusterAgentTypeName string) (*openchoreov1alpha1.ClusterAgentType, error) {
	s.logger.Debug("Getting cluster agent type", "clusterAgentType", clusterAgentTypeName)

	cat := &openchoreov1alpha1.ClusterAgentType{}
	if err := s.k8sClient.Get(ctx, client.ObjectKey{Name: clusterAgentTypeName}, cat); err != nil {
		if client.IgnoreNotFound(err) == nil {
			s.logger.Warn("Cluster agent type not found", "clusterAgentType", clusterAgentTypeName)
			return nil, ErrClusterAgentTypeNotFound
		}
		s.logger.Error("Failed to get cluster agent type", "error", err)
		return nil, fmt.Errorf("failed to get cluster agent type: %w", err)
	}

	cat.TypeMeta = clusterAgentTypeTypeMeta
	return cat, nil
}
