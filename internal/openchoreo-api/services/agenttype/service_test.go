// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agenttype

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/testutil"
)

const testNamespace = "test-ns"

func TestListAgentTypes(t *testing.T) {
	ctx := context.Background()

	t.Run("lists the types of the namespace", func(t *testing.T) {
		svc := NewService(testutil.NewFakeClient(
			testutil.NewAgentType(testNamespace, "at-1"),
			testutil.NewAgentType(testNamespace, "at-2"),
			testutil.NewAgentType("other-ns", "at-3"),
		), testutil.TestLogger())

		result, err := svc.ListAgentTypes(ctx, testNamespace, services.ListOptions{})
		require.NoError(t, err)
		require.Len(t, result.Items, 2)
		for _, item := range result.Items {
			assert.Equal(t, agentTypeTypeMeta, item.TypeMeta)
		}
	})

	t.Run("empty list", func(t *testing.T) {
		svc := NewService(testutil.NewFakeClient(), testutil.TestLogger())

		result, err := svc.ListAgentTypes(ctx, testNamespace, services.ListOptions{})
		require.NoError(t, err)
		assert.Empty(t, result.Items)
	})

	t.Run("invalid label selector", func(t *testing.T) {
		svc := NewService(testutil.NewFakeClient(), testutil.TestLogger())

		_, err := svc.ListAgentTypes(ctx, testNamespace, services.ListOptions{LabelSelector: "===invalid"})
		var validationErr *services.ValidationError
		require.ErrorAs(t, err, &validationErr)
	})
}

func TestGetAgentType(t *testing.T) {
	ctx := context.Background()

	t.Run("found", func(t *testing.T) {
		svc := NewService(testutil.NewFakeClient(testutil.NewAgentType(testNamespace, "agent-service")), testutil.TestLogger())

		result, err := svc.GetAgentType(ctx, testNamespace, "agent-service")
		require.NoError(t, err)
		assert.Equal(t, agentTypeTypeMeta, result.TypeMeta)
		assert.Equal(t, "agent-service", result.Name)
		assert.Equal(t, "deployment", result.Spec.WorkloadType)
	})

	t.Run("not found", func(t *testing.T) {
		svc := NewService(testutil.NewFakeClient(), testutil.TestLogger())

		_, err := svc.GetAgentType(ctx, testNamespace, "nonexistent")
		require.ErrorIs(t, err, ErrAgentTypeNotFound)
	})
}
