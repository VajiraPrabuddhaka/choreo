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
	agentreleasesvc "github.com/openchoreo/openchoreo/internal/openchoreo-api/services/agentrelease"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/handlerservices"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/testutil"
)

const (
	testARNs      = "test-ns"
	testARProject = "test-project"
)

func newAgentReleaseHandler(t *testing.T, objects []client.Object, pdp authzcore.PDP) *Handler {
	t.Helper()
	fakeClient := fake.NewClientBuilder().WithScheme(newTestScheme(t)).WithObjects(objects...).Build()
	return &Handler{
		services: &handlerservices.Services{
			AgentReleaseService: agentreleasesvc.NewServiceWithAuthz(fakeClient, pdp, slog.Default()),
		},
		logger: slog.Default(),
	}
}

func TestListAgentReleasesHandler(t *testing.T) {
	ctx := testContext()
	objects := []client.Object{
		testutil.NewAgentRelease(testARNs, testARProject, "triage", "triage-r1"),
		testutil.NewAgentRelease(testARNs, testARProject, "billing", "billing-r1"),
	}

	t.Run("success - returns items", func(t *testing.T) {
		h := newAgentReleaseHandler(t, objects, &allowAllPDP{})

		resp, err := h.ListAgentReleases(ctx, gen.ListAgentReleasesRequestObject{NamespaceName: testARNs})
		require.NoError(t, err)
		typed, ok := resp.(gen.ListAgentReleases200JSONResponse)
		require.True(t, ok, "expected 200 response, got %T", resp)
		require.Len(t, typed.Items, 2)
	})

	t.Run("filtered by agent", func(t *testing.T) {
		h := newAgentReleaseHandler(t, objects, &allowAllPDP{})

		resp, err := h.ListAgentReleases(ctx, gen.ListAgentReleasesRequestObject{
			NamespaceName: testARNs,
			Params:        gen.ListAgentReleasesParams{Agent: ptr.To("triage")},
		})
		require.NoError(t, err)
		typed, ok := resp.(gen.ListAgentReleases200JSONResponse)
		require.True(t, ok, "expected 200 response, got %T", resp)
		require.Len(t, typed.Items, 1)
		assert.Equal(t, "triage-r1", typed.Items[0].Metadata.Name)
	})

	t.Run("validation error returns 400", func(t *testing.T) {
		h := newAgentReleaseHandler(t, nil, &allowAllPDP{})

		resp, err := h.ListAgentReleases(ctx, gen.ListAgentReleasesRequestObject{
			NamespaceName: testARNs,
			Params:        gen.ListAgentReleasesParams{LabelSelector: ptr.To("===invalid")},
		})
		require.NoError(t, err)
		assert.IsType(t, gen.ListAgentReleases400JSONResponse{}, resp)
	})

	t.Run("unauthorized items filtered out", func(t *testing.T) {
		h := newAgentReleaseHandler(t, objects, &denyAllPDP{})

		resp, err := h.ListAgentReleases(ctx, gen.ListAgentReleasesRequestObject{NamespaceName: testARNs})
		require.NoError(t, err)
		typed, ok := resp.(gen.ListAgentReleases200JSONResponse)
		require.True(t, ok, "expected 200 response, got %T", resp)
		assert.Empty(t, typed.Items)
	})
}

func TestGetAgentReleaseHandler(t *testing.T) {
	ctx := testContext()
	objects := []client.Object{testutil.NewAgentRelease(testARNs, testARProject, "triage", "triage-r1")}

	t.Run("success", func(t *testing.T) {
		h := newAgentReleaseHandler(t, objects, &allowAllPDP{})

		resp, err := h.GetAgentRelease(ctx, gen.GetAgentReleaseRequestObject{NamespaceName: testARNs, AgentReleaseName: "triage-r1"})
		require.NoError(t, err)
		typed, ok := resp.(gen.GetAgentRelease200JSONResponse)
		require.True(t, ok, "expected 200 response, got %T", resp)
		require.NotNil(t, typed.Spec)
		assert.Equal(t, "triage", typed.Spec.Owner.AgentName)
		assert.Equal(t, "ghcr.io/openchoreo/test:latest", typed.Spec.Workload.Container.Image)
	})

	t.Run("not found returns 404", func(t *testing.T) {
		h := newAgentReleaseHandler(t, nil, &allowAllPDP{})

		resp, err := h.GetAgentRelease(ctx, gen.GetAgentReleaseRequestObject{NamespaceName: testARNs, AgentReleaseName: "nonexistent"})
		require.NoError(t, err)
		assert.IsType(t, gen.GetAgentRelease404JSONResponse{}, resp)
	})

	t.Run("forbidden returns 403", func(t *testing.T) {
		h := newAgentReleaseHandler(t, objects, &denyAllPDP{})

		resp, err := h.GetAgentRelease(ctx, gen.GetAgentReleaseRequestObject{NamespaceName: testARNs, AgentReleaseName: "triage-r1"})
		require.NoError(t, err)
		assert.IsType(t, gen.GetAgentRelease403JSONResponse{}, resp)
	})
}
