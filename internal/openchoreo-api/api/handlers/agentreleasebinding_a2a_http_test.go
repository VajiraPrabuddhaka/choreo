// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package handlers

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/clients/gateway"
	agenta2asvc "github.com/openchoreo/openchoreo/internal/openchoreo-api/services/agenta2a"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/handlerservices"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/testutil"
)

// newA2AHTTPHandler serves the API with an agent behind a fake cluster gateway: the
// agent card of an A2A 1.0 agent, and a JSON-RPC answer to every request. It records the
// bodies and the headers of the requests that reach the agent.
func newA2AHTTPHandler(t *testing.T, auditSink io.Writer) (http.Handler, *[]map[string]any, *[]http.Header) {
	t.Helper()
	var forwarded []map[string]any
	var forwardedHeaders []http.Header
	agent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/proxy/.well-known/agent-card.json") {
			_, _ = io.WriteString(w, `{"name":"triage","supportedInterfaces":[`+
				`{"url":"http://triage.dp-ns.svc.cluster.local:8001/a2a","protocolBinding":"JSONRPC","protocolVersion":"1.0"}]}`)
			return
		}
		var request map[string]any
		_ = json.NewDecoder(r.Body).Decode(&request)
		forwarded = append(forwarded, request)
		forwardedHeaders = append(forwardedHeaders, r.Header.Clone())
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":"1","result":{"task":{"id":"t-1","status":{"state":"TASK_STATE_SUBMITTED"}}}}`)
	}))
	t.Cleanup(agent.Close)
	gc, err := gateway.NewClientWithConfig(&gateway.Config{BaseURL: agent.URL})
	require.NoError(t, err)

	binding := testutil.NewAgentReleaseBinding("default", "support-desk", "triage", "development", "triage-development")
	binding.Status.Endpoints = []openchoreov1alpha1.EndpointURLStatus{{
		Name: "a2a", Type: openchoreov1alpha1.EndpointProtocolA2A,
		ServiceURL: &openchoreov1alpha1.EndpointURL{Scheme: "http", Host: "triage.dp-ns.svc.cluster.local", Port: 8001},
	}}
	fc := testutil.NewFakeClient(binding,
		testutil.NewEnvironment("default", "development"), testutil.NewDataPlane("default", "default"))
	logger := slog.New(slog.NewJSONHandler(auditSink, nil))
	services := &handlerservices.Services{
		AgentA2AService: agenta2asvc.NewServiceWithAuthz(fc, gc, &allowAllPDP{}, logger),
	}
	return newTestHTTPHandlerWithLogger(t, services, logger, auditSink), &forwarded, &forwardedHeaders
}

func TestInvokeAgentReleaseBindingHTTP(t *testing.T) {
	const path = "/api/v1/namespaces/default/agentreleasebindings/triage-development/a2a"

	t.Run("a message is forwarded without blocking and audited without its text", func(t *testing.T) {
		var buf bytes.Buffer
		h, forwarded, _ := newA2AHTTPHandler(t, &buf)
		requireRouteInSpec(t, http.MethodPost, path)

		body := []byte(`{"jsonrpc":"2.0","id":"1","method":"SendMessage","params":{"message":` +
			`{"messageId":"m-1","role":"ROLE_USER","parts":[{"text":"what can you help with?"}]}}}`)
		req, rec := doRequest(t, h, http.MethodPost, path, body)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assertConformsToSpec(t, req, rec.Code, rec.Result().Header, rec.Body.Bytes())

		var resp map[string]any
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		assert.Equal(t, "2.0", resp["jsonrpc"])
		require.Len(t, *forwarded, 1)
		params := (*forwarded)[0]["params"].(map[string]any)
		assert.Equal(t, map[string]any{"returnImmediately": true}, params["configuration"])

		records := auditRecords(t, &buf)
		require.Len(t, records, 1, "expected exactly one AUDIT-LOG record, got:\n%s", buf.String())
		assert.Equal(t, "invoke_agent", records[0]["action"])
		assert.Equal(t, "management", records[0]["category"])
		request, ok := records[0]["request"].(map[string]any)
		require.True(t, ok, "request must be recorded")
		assert.Equal(t, map[string]any{"method": "SendMessage"}, request["parameters"])
		assert.NotContains(t, buf.String(), "what can you help with?")
	})

	t.Run("the caller's traceparent goes on to the agent", func(t *testing.T) {
		const traceparent = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
		h, _, headers := newA2AHTTPHandler(t, io.Discard)

		body := []byte(`{"jsonrpc":"2.0","id":"1","method":"SendMessage","params":{"message":` +
			`{"messageId":"m-1","role":"ROLE_USER","parts":[{"text":"hi"}]}}}`)
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("traceparent", traceparent)
		req.Header.Set("tracestate", "vendor=a1")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assertConformsToSpec(t, req, rec.Code, rec.Result().Header, rec.Body.Bytes())
		require.Len(t, *headers, 1)
		assert.Equal(t, traceparent, (*headers)[0].Get("traceparent"))
		assert.Equal(t, "vendor=a1", (*headers)[0].Get("tracestate"))
	})

	t.Run("a method that is not allowed returns 400", func(t *testing.T) {
		h, forwarded, _ := newA2AHTTPHandler(t, io.Discard)

		body := []byte(`{"jsonrpc":"2.0","id":"1","method":"SendStreamingMessage","params":{}}`)
		req, rec := doRequest(t, h, http.MethodPost, path, body)
		require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
		assertConformsToSpec(t, req, rec.Code, rec.Result().Header, rec.Body.Bytes())
		assert.Empty(t, *forwarded)
	})

	t.Run("the agent card", func(t *testing.T) {
		h, _, _ := newA2AHTTPHandler(t, io.Discard)
		cardPath := path + "/agent-card"
		requireRouteInSpec(t, http.MethodGet, cardPath)

		req, rec := doRequest(t, h, http.MethodGet, cardPath, nil)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assertConformsToSpec(t, req, rec.Code, rec.Result().Header, rec.Body.Bytes())
		assert.Contains(t, rec.Body.String(), `"name":"triage"`)
	})
}
