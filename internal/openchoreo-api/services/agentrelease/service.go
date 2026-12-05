// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agentrelease

import (
	"context"
	"fmt"
	"log/slog"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
)

// agentReleaseService handles agent release business logic without authorization checks.
type agentReleaseService struct {
	k8sClient client.Client
	logger    *slog.Logger
}

var agentReleaseTypeMeta = metav1.TypeMeta{
	APIVersion: openchoreov1alpha1.GroupVersion.String(),
	Kind:       "AgentRelease",
}

var _ Service = (*agentReleaseService)(nil)

// NewService creates a new agent release service without authorization.
func NewService(k8sClient client.Client, logger *slog.Logger) Service {
	return &agentReleaseService{
		k8sClient: k8sClient,
		logger:    logger,
	}
}

func (s *agentReleaseService) ListAgentReleases(ctx context.Context, namespaceName, agentName string, opts services.ListOptions) (*services.ListResult[openchoreov1alpha1.AgentRelease], error) {
	s.logger.Debug("Listing agent releases", "namespace", namespaceName, "agent", agentName, "limit", opts.Limit, "cursor", opts.Cursor)

	listFn := func(ctx context.Context, pageOpts services.ListOptions) (*services.ListResult[openchoreov1alpha1.AgentRelease], error) {
		commonOpts, err := services.BuildListOptions(pageOpts)
		if err != nil {
			return nil, err
		}
		listOpts := append([]client.ListOption{client.InNamespace(namespaceName)}, commonOpts...)

		var arList openchoreov1alpha1.AgentReleaseList
		if err := s.k8sClient.List(ctx, &arList, listOpts...); err != nil {
			s.logger.Error("Failed to list agent releases", "error", err)
			return nil, fmt.Errorf("failed to list agent releases: %w", err)
		}

		for i := range arList.Items {
			arList.Items[i].TypeMeta = agentReleaseTypeMeta
		}

		result := &services.ListResult[openchoreov1alpha1.AgentRelease]{
			Items:      arList.Items,
			NextCursor: arList.Continue,
		}
		if arList.RemainingItemCount != nil {
			remaining := *arList.RemainingItemCount
			result.RemainingCount = &remaining
		}
		return result, nil
	}

	if agentName != "" {
		filteredFn := services.PreFilteredList(
			listFn,
			func(ar openchoreov1alpha1.AgentRelease) bool {
				return ar.Spec.Owner.AgentName == agentName
			},
		)
		return filteredFn(ctx, opts)
	}

	return listFn(ctx, opts)
}

func (s *agentReleaseService) GetAgentRelease(ctx context.Context, namespaceName, agentReleaseName string) (*openchoreov1alpha1.AgentRelease, error) {
	s.logger.Debug("Getting agent release", "namespace", namespaceName, "agentRelease", agentReleaseName)

	ar := &openchoreov1alpha1.AgentRelease{}
	key := client.ObjectKey{
		Name:      agentReleaseName,
		Namespace: namespaceName,
	}

	if err := s.k8sClient.Get(ctx, key, ar); err != nil {
		if client.IgnoreNotFound(err) == nil {
			s.logger.Warn("Agent release not found", "namespace", namespaceName, "agentRelease", agentReleaseName)
			return nil, ErrAgentReleaseNotFound
		}
		s.logger.Error("Failed to get agent release", "error", err)
		return nil, fmt.Errorf("failed to get agent release: %w", err)
	}

	ar.TypeMeta = agentReleaseTypeMeta
	return ar, nil
}
