// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package handlers

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/openchoreo/openchoreo/internal/observer/service"
	servicemocks "github.com/openchoreo/openchoreo/internal/observer/service/mocks"
	"github.com/openchoreo/openchoreo/internal/observer/types"
)

const agentScopeJSON = `{"namespace":"acme","project":"support","agent":"support-triage","environment":"development"}`

func wantSupportTriage() *types.AgentSearchScope {
	return &types.AgentSearchScope{Namespace: "acme", Project: "support", Agent: "support-triage", Environment: "development"}
}

func TestQueryLogs_AgentScope(t *testing.T) {
	t.Parallel()

	svc := servicemocks.NewMockLogsQuerier(t)
	svc.On("QueryLogs", mock.Anything, mock.MatchedBy(func(r *types.LogsQueryRequest) bool {
		return r.SearchScope != nil && r.SearchScope.Component == nil && r.SearchScope.Resource == nil &&
			assert.ObjectsAreEqual(wantSupportTriage(), r.SearchScope.Agent)
	})).Return(&types.LogsQueryResponse{
		Logs: []types.LogEntry{{
			Timestamp: "2026-11-16T10:30:00Z",
			Log:       `level=INFO msg="serving A2A"`,
			Metadata:  &types.LogMetadata{AgentName: "support-triage", AgentUID: "491f89ff-516d-4d52-b2b9-2be1b2fedfd0"},
		}},
		Total: 1,
	}, nil)

	h := &Handler{baseHandler: baseHandler{logger: noopLogger()}, logsService: svc}
	rr := serve(t, h, httptest.NewRequest(http.MethodPost, "/api/v1/logs/query", resourceScopeBody(agentScopeJSON, "")))

	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	assert.Contains(t, rr.Body.String(), `"agentName":"support-triage"`)
	assert.Contains(t, rr.Body.String(), `"agentUid":"491f89ff-516d-4d52-b2b9-2be1b2fedfd0"`)
}

func TestQueryEvents_AgentScope(t *testing.T) {
	t.Parallel()

	svc := servicemocks.NewMockEventsQuerier(t)
	svc.On("QueryEvents", mock.Anything, mock.MatchedBy(func(r *types.EventsQueryRequest) bool {
		return r.SearchScope != nil && assert.ObjectsAreEqual(wantSupportTriage(), r.SearchScope.Agent)
	})).Return(&types.EventsQueryResponse{Events: []types.EventEntry{}}, nil)

	h := &Handler{baseHandler: baseHandler{logger: noopLogger()}, eventsService: svc}
	rr := serve(t, h, httptest.NewRequest(http.MethodPost, "/api/v1/events/query", resourceScopeBody(agentScopeJSON, "")))

	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
}

func TestAgentScope_NotSupportedByAdapter(t *testing.T) {
	t.Parallel()

	notSupported := fmt.Errorf("%w: logs adapter", service.ErrAgentScopeNotSupported)

	t.Run("logs", func(t *testing.T) {
		t.Parallel()
		svc := servicemocks.NewMockLogsQuerier(t)
		svc.On("QueryLogs", mock.Anything, mock.Anything).Return(nil, fmt.Errorf("%w: %w", service.ErrLogsRetrieval, notSupported))
		h := &Handler{baseHandler: baseHandler{logger: noopLogger()}, logsService: svc}
		rr := serve(t, h, httptest.NewRequest(http.MethodPost, "/api/v1/logs/query", resourceScopeBody(agentScopeJSON, "")))
		require.Equal(t, http.StatusNotImplemented, rr.Code)
		assert.Contains(t, rr.Body.String(), types.ErrorCodeV1LogsAgentScopeNotSupported)
		assert.Contains(t, rr.Body.String(), "does not support agent scopes")
	})

	t.Run("events", func(t *testing.T) {
		t.Parallel()
		svc := servicemocks.NewMockEventsQuerier(t)
		svc.On("QueryEvents", mock.Anything, mock.Anything).Return(nil, fmt.Errorf("%w: %w", service.ErrEventsRetrieval, notSupported))
		h := &Handler{baseHandler: baseHandler{logger: noopLogger()}, eventsService: svc}
		rr := serve(t, h, httptest.NewRequest(http.MethodPost, "/api/v1/events/query", resourceScopeBody(agentScopeJSON, "")))
		require.Equal(t, http.StatusNotImplemented, rr.Code)
		assert.Contains(t, rr.Body.String(), types.ErrorCodeV1EventsAgentScopeNotSupported)
	})
}

func TestAgentScope_InvalidRequests(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		path    string
		scope   string
		wantMsg string
	}{
		{
			name:  "logs scope mixes agent and component",
			path:  "/api/v1/logs/query",
			scope: `{"namespace":"acme","project":"support","agent":"support-triage","component":"api","environment":"development"}`,
		},
		{
			name:  "events scope mixes agent and workflowRunName",
			path:  "/api/v1/events/query",
			scope: `{"namespace":"acme","agent":"support-triage","workflowRunName":"run-1"}`,
		},
		{
			name:  "logs scope mixes agent and resource",
			path:  "/api/v1/logs/query",
			scope: `{"namespace":"acme","project":"support","agent":"support-triage","resource":"orders-db","environment":"development"}`,
		},
		{
			name:    "logs scope without environment",
			path:    "/api/v1/logs/query",
			scope:   `{"namespace":"acme","project":"support","agent":"support-triage"}`,
			wantMsg: "searchScope.environment is required",
		},
		{
			name:    "events scope without project",
			path:    "/api/v1/events/query",
			scope:   `{"namespace":"acme","agent":"support-triage","environment":"development"}`,
			wantMsg: "searchScope.project is required",
		},
		{
			name:    "logs scope with a blank agent",
			path:    "/api/v1/logs/query",
			scope:   `{"namespace":"acme","project":"support","agent":"  ","environment":"development"}`,
			wantMsg: "searchScope.agent is required",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// The mocks carry no expectations, so a request that reaches a service fails the test.
			h := &Handler{
				baseHandler:   baseHandler{logger: noopLogger()},
				logsService:   servicemocks.NewMockLogsQuerier(t),
				eventsService: servicemocks.NewMockEventsQuerier(t),
			}
			rr := serve(t, h, httptest.NewRequest(http.MethodPost, tc.path, resourceScopeBody(tc.scope, "")))
			require.Equal(t, http.StatusBadRequest, rr.Code, rr.Body.String())
			if tc.wantMsg != "" {
				assert.Contains(t, rr.Body.String(), tc.wantMsg)
			}
		})
	}
}

func TestQueryTraces_AgentScope(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, 12, 15, 9, 30, 0, 0, time.UTC)
	end := start.Add(3 * time.Second)
	svc := servicemocks.NewMockTracesQuerier(t)
	svc.On("QueryTraces", mock.Anything, mock.MatchedBy(func(r *types.TracesQueryRequest) bool {
		return assert.ObjectsAreEqual(wantSupportTriage(), r.Agent) && r.ConversationID == "ctx-1" &&
			r.HasErrors != nil && *r.HasErrors
	})).Return(&types.TracesQueryResponse{
		Traces: []types.TraceInfo{{
			TraceID:    "4bf92f3577b34da6a3ce929d0e0e4736",
			TraceName:  "invoke_agent support_triage",
			SpanCount:  12,
			StartTime:  &start,
			EndTime:    &end,
			DurationNs: int64(3 * time.Second),
			Agent: &types.AgentTraceActivity{
				EntrySpanID:    "00f067aa0ba902b7",
				EntrySpanName:  "invoke_agent support_triage",
				Models:         []string{"nvidia/nemotron-3-ultra-550b-a55b:free"},
				InputTokens:    1200,
				OutputTokens:   300,
				ToolCalls:      2,
				ConversationID: "ctx-1",
			},
		}},
		Total: 1,
	}, nil)

	h := &Handler{baseHandler: baseHandler{logger: noopLogger()}, tracesService: svc}
	rr := serve(t, h, httptest.NewRequest(http.MethodPost, "/api/v1alpha1/traces/query",
		resourceScopeBody(agentScopeJSON, `,"hasErrors":true,"conversationId":"ctx-1"`)))

	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	body := rr.Body.String()
	assert.Contains(t, body, `"traceName":"invoke_agent support_triage"`)
	assert.Contains(t, body, `"entrySpanName":"invoke_agent support_triage"`)
	assert.Contains(t, body, `"models":["nvidia/nemotron-3-ultra-550b-a55b:free"]`)
	assert.Contains(t, body, `"inputTokens":1200`)
	assert.Contains(t, body, `"outputTokens":300`)
	assert.Contains(t, body, `"toolCalls":2`)
	assert.Contains(t, body, `"conversationId":"ctx-1"`)
}

func TestQueryTraces_AgentScopeNotSupported(t *testing.T) {
	t.Parallel()

	svc := servicemocks.NewMockTracesQuerier(t)
	svc.On("QueryTraces", mock.Anything, mock.Anything).
		Return(nil, fmt.Errorf("%w: tracing adapter", service.ErrAgentScopeNotSupported))
	h := &Handler{baseHandler: baseHandler{logger: noopLogger()}, tracesService: svc}
	rr := serve(t, h, httptest.NewRequest(http.MethodPost, "/api/v1alpha1/traces/query", resourceScopeBody(agentScopeJSON, "")))

	require.Equal(t, http.StatusNotImplemented, rr.Code)
	assert.Contains(t, rr.Body.String(), types.ErrorCodeV1TracesAgentScopeNotSupported)
	assert.Contains(t, rr.Body.String(), "does not support agent scopes")
}

func TestQuerySpansForTrace_RejectsAgentScope(t *testing.T) {
	t.Parallel()

	// No expectations: the service must not be called.
	h := &Handler{baseHandler: baseHandler{logger: noopLogger()}, tracesService: servicemocks.NewMockTracesQuerier(t)}
	rr := serve(t, h, httptest.NewRequest(http.MethodPost,
		"/api/v1alpha1/traces/4bf92f3577b34da6a3ce929d0e0e4736/spans/query", resourceScopeBody(agentScopeJSON, "")))

	require.Equal(t, http.StatusBadRequest, rr.Code)
	assert.Contains(t, rr.Body.String(), "project scope")
}
