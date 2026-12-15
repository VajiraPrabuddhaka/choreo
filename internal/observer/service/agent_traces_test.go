// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	authzcore "github.com/openchoreo/openchoreo/internal/authz/core"
	coremocks "github.com/openchoreo/openchoreo/internal/authz/core/mocks"
	"github.com/openchoreo/openchoreo/internal/observer/config"
	"github.com/openchoreo/openchoreo/internal/observer/service/mocks"
	"github.com/openchoreo/openchoreo/internal/observer/types"
	"github.com/openchoreo/openchoreo/pkg/observability"
)

const sampleTraceID = "4bf92f3577b34da6a3ce929d0e0e4736"

// fakeAgentTracingAdapter adds the optional agent trace list to fakeTracingAdapter.
type fakeAgentTracingAdapter struct {
	fakeTracingAdapter
	agentResult *observability.AgentTracesResult
	agentErr    error
	agentParams *observability.AgentTracesParams
}

func (f *fakeAgentTracingAdapter) GetAgentTraces(_ context.Context,
	params observability.AgentTracesParams,
) (*observability.AgentTracesResult, error) {
	f.agentParams = &params
	return f.agentResult, f.agentErr
}

func newAgentTracesService(t *testing.T, adapter observability.TracingAdapter) *TracesService {
	t.Helper()
	svc, err := NewTracesService(adapter, newAgentScopeResolver(t), &config.Config{}, testLogger())
	require.NoError(t, err)
	return svc
}

func agentTracesRequest() *types.TracesQueryRequest {
	hasErrors := true
	return &types.TracesQueryRequest{
		StartTime:      time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC),
		EndTime:        time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC),
		Limit:          20,
		SortOrder:      "desc",
		Agent:          supportTriageScope(),
		HasErrors:      &hasErrors,
		ConversationID: "ctx-1",
		MinDurationNs:  1_000_000,
	}
}

func TestTracesService_AgentScope(t *testing.T) {
	start := time.Date(2026, 12, 15, 9, 30, 0, 0, time.UTC)
	adapter := &fakeAgentTracingAdapter{agentResult: &observability.AgentTracesResult{
		Traces: []observability.AgentTrace{{
			TraceID:        sampleTraceID,
			EntrySpanID:    "00f067aa0ba902b7",
			EntrySpanName:  "invoke_agent support_triage",
			EntrySpanKind:  "Internal",
			StartTime:      start,
			EndTime:        start.Add(3 * time.Second),
			DurationNs:     int64(3 * time.Second),
			SpanCount:      12,
			HasErrors:      true,
			Models:         []string{"nvidia/nemotron-3-ultra-550b-a55b:free"},
			InputTokens:    1200,
			OutputTokens:   300,
			ToolCalls:      2,
			ConversationID: "ctx-1",
		}},
		TotalCount: 1,
		Took:       7,
	}}
	req := agentTracesRequest()

	resp, err := newAgentTracesService(t, adapter).QueryTraces(context.Background(), req)
	require.NoError(t, err)

	require.NotNil(t, adapter.agentParams)
	assert.Equal(t, observability.AgentTracesParams{
		StartTime:      req.StartTime,
		EndTime:        req.EndTime,
		Namespace:      "acme",
		ProjectID:      sampleProjectUID,
		AgentID:        sampleAgentUID,
		EnvironmentID:  sampleEnvironmentUID,
		Limit:          20,
		SortOrder:      "desc",
		HasErrors:      req.HasErrors,
		ConversationID: "ctx-1",
		MinDurationNs:  1_000_000,
	}, *adapter.agentParams)
	assert.False(t, adapter.tracesCalled, "an agent scope never runs the component query")

	require.Len(t, resp.Traces, 1)
	trace := resp.Traces[0]
	assert.Equal(t, sampleTraceID, trace.TraceID)
	assert.Equal(t, "invoke_agent support_triage", trace.TraceName, "the agent's earliest span names the row")
	assert.Empty(t, trace.RootSpanID, "an agent row has no root span")
	assert.Empty(t, trace.RootSpanName)
	assert.Equal(t, 12, trace.SpanCount)
	assert.Equal(t, start, *trace.StartTime)
	assert.Equal(t, int64(3*time.Second), trace.DurationNs)
	assert.True(t, trace.HasErrors)
	assert.Equal(t, &types.AgentTraceActivity{
		EntrySpanID:    "00f067aa0ba902b7",
		EntrySpanName:  "invoke_agent support_triage",
		EntrySpanKind:  "Internal",
		Models:         []string{"nvidia/nemotron-3-ultra-550b-a55b:free"},
		InputTokens:    1200,
		OutputTokens:   300,
		ToolCalls:      2,
		ConversationID: "ctx-1",
	}, trace.Agent)
	assert.Equal(t, 1, resp.Total)
	assert.Equal(t, 7, resp.TookMs)
}

func TestTracesService_AgentScopeErrors(t *testing.T) {
	t.Run("an adapter without the agent list", func(t *testing.T) {
		_, err := newAgentTracesService(t, &fakeTracingAdapter{}).QueryTraces(context.Background(), agentTracesRequest())
		require.ErrorIs(t, err, ErrAgentScopeNotSupported)
	})

	t.Run("an adapter that declines", func(t *testing.T) {
		adapter := &fakeAgentTracingAdapter{agentErr: fmt.Errorf("%w: tracing adapter", ErrAgentScopeNotSupported)}
		_, err := newAgentTracesService(t, adapter).QueryTraces(context.Background(), agentTracesRequest())
		require.ErrorIs(t, err, ErrAgentScopeNotSupported)
		assert.NotErrorIs(t, err, ErrTracesRetrieval, "a declined scope is not a failed query")
	})

	t.Run("a failing adapter", func(t *testing.T) {
		adapter := &fakeAgentTracingAdapter{agentErr: errors.New("connection refused")}
		_, err := newAgentTracesService(t, adapter).QueryTraces(context.Background(), agentTracesRequest())
		require.ErrorIs(t, err, ErrTracesRetrieval)
	})

	t.Run("an agent that the project does not own", func(t *testing.T) {
		adapter := &fakeAgentTracingAdapter{}
		req := agentTracesRequest()
		req.Agent.Project = otherProject
		_, err := newAgentTracesService(t, adapter).QueryTraces(context.Background(), req)
		requireAgentNotFound(t, err)
		assert.ErrorIs(t, err, ErrTracesResolveSearchScope)
		assert.Nil(t, adapter.agentParams, "nothing is queried for an agent of another project")
	})
}

func TestTracesAuthz_QueryTraces_AgentScope(t *testing.T) {
	inner := mocks.NewMockTracesQuerier(t)
	inner.EXPECT().QueryTraces(mock.Anything, mock.Anything).Return(&types.TracesQueryResponse{}, nil)

	pdp := coremocks.NewMockPDP(t)
	var got *authzcore.EvaluateRequest
	pdp.EXPECT().Evaluate(mock.Anything, mock.Anything).
		Run(func(_ context.Context, req *authzcore.EvaluateRequest) { got = req }).
		Return(&authzcore.Decision{Decision: true}, nil)

	_, err := NewTracesServiceWithAuthz(inner, pdp, testLogger()).QueryTraces(authedCtx(), agentTracesRequest())
	require.NoError(t, err)

	require.NotNil(t, got)
	assert.Equal(t, "traces:view", got.Action)
	assert.Equal(t, "agent", got.Resource.Type)
	assert.Equal(t, "support-triage", got.Resource.ID)
	assert.Equal(t, authzcore.ResourceHierarchy{Namespace: "acme", Project: "support"}, got.Resource.Hierarchy,
		"an agent is authorized in its project")
	assert.Equal(t, "acme/development", got.Context.Resource.Environment)
}

const sampleAgentTracesResponse = `{
  "traces": [
    {
      "traceId": "4bf92f3577b34da6a3ce929d0e0e4736",
      "entrySpanId": "00f067aa0ba902b7",
      "entrySpanName": "invoke_agent support_triage",
      "entrySpanKind": "Server",
      "startTime": "2026-12-15T09:30:00.25Z",
      "endTime": "2026-12-15T09:30:03.25Z",
      "durationNs": 3000000000,
      "spanCount": 12,
      "hasErrors": false,
      "models": ["nvidia/nemotron-3-ultra-550b-a55b:free"],
      "inputTokens": 1200,
      "outputTokens": 300,
      "toolCalls": 2,
      "conversationId": "ctx-1"
    }
  ],
  "total": 1,
  "tookMs": 7
}`

func TestTracingAdapter_GetAgentTraces(t *testing.T) {
	var gotBody map[string]any
	server := newResourceAdapterServer(t, "/api/v1alpha1/agents/traces/query", http.StatusOK,
		sampleAgentTracesResponse, &gotBody)
	adapter, err := NewTracingAdapter(TracingAdapterConfig{BaseURL: server.URL})
	require.NoError(t, err)

	hasErrors := false
	result, err := adapter.GetAgentTraces(context.Background(), observability.AgentTracesParams{
		StartTime:      time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC),
		EndTime:        time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC),
		Namespace:      "acme",
		ProjectID:      sampleProjectUID,
		AgentID:        sampleAgentUID,
		EnvironmentID:  sampleEnvironmentUID,
		Limit:          20,
		SortOrder:      "asc",
		HasErrors:      &hasErrors,
		ConversationID: "ctx-1",
		MinDurationNs:  5,
	})
	require.NoError(t, err)

	assert.Equal(t, map[string]any{
		"namespace":      "acme",
		"projectUid":     sampleProjectUID,
		"agentUid":       sampleAgentUID,
		"environmentUid": sampleEnvironmentUID,
	}, gotBody["searchScope"])
	assert.Equal(t, false, gotBody["hasErrors"], "an explicit false is sent")
	assert.Equal(t, "ctx-1", gotBody["conversationId"])
	assert.EqualValues(t, 5, gotBody["minDurationNs"])
	assert.EqualValues(t, 20, gotBody["limit"])
	assert.Equal(t, "asc", gotBody["sortOrder"])

	start := time.Date(2026, 12, 15, 9, 30, 0, 250_000_000, time.UTC)
	assert.Equal(t, &observability.AgentTracesResult{
		Traces: []observability.AgentTrace{{
			TraceID:        sampleTraceID,
			EntrySpanID:    "00f067aa0ba902b7",
			EntrySpanName:  "invoke_agent support_triage",
			EntrySpanKind:  "Server",
			StartTime:      start,
			EndTime:        start.Add(3 * time.Second),
			DurationNs:     int64(3 * time.Second),
			SpanCount:      12,
			Models:         []string{"nvidia/nemotron-3-ultra-550b-a55b:free"},
			InputTokens:    1200,
			OutputTokens:   300,
			ToolCalls:      2,
			ConversationID: "ctx-1",
		}},
		TotalCount: 1,
		Took:       7,
	}, result)
}

func TestTracingAdapter_GetAgentTraces_LeavesOutUnsetFilters(t *testing.T) {
	var gotBody map[string]any
	server := newResourceAdapterServer(t, "/api/v1alpha1/agents/traces/query", http.StatusOK,
		`{"traces":[],"total":0,"tookMs":1}`, &gotBody)
	adapter, err := NewTracingAdapter(TracingAdapterConfig{BaseURL: server.URL})
	require.NoError(t, err)

	result, err := adapter.GetAgentTraces(context.Background(), observability.AgentTracesParams{
		Namespace: "acme", ProjectID: sampleProjectUID, AgentID: sampleAgentUID, EnvironmentID: sampleEnvironmentUID,
	})
	require.NoError(t, err)
	assert.Empty(t, result.Traces)
	for _, key := range []string{"hasErrors", "conversationId", "minDurationNs", "limit", "sortOrder"} {
		assert.NotContains(t, gotBody, key)
	}
}

func TestTracingAdapter_AgentScopeNotSupported(t *testing.T) {
	for _, tc := range []struct {
		name   string
		path   string
		status int
	}{
		// An adapter that predates agent scopes has no agent endpoint.
		{name: "no endpoint", path: "/api/v1alpha1/traces/query", status: http.StatusOK},
		{name: "declined", path: "/api/v1alpha1/agents/traces/query", status: http.StatusNotImplemented},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := newResourceAdapterServer(t, tc.path, tc.status, `{}`, nil)
			adapter, err := NewTracingAdapter(TracingAdapterConfig{BaseURL: server.URL})
			require.NoError(t, err)

			_, err = adapter.GetAgentTraces(context.Background(), observability.AgentTracesParams{AgentID: sampleAgentUID})
			require.ErrorIs(t, err, ErrAgentScopeNotSupported)
		})
	}
}
