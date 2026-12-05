// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package k8sresources

import (
	"context"
	"fmt"

	"sigs.k8s.io/controller-runtime/pkg/client"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/models"
)

// GetAgentResourceTree returns hierarchical views of the live Kubernetes
// resources deployed by the RenderedRelease of an agent release binding.
func (s *k8sResourcesService) GetAgentResourceTree(ctx context.Context, namespaceName, agentReleaseBindingName string) (*K8sResourceTreeResult, error) {
	s.logger.Debug("Getting k8s resource tree", "namespace", namespaceName, "agentReleaseBinding", agentReleaseBindingName)

	if s.gatewayClient == nil {
		return nil, fmt.Errorf("gateway client is not configured")
	}

	releaseContexts, _, err := s.resolveAgentReleaseContexts(ctx, namespaceName, agentReleaseBindingName)
	if err != nil {
		return nil, err
	}

	return s.buildReleaseTrees(ctx, releaseContexts), nil
}

// GetAgentResourceEvents returns Kubernetes events for a specific resource in
// the resource tree of an agent release binding.
func (s *k8sResourcesService) GetAgentResourceEvents(ctx context.Context, namespaceName, agentReleaseBindingName, group, version, kind, name string) (*models.ResourceEventsResponse, error) {
	s.logger.Debug("Getting k8s resource events", "namespace", namespaceName, "agentReleaseBinding", agentReleaseBindingName,
		"group", group, "version", version, "kind", kind, "name", name)

	if s.gatewayClient == nil {
		return nil, fmt.Errorf("gateway client is not configured")
	}

	releaseContexts, dropped, err := s.resolveAgentReleaseContexts(ctx, namespaceName, agentReleaseBindingName)
	if err != nil {
		return nil, err
	}

	return s.resourceEvents(ctx, releaseContexts, dropped, group, version, kind, name)
}

// GetAgentResourceLogs returns logs for a specific pod in the resource tree of
// an agent release binding, in the same way as GetResourceLogs.
func (s *k8sResourcesService) GetAgentResourceLogs(ctx context.Context, namespaceName, agentReleaseBindingName, podName, container string, sinceSeconds *int64) (*models.ResourcePodLogsResponse, error) {
	s.logger.Debug("Getting k8s resource logs", "namespace", namespaceName, "agentReleaseBinding", agentReleaseBindingName,
		"pod", podName, "container", container)

	if s.gatewayClient == nil {
		return nil, fmt.Errorf("gateway client is not configured")
	}

	releaseContexts, dropped, err := s.resolveAgentReleaseContexts(ctx, namespaceName, agentReleaseBindingName)
	if err != nil {
		return nil, err
	}

	return s.resourceLogs(ctx, releaseContexts, dropped, podName, container, sinceSeconds)
}

// resolveAgentReleaseContexts fetches the AgentReleaseBinding and resolves the
// RenderedRelease it owns. That release has the name of the main-line release
// of a Component with the agent's name, so only its controller identifies it.
func (s *k8sResourcesService) resolveAgentReleaseContexts(ctx context.Context, namespaceName, agentReleaseBindingName string) ([]releaseContext, []*openchoreov1alpha1.RenderedRelease, error) {
	var arb openchoreov1alpha1.AgentReleaseBinding
	if err := s.k8sClient.Get(ctx, client.ObjectKey{Namespace: namespaceName, Name: agentReleaseBindingName}, &arb); err != nil {
		if client.IgnoreNotFound(err) == nil {
			return nil, nil, ErrAgentReleaseBindingNotFound
		}
		return nil, nil, fmt.Errorf("failed to get agent release binding: %w", err)
	}

	return s.resolveOwnedReleaseContexts(ctx, namespaceName, &arb, arb.Spec.Environment)
}
