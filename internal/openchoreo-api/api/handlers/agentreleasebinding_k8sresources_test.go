// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package handlers

import (
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/api/gen"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/models"
	svcpkg "github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/handlerservices"
	k8sresourcessvc "github.com/openchoreo/openchoreo/internal/openchoreo-api/services/k8sresources"
	k8sresourcesmocks "github.com/openchoreo/openchoreo/internal/openchoreo-api/services/k8sresources/mocks"
)

func newHandlerWithK8sResourcesService(svc k8sresourcessvc.Service) *Handler {
	return &Handler{
		services: &handlerservices.Services{K8sResourcesService: svc},
		logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

func TestGetAgentReleaseBindingK8sResourceTreeHandler(t *testing.T) {
	ctx := testContext()

	t.Run("converts the release and its nodes", func(t *testing.T) {
		rendered := &openchoreov1alpha1.RenderedRelease{}
		rendered.Name = "support-triage-development"
		svc := k8sresourcesmocks.NewMockService(t)
		svc.EXPECT().GetAgentResourceTree(mock.Anything, "test-ns", "triage-dev").Return(&k8sresourcessvc.K8sResourceTreeResult{
			RenderedReleases: []k8sresourcessvc.ReleaseResourceTree{{
				Name:        "support-triage-development",
				TargetPlane: "dataplane",
				Nodes:       []models.ResourceNode{{Kind: "Deployment", Name: "support-triage"}},
				Release:     rendered,
			}},
		}, nil)

		resp, err := newHandlerWithK8sResourcesService(svc).GetAgentReleaseBindingK8sResourceTree(ctx,
			gen.GetAgentReleaseBindingK8sResourceTreeRequestObject{NamespaceName: "test-ns", AgentReleaseBindingName: "triage-dev"})
		require.NoError(t, err)
		typed, ok := resp.(gen.GetAgentReleaseBindingK8sResourceTree200JSONResponse)
		require.True(t, ok, "expected 200 response, got %T", resp)
		require.Len(t, typed.RenderedReleases, 1)
		assert.Equal(t, gen.ReleaseResourceTreeTargetPlane("dataplane"), typed.RenderedReleases[0].TargetPlane)
		require.Len(t, typed.RenderedReleases[0].Nodes, 1)
		assert.Equal(t, "support-triage", typed.RenderedReleases[0].Nodes[0].Name)
		require.NotNil(t, typed.RenderedReleases[0].RenderedRelease)
	})

	tests := []struct {
		name    string
		svcErr  error
		wantTyp any
	}{
		{"forbidden -> 403", svcpkg.ErrForbidden, gen.GetAgentReleaseBindingK8sResourceTree403JSONResponse{}},
		{"binding not found -> 404", k8sresourcessvc.ErrAgentReleaseBindingNotFound, gen.GetAgentReleaseBindingK8sResourceTree404JSONResponse{}},
		{"environment not found -> 404", k8sresourcessvc.ErrEnvironmentNotFound, gen.GetAgentReleaseBindingK8sResourceTree404JSONResponse{}},
		{"other error -> 500", errors.New("boom"), gen.GetAgentReleaseBindingK8sResourceTree500JSONResponse{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := k8sresourcesmocks.NewMockService(t)
			svc.EXPECT().GetAgentResourceTree(mock.Anything, mock.Anything, mock.Anything).Return(nil, tt.svcErr)

			resp, err := newHandlerWithK8sResourcesService(svc).GetAgentReleaseBindingK8sResourceTree(ctx,
				gen.GetAgentReleaseBindingK8sResourceTreeRequestObject{NamespaceName: "test-ns", AgentReleaseBindingName: "triage-dev"})
			require.NoError(t, err)
			assert.IsType(t, tt.wantTyp, resp)
		})
	}
}

func TestGetAgentReleaseBindingK8sResourceEventsHandler(t *testing.T) {
	ctx := testContext()

	t.Run("an omitted group is the core group", func(t *testing.T) {
		svc := k8sresourcesmocks.NewMockService(t)
		svc.EXPECT().GetAgentResourceEvents(mock.Anything, "test-ns", "triage-dev", "", "v1", "Pod", "triage-0").
			Return(&models.ResourceEventsResponse{Events: []models.ResourceEvent{{Reason: "Started"}}}, nil)

		resp, err := newHandlerWithK8sResourcesService(svc).GetAgentReleaseBindingK8sResourceEvents(ctx,
			gen.GetAgentReleaseBindingK8sResourceEventsRequestObject{
				NamespaceName:           "test-ns",
				AgentReleaseBindingName: "triage-dev",
				Params:                  gen.GetAgentReleaseBindingK8sResourceEventsParams{Version: "v1", Kind: "Pod", Name: "triage-0"},
			})
		require.NoError(t, err)
		typed, ok := resp.(gen.GetAgentReleaseBindingK8sResourceEvents200JSONResponse)
		require.True(t, ok, "expected 200 response, got %T", resp)
		require.Len(t, typed.Events, 1)
		assert.Equal(t, "Started", typed.Events[0].Reason)
	})

	tests := []struct {
		name    string
		svcErr  error
		wantTyp any
	}{
		{"forbidden -> 403", svcpkg.ErrForbidden, gen.GetAgentReleaseBindingK8sResourceEvents403JSONResponse{}},
		{"binding not found -> 404", k8sresourcessvc.ErrAgentReleaseBindingNotFound, gen.GetAgentReleaseBindingK8sResourceEvents404JSONResponse{}},
		{"resource not found -> 404", k8sresourcessvc.ErrResourceNotFound, gen.GetAgentReleaseBindingK8sResourceEvents404JSONResponse{}},
		{"incomplete tree -> 500", k8sresourcessvc.ErrResourceTreeIncomplete, gen.GetAgentReleaseBindingK8sResourceEvents500JSONResponse{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := k8sresourcesmocks.NewMockService(t)
			svc.EXPECT().GetAgentResourceEvents(mock.Anything, mock.Anything, mock.Anything, mock.Anything,
				mock.Anything, mock.Anything, mock.Anything).Return(nil, tt.svcErr)

			resp, err := newHandlerWithK8sResourcesService(svc).GetAgentReleaseBindingK8sResourceEvents(ctx,
				gen.GetAgentReleaseBindingK8sResourceEventsRequestObject{
					NamespaceName:           "test-ns",
					AgentReleaseBindingName: "triage-dev",
					Params:                  gen.GetAgentReleaseBindingK8sResourceEventsParams{Version: "v1", Kind: "Pod", Name: "triage-0"},
				})
			require.NoError(t, err)
			assert.IsType(t, tt.wantTyp, resp)
		})
	}
}

func TestGetAgentReleaseBindingK8sResourceLogsHandler(t *testing.T) {
	ctx := testContext()

	t.Run("returns the log entries", func(t *testing.T) {
		since := int64(60)
		svc := k8sresourcesmocks.NewMockService(t)
		svc.EXPECT().GetAgentResourceLogs(mock.Anything, "test-ns", "triage-dev", "triage-0", "", &since).
			Return(&models.ResourcePodLogsResponse{LogEntries: []models.PodLogEntry{
				{Timestamp: "2026-12-05T07:32:03Z", Log: "serving A2A", Container: "main"},
			}}, nil)

		resp, err := newHandlerWithK8sResourcesService(svc).GetAgentReleaseBindingK8sResourceLogs(ctx,
			gen.GetAgentReleaseBindingK8sResourceLogsRequestObject{
				NamespaceName:           "test-ns",
				AgentReleaseBindingName: "triage-dev",
				Params:                  gen.GetAgentReleaseBindingK8sResourceLogsParams{PodName: "triage-0", SinceSeconds: &since},
			})
		require.NoError(t, err)
		typed, ok := resp.(gen.GetAgentReleaseBindingK8sResourceLogs200JSONResponse)
		require.True(t, ok, "expected 200 response, got %T", resp)
		require.Len(t, typed.LogEntries, 1)
		assert.Equal(t, "serving A2A", typed.LogEntries[0].Log)
	})

	tests := []struct {
		name    string
		svcErr  error
		wantTyp any
	}{
		{"forbidden -> 403", svcpkg.ErrForbidden, gen.GetAgentReleaseBindingK8sResourceLogs403JSONResponse{}},
		{"binding not found -> 404", k8sresourcessvc.ErrAgentReleaseBindingNotFound, gen.GetAgentReleaseBindingK8sResourceLogs404JSONResponse{}},
		{"pod not found -> 404", k8sresourcessvc.ErrResourceNotFound, gen.GetAgentReleaseBindingK8sResourceLogs404JSONResponse{}},
		{"invalid container -> 400", k8sresourcessvc.ErrInvalidContainer, gen.GetAgentReleaseBindingK8sResourceLogs400JSONResponse{}},
		{"ambiguous pod -> 500", k8sresourcessvc.ErrResourceMatchAmbiguous, gen.GetAgentReleaseBindingK8sResourceLogs500JSONResponse{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := k8sresourcesmocks.NewMockService(t)
			svc.EXPECT().GetAgentResourceLogs(mock.Anything, mock.Anything, mock.Anything, mock.Anything,
				mock.Anything, mock.Anything).Return(nil, tt.svcErr)

			resp, err := newHandlerWithK8sResourcesService(svc).GetAgentReleaseBindingK8sResourceLogs(ctx,
				gen.GetAgentReleaseBindingK8sResourceLogsRequestObject{
					NamespaceName:           "test-ns",
					AgentReleaseBindingName: "triage-dev",
					Params:                  gen.GetAgentReleaseBindingK8sResourceLogsParams{PodName: "triage-0"},
				})
			require.NoError(t, err)
			assert.IsType(t, tt.wantTyp, resp)
		})
	}
}
