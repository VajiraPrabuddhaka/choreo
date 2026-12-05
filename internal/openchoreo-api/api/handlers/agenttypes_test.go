// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package handlers

import (
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	authzcore "github.com/openchoreo/openchoreo/internal/authz/core"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/api/gen"
	agenttypesvc "github.com/openchoreo/openchoreo/internal/openchoreo-api/services/agenttype"
	clusteragenttypesvc "github.com/openchoreo/openchoreo/internal/openchoreo-api/services/clusteragenttype"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/handlerservices"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/testutil"
)

const testAgentTypeNs = "test-ns"

func newAgentTypeHandler(t *testing.T, objects []client.Object, pdp authzcore.PDP) *Handler {
	t.Helper()
	fakeClient := fake.NewClientBuilder().WithScheme(newTestScheme(t)).WithObjects(objects...).Build()
	return &Handler{
		services: &handlerservices.Services{
			AgentTypeService:        agenttypesvc.NewServiceWithAuthz(fakeClient, pdp, slog.Default()),
			ClusterAgentTypeService: clusteragenttypesvc.NewServiceWithAuthz(fakeClient, pdp, slog.Default()),
		},
		logger: slog.Default(),
	}
}

func TestListAgentTypesHandler(t *testing.T) {
	ctx := testContext()

	t.Run("success - returns items", func(t *testing.T) {
		h := newAgentTypeHandler(t, []client.Object{testutil.NewAgentType(testAgentTypeNs, "agent-service")}, &allowAllPDP{})

		resp, err := h.ListAgentTypes(ctx, gen.ListAgentTypesRequestObject{NamespaceName: testAgentTypeNs})
		require.NoError(t, err)
		typed, ok := resp.(gen.ListAgentTypes200JSONResponse)
		require.True(t, ok, "expected 200 response, got %T", resp)
		require.Len(t, typed.Items, 1)
		assert.Equal(t, "agent-service", typed.Items[0].Metadata.Name)
		require.NotNil(t, typed.Items[0].Spec)
		assert.Equal(t, gen.AgentTypeSpecWorkloadTypeDeployment, typed.Items[0].Spec.WorkloadType)
	})

	t.Run("validation error returns 400", func(t *testing.T) {
		h := newAgentTypeHandler(t, nil, &allowAllPDP{})

		resp, err := h.ListAgentTypes(ctx, gen.ListAgentTypesRequestObject{
			NamespaceName: testAgentTypeNs,
			Params:        gen.ListAgentTypesParams{LabelSelector: ptr.To("===invalid")},
		})
		require.NoError(t, err)
		assert.IsType(t, gen.ListAgentTypes400JSONResponse{}, resp)
	})

	t.Run("unauthorized items filtered out", func(t *testing.T) {
		h := newAgentTypeHandler(t, []client.Object{testutil.NewAgentType(testAgentTypeNs, "agent-service")}, &denyAllPDP{})

		resp, err := h.ListAgentTypes(ctx, gen.ListAgentTypesRequestObject{NamespaceName: testAgentTypeNs})
		require.NoError(t, err)
		typed, ok := resp.(gen.ListAgentTypes200JSONResponse)
		require.True(t, ok, "expected 200 response, got %T", resp)
		assert.Empty(t, typed.Items)
	})
}

func TestGetAgentTypeHandler(t *testing.T) {
	ctx := testContext()

	t.Run("success", func(t *testing.T) {
		h := newAgentTypeHandler(t, []client.Object{testutil.NewAgentType(testAgentTypeNs, "agent-service")}, &allowAllPDP{})

		resp, err := h.GetAgentType(ctx, gen.GetAgentTypeRequestObject{NamespaceName: testAgentTypeNs, AgentTypeName: "agent-service"})
		require.NoError(t, err)
		typed, ok := resp.(gen.GetAgentType200JSONResponse)
		require.True(t, ok, "expected 200 response, got %T", resp)
		assert.Equal(t, "agent-service", typed.Metadata.Name)
	})

	t.Run("not found returns 404", func(t *testing.T) {
		h := newAgentTypeHandler(t, nil, &allowAllPDP{})

		resp, err := h.GetAgentType(ctx, gen.GetAgentTypeRequestObject{NamespaceName: testAgentTypeNs, AgentTypeName: "nonexistent"})
		require.NoError(t, err)
		assert.IsType(t, gen.GetAgentType404JSONResponse{}, resp)
	})

	t.Run("forbidden returns 403", func(t *testing.T) {
		h := newAgentTypeHandler(t, []client.Object{testutil.NewAgentType(testAgentTypeNs, "agent-service")}, &denyAllPDP{})

		resp, err := h.GetAgentType(ctx, gen.GetAgentTypeRequestObject{NamespaceName: testAgentTypeNs, AgentTypeName: "agent-service"})
		require.NoError(t, err)
		assert.IsType(t, gen.GetAgentType403JSONResponse{}, resp)
	})
}

func TestListClusterAgentTypesHandler(t *testing.T) {
	ctx := testContext()

	t.Run("success - returns items", func(t *testing.T) {
		h := newAgentTypeHandler(t, []client.Object{testutil.NewClusterAgentType("agent-service")}, &allowAllPDP{})

		resp, err := h.ListClusterAgentTypes(ctx, gen.ListClusterAgentTypesRequestObject{})
		require.NoError(t, err)
		typed, ok := resp.(gen.ListClusterAgentTypes200JSONResponse)
		require.True(t, ok, "expected 200 response, got %T", resp)
		require.Len(t, typed.Items, 1)
		assert.Equal(t, "agent-service", typed.Items[0].Metadata.Name)
		require.NotNil(t, typed.Items[0].Kind)
		assert.Equal(t, "ClusterAgentType", *typed.Items[0].Kind)
	})

	t.Run("validation error returns 400", func(t *testing.T) {
		h := newAgentTypeHandler(t, nil, &allowAllPDP{})

		resp, err := h.ListClusterAgentTypes(ctx, gen.ListClusterAgentTypesRequestObject{
			Params: gen.ListClusterAgentTypesParams{LabelSelector: ptr.To("===invalid")},
		})
		require.NoError(t, err)
		assert.IsType(t, gen.ListClusterAgentTypes400JSONResponse{}, resp)
	})

	t.Run("unauthorized items filtered out", func(t *testing.T) {
		h := newAgentTypeHandler(t, []client.Object{testutil.NewClusterAgentType("agent-service")}, &denyAllPDP{})

		resp, err := h.ListClusterAgentTypes(ctx, gen.ListClusterAgentTypesRequestObject{})
		require.NoError(t, err)
		typed, ok := resp.(gen.ListClusterAgentTypes200JSONResponse)
		require.True(t, ok, "expected 200 response, got %T", resp)
		assert.Empty(t, typed.Items)
	})
}

func TestGetClusterAgentTypeHandler(t *testing.T) {
	ctx := testContext()

	t.Run("success", func(t *testing.T) {
		h := newAgentTypeHandler(t, []client.Object{testutil.NewClusterAgentType("agent-service")}, &allowAllPDP{})

		resp, err := h.GetClusterAgentType(ctx, gen.GetClusterAgentTypeRequestObject{ClusterAgentTypeName: "agent-service"})
		require.NoError(t, err)
		typed, ok := resp.(gen.GetClusterAgentType200JSONResponse)
		require.True(t, ok, "expected 200 response, got %T", resp)
		assert.Equal(t, "agent-service", typed.Metadata.Name)
	})

	t.Run("not found returns 404", func(t *testing.T) {
		h := newAgentTypeHandler(t, nil, &allowAllPDP{})

		resp, err := h.GetClusterAgentType(ctx, gen.GetClusterAgentTypeRequestObject{ClusterAgentTypeName: "nonexistent"})
		require.NoError(t, err)
		assert.IsType(t, gen.GetClusterAgentType404JSONResponse{}, resp)
	})

	t.Run("forbidden returns 403", func(t *testing.T) {
		h := newAgentTypeHandler(t, []client.Object{testutil.NewClusterAgentType("agent-service")}, &denyAllPDP{})

		resp, err := h.GetClusterAgentType(ctx, gen.GetClusterAgentTypeRequestObject{ClusterAgentTypeName: "agent-service"})
		require.NoError(t, err)
		assert.IsType(t, gen.GetClusterAgentType403JSONResponse{}, resp)
	})
}
