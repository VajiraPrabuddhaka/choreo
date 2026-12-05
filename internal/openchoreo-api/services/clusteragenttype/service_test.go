// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package clusteragenttype

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/testutil"
)

func TestListClusterAgentTypes(t *testing.T) {
	ctx := context.Background()

	t.Run("success with items", func(t *testing.T) {
		svc := NewService(testutil.NewFakeClient(
			testutil.NewClusterAgentType("cat-1"),
			testutil.NewClusterAgentType("cat-2"),
		), testutil.TestLogger())

		result, err := svc.ListClusterAgentTypes(ctx, services.ListOptions{})
		require.NoError(t, err)
		require.Len(t, result.Items, 2)
		for _, item := range result.Items {
			assert.Equal(t, clusterAgentTypeTypeMeta, item.TypeMeta)
		}
	})

	t.Run("empty list", func(t *testing.T) {
		svc := NewService(testutil.NewFakeClient(), testutil.TestLogger())

		result, err := svc.ListClusterAgentTypes(ctx, services.ListOptions{})
		require.NoError(t, err)
		assert.Empty(t, result.Items)
	})

	t.Run("invalid label selector", func(t *testing.T) {
		svc := NewService(testutil.NewFakeClient(), testutil.TestLogger())

		_, err := svc.ListClusterAgentTypes(ctx, services.ListOptions{LabelSelector: "===invalid"})
		var validationErr *services.ValidationError
		require.ErrorAs(t, err, &validationErr)
	})
}

func TestGetClusterAgentType(t *testing.T) {
	ctx := context.Background()

	t.Run("found", func(t *testing.T) {
		svc := NewService(testutil.NewFakeClient(testutil.NewClusterAgentType("agent-service")), testutil.TestLogger())

		result, err := svc.GetClusterAgentType(ctx, "agent-service")
		require.NoError(t, err)
		assert.Equal(t, clusterAgentTypeTypeMeta, result.TypeMeta)
		assert.Equal(t, "agent-service", result.Name)
	})

	t.Run("not found", func(t *testing.T) {
		svc := NewService(testutil.NewFakeClient(), testutil.TestLogger())

		_, err := svc.GetClusterAgentType(ctx, "nonexistent")
		require.ErrorIs(t, err, ErrClusterAgentTypeNotFound)
	})
}
