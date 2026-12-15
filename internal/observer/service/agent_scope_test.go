// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/openchoreo/openchoreo/internal/observer/config"
	"github.com/openchoreo/openchoreo/internal/observer/types"
	"github.com/openchoreo/openchoreo/pkg/observability"
)

const sampleAgentUID = "491f89ff-516d-4d52-b2b9-2be1b2fedfd0"

// newAgentScopeResolver resolves the projects support and payments, the Agent support-triage that
// support owns, and the environment development, in the namespace acme. Anything else is not
// found.
func newAgentScopeResolver(t *testing.T) *ResourceUIDResolver {
	t.Helper()
	tokens := newAlwaysOKTokenServer(t)
	t.Cleanup(tokens.Close)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/namespaces/acme/projects/support":
			_, _ = fmt.Fprintf(w, `{"metadata":{"uid":%q}}`, sampleProjectUID)
		case "/api/v1/namespaces/acme/projects/" + otherProject:
			_, _ = fmt.Fprintf(w, `{"metadata":{"uid":%q}}`, otherProjectUID)
		case "/api/v1/namespaces/acme/agents/support-triage":
			_, _ = fmt.Fprintf(w, `{"metadata":{"uid":%q},"spec":{"owner":{"projectName":"support"}}}`, sampleAgentUID)
		case "/api/v1/namespaces/acme/environments/development":
			_, _ = fmt.Fprintf(w, `{"metadata":{"uid":%q}}`, sampleEnvironmentUID)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(api.Close)
	return newTestResolver(t, api, tokens, nil)
}

func supportTriageScope() *types.AgentSearchScope {
	return &types.AgentSearchScope{
		Namespace:   "acme",
		Project:     "support",
		Agent:       "support-triage",
		Environment: "development",
	}
}

// requireAgentNotFound asserts that the Agent, not its project, was not found.
func requireAgentNotFound(t *testing.T, err error) {
	t.Helper()
	var notFound *NotFoundError
	require.ErrorAs(t, err, &notFound)
	assert.Equal(t, "agent", notFound.Kind)
}

func TestResolveAgentScope(t *testing.T) {
	resolver := newAgentScopeResolver(t)

	got, err := resolveAgentScope(context.Background(), resolver, supportTriageScope())
	require.NoError(t, err)
	assert.Equal(t, &resolvedAgentScope{
		NamespaceName:  "acme",
		ProjectUID:     sampleProjectUID,
		AgentUID:       sampleAgentUID,
		EnvironmentUID: sampleEnvironmentUID,
	}, got)

	t.Run("agent of another project", func(t *testing.T) {
		scope := supportTriageScope()
		scope.Project = otherProject
		_, err := resolveAgentScope(context.Background(), resolver, scope)
		require.ErrorIs(t, err, ErrResourceNotFound)
		requireAgentNotFound(t, err)
	})

	t.Run("agent that does not exist", func(t *testing.T) {
		scope := supportTriageScope()
		scope.Agent = "billing-agent"
		_, err := resolveAgentScope(context.Background(), resolver, scope)
		var notFound *NotFoundError
		require.ErrorAs(t, err, &notFound)
		assert.Equal(t, `agent "billing-agent" not found`, notFound.Error())
	})

	t.Run("scope without an environment", func(t *testing.T) {
		// An empty UID would widen the adapter query beyond the Agent's environment.
		scope := supportTriageScope()
		scope.Environment = ""
		_, err := resolveAgentScope(context.Background(), resolver, scope)
		require.Error(t, err)
	})

	t.Run("no resolver", func(t *testing.T) {
		_, err := resolveAgentScope(context.Background(), nil, supportTriageScope())
		require.Error(t, err)
	})
}

// fakeAgentLogsAdapter is a logs adapter that can also query the logs of an Agent.
type fakeAgentLogsAdapter struct {
	fakeLogsAdapter
	agentResult *observability.AgentLogsResult
	agentErr    error
	lastAgent   observability.AgentLogsParams
}

func (f *fakeAgentLogsAdapter) GetAgentLogs(_ context.Context,
	params observability.AgentLogsParams,
) (*observability.AgentLogsResult, error) {
	f.lastAgent = params
	return f.agentResult, f.agentErr
}

func newAgentLogsService(t *testing.T, adapter observability.LogsAdapter) *LogsService {
	t.Helper()
	svc, err := NewLogsService(adapter, newAgentScopeResolver(t), &config.Config{}, discardLogger())
	require.NoError(t, err)
	return svc
}

func agentLogsRequest() *types.LogsQueryRequest {
	return &types.LogsQueryRequest{
		SearchScope:  &types.SearchScope{Agent: supportTriageScope()},
		StartTime:    "2026-11-16T10:00:00Z",
		EndTime:      "2026-11-16T11:00:00Z",
		SearchPhrase: "tool call",
		LogLevels:    []string{"WARN"},
		Limit:        50,
		SortOrder:    "asc",
	}
}

func TestLogsService_AgentScope(t *testing.T) {
	ts := time.Date(2026, 11, 16, 10, 30, 0, 0, time.UTC)
	adapter := &fakeAgentLogsAdapter{agentResult: &observability.AgentLogsResult{
		Logs: []observability.LogEntry{{
			Timestamp:     ts,
			Log:           `level=WARN msg="tool call failed"`,
			LogLevel:      "WARN",
			AgentID:       sampleAgentUID,
			AgentName:     "support-triage",
			ProjectID:     sampleProjectUID,
			ProjectName:   "support",
			EnvironmentID: sampleEnvironmentUID,
			NamespaceName: "acme",
			PodName:       "support-triage-development-f7981e9d-tsrjf",
			ContainerName: "main",
		}},
		TotalCount: 1,
		Took:       5,
	}}

	resp, err := newAgentLogsService(t, adapter).QueryLogs(context.Background(), agentLogsRequest())
	require.NoError(t, err)

	assert.False(t, adapter.componentCalled, "an agent scope must not run a component query")
	assert.Equal(t, observability.AgentLogsParams{
		AgentID:       sampleAgentUID,
		EnvironmentID: sampleEnvironmentUID,
		ProjectID:     sampleProjectUID,
		Namespace:     "acme",
		StartTime:     time.Date(2026, 11, 16, 10, 0, 0, 0, time.UTC),
		EndTime:       time.Date(2026, 11, 16, 11, 0, 0, 0, time.UTC),
		SearchPhrase:  "tool call",
		LogLevels:     []string{"WARN"},
		Limit:         50,
		SortOrder:     "asc",
	}, adapter.lastAgent)

	require.Len(t, resp.Logs, 1)
	assert.Equal(t, 1, resp.Total)
	assert.Equal(t, 5, resp.TookMs)
	entry := resp.Logs[0]
	assert.Equal(t, "WARN", entry.Level)
	require.NotNil(t, entry.Metadata)
	assert.Equal(t, "support-triage", entry.Metadata.AgentName)
	assert.Equal(t, sampleAgentUID, entry.Metadata.AgentUID)
	assert.Equal(t, "support", entry.Metadata.ProjectName)
	assert.Equal(t, "support-triage-development-f7981e9d-tsrjf", entry.Metadata.PodName)
	assert.Empty(t, entry.Metadata.ComponentUID)
	assert.Empty(t, entry.Metadata.ResourceUID)
}

func TestLogsService_AgentScopeErrors(t *testing.T) {
	t.Run("adapter without agent support", func(t *testing.T) {
		adapter := &fakeLogsAdapter{}
		_, err := newAgentLogsService(t, adapter).QueryLogs(context.Background(), agentLogsRequest())
		require.ErrorIs(t, err, ErrAgentScopeNotSupported)
		assert.False(t, adapter.componentCalled)
	})

	t.Run("adapter declines the agent scope", func(t *testing.T) {
		adapter := &fakeAgentLogsAdapter{agentErr: fmt.Errorf("%w: logs adapter", ErrAgentScopeNotSupported)}
		_, err := newAgentLogsService(t, adapter).QueryLogs(context.Background(), agentLogsRequest())
		require.ErrorIs(t, err, ErrAgentScopeNotSupported)
	})

	t.Run("agent of another project", func(t *testing.T) {
		adapter := &fakeAgentLogsAdapter{}
		req := agentLogsRequest()
		req.SearchScope.Agent.Project = otherProject
		_, err := newAgentLogsService(t, adapter).QueryLogs(context.Background(), req)
		require.ErrorIs(t, err, ErrResourceNotFound)
		require.ErrorIs(t, err, ErrLogsResolveSearchScope)
		requireAgentNotFound(t, err)
		assert.Empty(t, adapter.lastAgent.AgentID, "the adapter must not be queried")
	})

	t.Run("adapter returns nil", func(t *testing.T) {
		adapter := &fakeAgentLogsAdapter{}
		_, err := newAgentLogsService(t, adapter).QueryLogs(context.Background(), agentLogsRequest())
		require.ErrorIs(t, err, ErrLogsRetrieval)
	})
}

// fakeAgentEventsAdapter is an events adapter that can also query the events of an Agent.
type fakeAgentEventsAdapter struct {
	fakeEventsAdapter
	agentResult *observability.AgentEventsResult
	agentErr    error
	lastAgent   observability.AgentEventsParams
}

func (f *fakeAgentEventsAdapter) GetAgentEvents(_ context.Context,
	params observability.AgentEventsParams,
) (*observability.AgentEventsResult, error) {
	f.lastAgent = params
	return f.agentResult, f.agentErr
}

func newAgentEventsService(t *testing.T, adapter observability.EventsAdapter) *EventsService {
	t.Helper()
	svc, err := NewEventsService(adapter, newAgentScopeResolver(t), &config.Config{}, discardLogger())
	require.NoError(t, err)
	return svc
}

func agentEventsRequest() *types.EventsQueryRequest {
	return &types.EventsQueryRequest{
		SearchScope: &types.SearchScope{Agent: supportTriageScope()},
		StartTime:   "2026-11-16T10:00:00Z",
		EndTime:     "2026-11-16T11:00:00Z",
		Limit:       20,
		SortOrder:   "desc",
	}
}

func TestEventsService_AgentScope(t *testing.T) {
	adapter := &fakeAgentEventsAdapter{agentResult: &observability.AgentEventsResult{
		Events: []observability.EventEntry{{
			Timestamp:  time.Date(2026, 11, 16, 10, 30, 0, 0, time.UTC),
			Message:    "Started container main",
			Type:       "Normal",
			Reason:     "Started",
			AgentID:    sampleAgentUID,
			AgentName:  "support-triage",
			ProjectID:  sampleProjectUID,
			ObjectKind: "Pod",
			ObjectName: "support-triage-development-f7981e9d-tsrjf",
		}},
		TotalCount: 1,
		Took:       3,
	}}

	resp, err := newAgentEventsService(t, adapter).QueryEvents(context.Background(), agentEventsRequest())
	require.NoError(t, err)

	assert.Equal(t, sampleAgentUID, adapter.lastAgent.AgentID)
	assert.Equal(t, sampleEnvironmentUID, adapter.lastAgent.EnvironmentID)
	assert.Equal(t, sampleProjectUID, adapter.lastAgent.ProjectID)
	assert.Equal(t, 20, adapter.lastAgent.Limit)
	assert.Equal(t, "desc", adapter.lastAgent.SortOrder)

	require.Len(t, resp.Events, 1)
	assert.Equal(t, 1, resp.Total)
	meta := resp.Events[0].Metadata
	require.NotNil(t, meta)
	assert.Equal(t, "support-triage", meta.AgentName)
	assert.Equal(t, sampleAgentUID, meta.AgentUID)
	assert.Equal(t, "Pod", meta.ObjectKind)
	assert.Empty(t, meta.ComponentUID)
}

func TestEventsService_AgentScopeNotSupported(t *testing.T) {
	_, err := newAgentEventsService(t, &fakeEventsAdapter{}).QueryEvents(context.Background(), agentEventsRequest())
	require.ErrorIs(t, err, ErrAgentScopeNotSupported)
}

const sampleAgentLogsResponse = `{
  "logs": [
    {
      "timestamp": "2026-11-16T10:30:00.123456Z",
      "log": "level=INFO msg=\"serving A2A\"",
      "level": "INFO",
      "metadata": {
        "agentName": "support-triage",
        "agentUid": "491f89ff-516d-4d52-b2b9-2be1b2fedfd0",
        "projectName": "support",
        "projectUid": "5f3d8a1b-2c4e-4d7f-9a6b-1e2c3d4f5a6b",
        "environmentName": "development",
        "environmentUid": "b2c3d4e5-f6a7-4b8c-9d0e-1f2a3b4c5d6e",
        "namespaceName": "acme",
        "podName": "support-triage-development-f7981e9d-tsrjf",
        "podNamespace": "dp-acme-support-development-1a2b3c4d",
        "containerName": "main"
      }
    }
  ],
  "total": 1,
  "tookMs": 4
}`

func TestLogsAdapter_GetAgentLogs(t *testing.T) {
	var gotBody map[string]any
	server := newResourceAdapterServer(t, "/api/v1alpha1/agents/logs/query", http.StatusOK,
		sampleAgentLogsResponse, &gotBody)
	adapter, err := NewLogsAdapter(LogsAdapterConfig{BaseURL: server.URL})
	require.NoError(t, err)

	result, err := adapter.GetAgentLogs(context.Background(), observability.AgentLogsParams{
		AgentID:       sampleAgentUID,
		EnvironmentID: sampleEnvironmentUID,
		ProjectID:     sampleProjectUID,
		Namespace:     "acme",
		StartTime:     time.Date(2026, 11, 16, 10, 0, 0, 0, time.UTC),
		EndTime:       time.Date(2026, 11, 16, 11, 0, 0, 0, time.UTC),
		SearchPhrase:  "A2A",
		Limit:         50,
		SortOrder:     "asc",
	})
	require.NoError(t, err)

	assert.Equal(t, map[string]any{
		"namespace":      "acme",
		"projectUid":     sampleProjectUID,
		"agentUid":       sampleAgentUID,
		"environmentUid": sampleEnvironmentUID,
	}, gotBody["searchScope"])
	assert.Equal(t, "A2A", gotBody["searchPhrase"])
	assert.EqualValues(t, 50, gotBody["limit"])
	assert.Equal(t, "asc", gotBody["sortOrder"])
	assert.NotContains(t, gotBody, "logLevels", "no log levels are sent when none are asked for")

	require.Len(t, result.Logs, 1)
	assert.Equal(t, 1, result.TotalCount)
	assert.Equal(t, 4, result.Took)
	entry := result.Logs[0]
	assert.Equal(t, "support-triage", entry.AgentName)
	assert.Equal(t, sampleAgentUID, entry.AgentID)
	assert.Equal(t, sampleProjectUID, entry.ProjectID)
	assert.Equal(t, "main", entry.ContainerName)
	assert.Equal(t, 123456000, entry.Timestamp.Nanosecond())
}

func TestLogsAdapter_GetAgentEvents(t *testing.T) {
	const body = `{"events":[{"timestamp":"2026-11-16T10:30:00Z","message":"Started container main","type":"Normal",` +
		`"reason":"Started","metadata":{"agentName":"support-triage","agentUid":"491f89ff-516d-4d52-b2b9-2be1b2fedfd0",` +
		`"objectKind":"Pod","objectName":"support-triage-development-f7981e9d-tsrjf"}}],"total":1,"tookMs":2}`
	var gotBody map[string]any
	server := newResourceAdapterServer(t, "/api/v1alpha1/agents/events/query", http.StatusOK, body, &gotBody)
	adapter, err := NewLogsAdapter(LogsAdapterConfig{BaseURL: server.URL})
	require.NoError(t, err)

	result, err := adapter.GetAgentEvents(context.Background(), observability.AgentEventsParams{
		AgentID:       sampleAgentUID,
		EnvironmentID: sampleEnvironmentUID,
		ProjectID:     sampleProjectUID,
		Namespace:     "acme",
		StartTime:     time.Date(2026, 11, 16, 10, 0, 0, 0, time.UTC),
		EndTime:       time.Date(2026, 11, 16, 11, 0, 0, 0, time.UTC),
		Limit:         10,
		SortOrder:     "desc",
	})
	require.NoError(t, err)

	assert.Equal(t, map[string]any{
		"namespace":      "acme",
		"projectUid":     sampleProjectUID,
		"agentUid":       sampleAgentUID,
		"environmentUid": sampleEnvironmentUID,
	}, gotBody["searchScope"])
	require.Len(t, result.Events, 1)
	assert.Equal(t, "support-triage", result.Events[0].AgentName)
	assert.Equal(t, sampleAgentUID, result.Events[0].AgentID)
	assert.Equal(t, 2, result.Took)
}

func TestLogsAdapter_AgentScopeNotSupported(t *testing.T) {
	for _, tc := range []struct {
		name   string
		path   string
		status int
	}{
		// An adapter that predates agent scopes has no agent endpoints.
		{name: "no endpoint", path: "/api/v1/logs/query", status: http.StatusOK},
		{name: "declined", path: "/api/v1alpha1/agents/logs/query", status: http.StatusNotImplemented},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := newResourceAdapterServer(t, tc.path, tc.status, `{}`, nil)
			adapter, err := NewLogsAdapter(LogsAdapterConfig{BaseURL: server.URL})
			require.NoError(t, err)

			_, err = adapter.GetAgentLogs(context.Background(), observability.AgentLogsParams{AgentID: sampleAgentUID})
			require.ErrorIs(t, err, ErrAgentScopeNotSupported)
			_, err = adapter.GetAgentEvents(context.Background(), observability.AgentEventsParams{AgentID: sampleAgentUID})
			require.ErrorIs(t, err, ErrAgentScopeNotSupported)
		})
	}
}
