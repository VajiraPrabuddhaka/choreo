// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agentrelease

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/testutil"
)

const (
	testNamespace = "test-ns"
	testProject   = "test-project"
)

func TestListAgentReleases(t *testing.T) {
	ctx := context.Background()
	svc := NewService(testutil.NewFakeClient(
		testutil.NewAgentRelease(testNamespace, testProject, "triage", "triage-r1"),
		testutil.NewAgentRelease(testNamespace, testProject, "triage", "triage-r2"),
		testutil.NewAgentRelease(testNamespace, testProject, "billing", "billing-r1"),
	), testutil.TestLogger())

	t.Run("all releases", func(t *testing.T) {
		result, err := svc.ListAgentReleases(ctx, testNamespace, "", services.ListOptions{})
		require.NoError(t, err)
		require.Len(t, result.Items, 3)
		for _, item := range result.Items {
			assert.Equal(t, agentReleaseTypeMeta, item.TypeMeta)
		}
	})

	t.Run("filters by agent", func(t *testing.T) {
		result, err := svc.ListAgentReleases(ctx, testNamespace, "triage", services.ListOptions{})
		require.NoError(t, err)
		require.Len(t, result.Items, 2)
		for _, item := range result.Items {
			assert.Equal(t, "triage", item.Spec.Owner.AgentName)
		}
	})

	t.Run("unknown agent gives an empty list", func(t *testing.T) {
		result, err := svc.ListAgentReleases(ctx, testNamespace, "missing", services.ListOptions{})
		require.NoError(t, err)
		assert.Empty(t, result.Items)
	})

	t.Run("invalid label selector", func(t *testing.T) {
		_, err := svc.ListAgentReleases(ctx, testNamespace, "", services.ListOptions{LabelSelector: "===invalid"})
		var validationErr *services.ValidationError
		require.ErrorAs(t, err, &validationErr)
	})
}

func TestGetAgentRelease(t *testing.T) {
	ctx := context.Background()
	svc := NewService(testutil.NewFakeClient(
		testutil.NewAgentRelease(testNamespace, testProject, "triage", "triage-r1"),
	), testutil.TestLogger())

	t.Run("found", func(t *testing.T) {
		result, err := svc.GetAgentRelease(ctx, testNamespace, "triage-r1")
		require.NoError(t, err)
		assert.Equal(t, agentReleaseTypeMeta, result.TypeMeta)
		assert.Equal(t, "triage", result.Spec.Owner.AgentName)
	})

	t.Run("not found", func(t *testing.T) {
		_, err := svc.GetAgentRelease(ctx, testNamespace, "nonexistent")
		require.ErrorIs(t, err, ErrAgentReleaseNotFound)
	})
}
