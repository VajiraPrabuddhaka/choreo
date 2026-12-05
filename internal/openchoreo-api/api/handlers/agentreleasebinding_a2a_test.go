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

	"github.com/openchoreo/openchoreo/internal/openchoreo-api/api/gen"
	svcpkg "github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
	agenta2asvc "github.com/openchoreo/openchoreo/internal/openchoreo-api/services/agenta2a"
	agenta2amocks "github.com/openchoreo/openchoreo/internal/openchoreo-api/services/agenta2a/mocks"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/handlerservices"
)

func newHandlerWithAgentA2AService(svc agenta2asvc.Service) *Handler {
	return &Handler{
		services: &handlerservices.Services{AgentA2AService: svc},
		logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

func TestGetAgentReleaseBindingAgentCardHandler(t *testing.T) {
	ctx := testContext()

	t.Run("returns the card", func(t *testing.T) {
		svc := agenta2amocks.NewMockService(t)
		svc.EXPECT().GetAgentCard(mock.Anything, "test-ns", "triage-dev").Return(map[string]any{"name": "triage"}, nil)

		resp, err := newHandlerWithAgentA2AService(svc).GetAgentReleaseBindingAgentCard(ctx,
			gen.GetAgentReleaseBindingAgentCardRequestObject{NamespaceName: "test-ns", AgentReleaseBindingName: "triage-dev"})
		require.NoError(t, err)
		typed, ok := resp.(gen.GetAgentReleaseBindingAgentCard200JSONResponse)
		require.True(t, ok, "expected 200 response, got %T", resp)
		assert.Equal(t, "triage", typed["name"])
	})

	tests := []struct {
		name    string
		svcErr  error
		wantTyp any
	}{
		{"forbidden -> 403", svcpkg.ErrForbidden, gen.GetAgentReleaseBindingAgentCard403JSONResponse{}},
		{"binding not found -> 404", agenta2asvc.ErrAgentReleaseBindingNotFound, gen.GetAgentReleaseBindingAgentCard404JSONResponse{}},
		{"no A2A endpoint -> 404", agenta2asvc.ErrA2AEndpointNotFound, gen.GetAgentReleaseBindingAgentCard404JSONResponse{}},
		{"environment not found -> 404", agenta2asvc.ErrEnvironmentNotFound, gen.GetAgentReleaseBindingAgentCard404JSONResponse{}},
		{"unreachable agent -> 502", &agenta2asvc.UpstreamError{Message: "the agent could not be reached"}, gen.GetAgentReleaseBindingAgentCard502JSONResponse{}},
		{"other error -> 500", errors.New("boom"), gen.GetAgentReleaseBindingAgentCard500JSONResponse{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := agenta2amocks.NewMockService(t)
			svc.EXPECT().GetAgentCard(mock.Anything, mock.Anything, mock.Anything).Return(nil, tt.svcErr)

			resp, err := newHandlerWithAgentA2AService(svc).GetAgentReleaseBindingAgentCard(ctx,
				gen.GetAgentReleaseBindingAgentCardRequestObject{NamespaceName: "test-ns", AgentReleaseBindingName: "triage-dev"})
			require.NoError(t, err)
			assert.IsType(t, tt.wantTyp, resp)
		})
	}

	t.Run("a 502 carries the message of the upstream error", func(t *testing.T) {
		svc := agenta2amocks.NewMockService(t)
		svc.EXPECT().GetAgentCard(mock.Anything, mock.Anything, mock.Anything).
			Return(nil, &agenta2asvc.UpstreamError{Message: "the agent card could not be read: HTTP 503", Err: errors.New("internal detail")})

		resp, err := newHandlerWithAgentA2AService(svc).GetAgentReleaseBindingAgentCard(ctx,
			gen.GetAgentReleaseBindingAgentCardRequestObject{NamespaceName: "test-ns", AgentReleaseBindingName: "triage-dev"})
		require.NoError(t, err)
		typed, ok := resp.(gen.GetAgentReleaseBindingAgentCard502JSONResponse)
		require.True(t, ok, "expected 502 response, got %T", resp)
		assert.Equal(t, gen.BADGATEWAY, typed.Code)
		assert.Equal(t, "the agent card could not be read: HTTP 503", typed.Error)
	})
}

func TestInvokeAgentReleaseBindingHandler(t *testing.T) {
	ctx := testContext()
	body := gen.A2AJSONRPCRequest{"jsonrpc": "2.0", "id": "1", "method": "GetTask", "params": map[string]any{"id": "t-1"}}

	t.Run("returns the JSON-RPC response", func(t *testing.T) {
		svc := agenta2amocks.NewMockService(t)
		svc.EXPECT().Invoke(mock.Anything, "test-ns", "triage-dev", map[string]any(body)).
			Return(map[string]any{"jsonrpc": "2.0", "id": "1", "result": map[string]any{"id": "t-1"}}, nil)

		resp, err := newHandlerWithAgentA2AService(svc).InvokeAgentReleaseBinding(ctx, gen.InvokeAgentReleaseBindingRequestObject{
			NamespaceName: "test-ns", AgentReleaseBindingName: "triage-dev", Body: &body,
		})
		require.NoError(t, err)
		typed, ok := resp.(gen.InvokeAgentReleaseBinding200JSONResponse)
		require.True(t, ok, "expected 200 response, got %T", resp)
		assert.Equal(t, map[string]any{"id": "t-1"}, typed["result"])
	})

	t.Run("no body -> 400", func(t *testing.T) {
		resp, err := newHandlerWithAgentA2AService(agenta2amocks.NewMockService(t)).InvokeAgentReleaseBinding(ctx,
			gen.InvokeAgentReleaseBindingRequestObject{NamespaceName: "test-ns", AgentReleaseBindingName: "triage-dev"})
		require.NoError(t, err)
		assert.IsType(t, gen.InvokeAgentReleaseBinding400JSONResponse{}, resp)
	})

	tests := []struct {
		name    string
		svcErr  error
		wantTyp any
	}{
		{"forbidden -> 403", svcpkg.ErrForbidden, gen.InvokeAgentReleaseBinding403JSONResponse{}},
		{"method not allowed -> 400", &svcpkg.ValidationError{Msg: "method is not allowed"}, gen.InvokeAgentReleaseBinding400JSONResponse{}},
		{"binding not found -> 404", agenta2asvc.ErrAgentReleaseBindingNotFound, gen.InvokeAgentReleaseBinding404JSONResponse{}},
		{"no A2A endpoint -> 404", agenta2asvc.ErrA2AEndpointNotFound, gen.InvokeAgentReleaseBinding404JSONResponse{}},
		{"unreachable agent -> 502", &agenta2asvc.UpstreamError{Message: "the agent could not be reached"}, gen.InvokeAgentReleaseBinding502JSONResponse{}},
		{"other error -> 500", errors.New("boom"), gen.InvokeAgentReleaseBinding500JSONResponse{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := agenta2amocks.NewMockService(t)
			svc.EXPECT().Invoke(mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil, tt.svcErr)

			resp, err := newHandlerWithAgentA2AService(svc).InvokeAgentReleaseBinding(ctx, gen.InvokeAgentReleaseBindingRequestObject{
				NamespaceName: "test-ns", AgentReleaseBindingName: "triage-dev", Body: &body,
			})
			require.NoError(t, err)
			assert.IsType(t, tt.wantTyp, resp)
		})
	}
}
