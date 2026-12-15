// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agenta2a

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/controller-runtime/pkg/client"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/clients/gateway"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/testutil"
)

const (
	testNamespace = "default"
	testBinding   = "triage-development"
	// testServicePath is the service proxy path of the agent's Service, as the gateway sees it.
	testServicePath = "/api/proxy/dataplane/default/default/default/k8s/api/v1/namespaces/dp-ns/services/http:triage:8001/proxy"
)

// a2aCard10 is an A2A 1.0 agent card whose JSON-RPC interface is on the agent's Service.
const a2aCard10 = `{
	"name": "triage",
	"supportedInterfaces": [
		{"url": "http://triage.dp-ns.svc.cluster.local:8001/a2a", "protocolBinding": "JSONRPC", "protocolVersion": "1.0"}
	]
}`

// testBindingObj is a binding whose A2A endpoint is served by the Service triage in dp-ns.
func testBindingObj() *openchoreov1alpha1.AgentReleaseBinding {
	binding := testutil.NewAgentReleaseBinding(testNamespace, "support-desk", "triage", "development", testBinding)
	binding.Status.Endpoints = []openchoreov1alpha1.EndpointURLStatus{
		{Name: "http", Type: openchoreov1alpha1.EndpointProtocolHTTP, ServiceURL: &openchoreov1alpha1.EndpointURL{
			Scheme: "http", Host: "triage.dp-ns.svc.cluster.local", Port: 8080,
		}},
		{Name: "a2a", Type: openchoreov1alpha1.EndpointProtocolA2A, ServiceURL: &openchoreov1alpha1.EndpointURL{
			Scheme: "http", Host: "triage.dp-ns.svc.cluster.local", Port: 8001,
		}},
	}
	return binding
}

// fakeAgent stands in for the cluster gateway, the service proxy and the agent behind them.
type fakeAgent struct {
	mu          sync.Mutex
	card        string
	cardStatus  int
	rpcStatus   int
	rpcResponse string
	rpcPaths    []string
	rpcHeaders  []http.Header
	rpcBodies   []map[string]any
}

func (f *fakeAgent) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case r.Method == http.MethodGet && r.URL.Path == testServicePath+"/.well-known/agent-card.json":
		status := f.cardStatus
		if status == 0 {
			status = http.StatusOK
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, f.card)
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, testServicePath+"/"):
		body, _ := io.ReadAll(r.Body)
		var decoded map[string]any
		_ = json.Unmarshal(body, &decoded)
		f.rpcPaths = append(f.rpcPaths, strings.TrimPrefix(r.URL.Path, testServicePath))
		f.rpcHeaders = append(f.rpcHeaders, r.Header.Clone())
		f.rpcBodies = append(f.rpcBodies, decoded)
		status := f.rpcStatus
		if status == 0 {
			status = http.StatusOK
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, f.rpcResponse)
	default:
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, "404 page not found")
	}
}

func newTestService(t *testing.T, agent http.Handler, objects ...client.Object) Service {
	t.Helper()
	if objects == nil {
		objects = []client.Object{
			testBindingObj(),
			testutil.NewEnvironment(testNamespace, "development"),
			testutil.NewDataPlane(testNamespace, "default"),
		}
	}
	server := httptest.NewServer(agent)
	t.Cleanup(server.Close)
	gc, err := gateway.NewClientWithConfig(&gateway.Config{BaseURL: server.URL})
	require.NoError(t, err)
	return NewService(testutil.NewFakeClient(objects...), gc, testutil.TestLogger())
}

func sendMessageRequest() map[string]any {
	return map[string]any{
		"jsonrpc": "2.0",
		"id":      "1",
		"method":  "SendMessage",
		"params": map[string]any{
			"message": map[string]any{
				"messageId": "m-1",
				"role":      "ROLE_USER",
				"parts":     []any{map[string]any{"text": "hello"}},
			},
			"configuration": map[string]any{"historyLength": float64(2)},
		},
	}
}

func TestGetAgentCard(t *testing.T) {
	t.Run("returns the card the agent serves", func(t *testing.T) {
		svc := newTestService(t, &fakeAgent{card: a2aCard10})

		card, err := svc.GetAgentCard(context.Background(), testNamespace, testBinding)
		require.NoError(t, err)
		assert.Equal(t, "triage", card["name"])
	})

	t.Run("an HTTP error of the data plane is an upstream error with its message", func(t *testing.T) {
		svc := newTestService(t, &fakeAgent{
			cardStatus: http.StatusServiceUnavailable,
			card:       `{"kind":"Status","status":"Failure","message":"no endpoints available for service \"triage\"","code":503}`,
		})

		_, err := svc.GetAgentCard(context.Background(), testNamespace, testBinding)
		upstreamErr, ok := errors.AsType[*UpstreamError](err)
		require.True(t, ok, "expected an UpstreamError, got %v", err)
		assert.Equal(t, `the agent card could not be read: HTTP 503: no endpoints available for service "triage"`, upstreamErr.Message)
	})

	t.Run("a card that is not JSON is an upstream error", func(t *testing.T) {
		svc := newTestService(t, &fakeAgent{card: "<html></html>"})

		_, err := svc.GetAgentCard(context.Background(), testNamespace, testBinding)
		_, ok := errors.AsType[*UpstreamError](err)
		require.True(t, ok, "expected an UpstreamError, got %v", err)
	})

	t.Run("agent release binding not found", func(t *testing.T) {
		svc := newTestService(t, &fakeAgent{card: a2aCard10}, testutil.NewEnvironment(testNamespace, "development"))

		_, err := svc.GetAgentCard(context.Background(), testNamespace, testBinding)
		require.ErrorIs(t, err, ErrAgentReleaseBindingNotFound)
	})

	t.Run("a binding without an A2A service URL has no A2A endpoint", func(t *testing.T) {
		binding := testBindingObj()
		binding.Status.Endpoints = binding.Status.Endpoints[:1]
		svc := newTestService(t, &fakeAgent{card: a2aCard10}, binding,
			testutil.NewEnvironment(testNamespace, "development"), testutil.NewDataPlane(testNamespace, "default"))

		_, err := svc.GetAgentCard(context.Background(), testNamespace, testBinding)
		require.ErrorIs(t, err, ErrA2AEndpointNotFound)
	})

	t.Run("an endpoint path that could leave the Service is not used", func(t *testing.T) {
		binding := testBindingObj()
		binding.Status.Endpoints[1].ServiceURL.Path = "/a2a/../../../../api/v1/secrets"
		svc := newTestService(t, &fakeAgent{card: a2aCard10}, binding,
			testutil.NewEnvironment(testNamespace, "development"), testutil.NewDataPlane(testNamespace, "default"))

		_, err := svc.GetAgentCard(context.Background(), testNamespace, testBinding)
		require.ErrorIs(t, err, ErrA2AEndpointNotFound)
	})

	t.Run("environment not found", func(t *testing.T) {
		svc := newTestService(t, &fakeAgent{card: a2aCard10}, testBindingObj())

		_, err := svc.GetAgentCard(context.Background(), testNamespace, testBinding)
		require.ErrorIs(t, err, ErrEnvironmentNotFound)
	})
}

func TestInvoke(t *testing.T) {
	ctx := context.Background()

	t.Run("an A2A 1.0 send returns at once and goes to the card's JSON-RPC path", func(t *testing.T) {
		agent := &fakeAgent{card: a2aCard10, rpcResponse: `{"jsonrpc":"2.0","id":"1","result":{"task":{"id":"t-1"}}}`}
		svc := newTestService(t, agent)

		resp, err := svc.Invoke(ctx, testNamespace, testBinding, sendMessageRequest())
		require.NoError(t, err)
		assert.Equal(t, map[string]any{"task": map[string]any{"id": "t-1"}}, resp["result"])

		require.Len(t, agent.rpcBodies, 1)
		assert.Equal(t, "/a2a", agent.rpcPaths[0])
		assert.Equal(t, "1.0", agent.rpcHeaders[0].Get("A2A-Version"))
		assert.Equal(t, "application/json", agent.rpcHeaders[0].Get("Content-Type"))
		params := agent.rpcBodies[0]["params"].(map[string]any)
		assert.Equal(t, map[string]any{"historyLength": float64(2), "returnImmediately": true}, params["configuration"])
	})

	t.Run("the caller's trace context goes on to the agent", func(t *testing.T) {
		const traceparent = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
		for _, tc := range []struct {
			name        string
			traceparent string
			tracestate  string
			wantParent  string
			wantState   string
		}{
			{name: "a valid traceparent", traceparent: traceparent, tracestate: "vendor=a1",
				wantParent: traceparent, wantState: "vendor=a1"},
			{name: "a malformed traceparent", traceparent: "00-xyz-00f067aa0ba902b7-01", tracestate: "vendor=a1"},
			{name: "no trace context"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				agent := &fakeAgent{card: a2aCard10, rpcResponse: `{"jsonrpc":"2.0","id":"1","result":{"task":{"id":"t-1"}}}`}
				svc := newTestService(t, agent)

				callCtx := ctx
				if tc.traceparent != "" {
					callCtx = WithCallerTrace(ctx, &tc.traceparent, &tc.tracestate)
				}
				_, err := svc.Invoke(callCtx, testNamespace, testBinding, sendMessageRequest())
				require.NoError(t, err)

				require.Len(t, agent.rpcHeaders, 1)
				assert.Equal(t, tc.wantParent, agent.rpcHeaders[0].Get("traceparent"))
				assert.Equal(t, tc.wantState, agent.rpcHeaders[0].Get("tracestate"))
			})
		}
	})

	t.Run("an A2A 0.3 send is not blocking and carries no version header", func(t *testing.T) {
		agent := &fakeAgent{
			card:        `{"name":"triage","url":"http://triage.dp-ns:8001/rpc","preferredTransport":"JSONRPC","protocolVersion":"0.3.0"}`,
			rpcResponse: `{"jsonrpc":"2.0","id":7,"result":{"kind":"task","id":"t-1"}}`,
		}
		svc := newTestService(t, agent)

		_, err := svc.Invoke(ctx, testNamespace, testBinding, map[string]any{
			"jsonrpc": "2.0", "id": float64(7), "method": "message/send",
			"params": map[string]any{"message": map[string]any{"kind": "message", "messageId": "m-1"}},
		})
		require.NoError(t, err)
		require.Len(t, agent.rpcBodies, 1)
		assert.Equal(t, "/rpc", agent.rpcPaths[0])
		assert.Empty(t, agent.rpcHeaders[0].Get("A2A-Version"))
		params := agent.rpcBodies[0]["params"].(map[string]any)
		assert.Equal(t, map[string]any{"blocking": false}, params["configuration"])
	})

	t.Run("a card URL of another host falls back to the endpoint's path", func(t *testing.T) {
		agent := &fakeAgent{
			card:        `{"supportedInterfaces":[{"url":"https://agents.example.com/triage/a2a","protocolBinding":"JSONRPC","protocolVersion":"1.0"}]}`,
			rpcResponse: `{"jsonrpc":"2.0","id":"1","result":{}}`,
		}
		svc := newTestService(t, agent)

		_, err := svc.Invoke(ctx, testNamespace, testBinding, map[string]any{
			"jsonrpc": "2.0", "id": "1", "method": "GetTask", "params": map[string]any{"id": "t-1"},
		})
		require.NoError(t, err)
		require.Len(t, agent.rpcPaths, 1)
		assert.Equal(t, "/", agent.rpcPaths[0])
	})

	t.Run("a card path that could leave the Service falls back to the endpoint's path", func(t *testing.T) {
		for _, cardPath := range []string{
			"/a2a/../../../../../../../api/v1/namespaces/kube-system/secrets",
			"/a2a/%2e%2e/%2e%2e/api/v1/secrets",
			"/a2a%2F..%2F..%2Fapi",
		} {
			t.Run(cardPath, func(t *testing.T) {
				agent := &fakeAgent{
					card: `{"supportedInterfaces":[{"url":"http://triage.dp-ns.svc.cluster.local:8001` + cardPath +
						`","protocolBinding":"JSONRPC","protocolVersion":"1.0"}]}`,
					rpcResponse: `{"jsonrpc":"2.0","id":"1","result":{}}`,
				}
				svc := newTestService(t, agent)

				_, err := svc.Invoke(ctx, testNamespace, testBinding, map[string]any{
					"jsonrpc": "2.0", "id": "1", "method": "GetTask", "params": map[string]any{"id": "t-1"},
				})
				require.NoError(t, err)
				require.Len(t, agent.rpcPaths, 1)
				assert.Equal(t, "/", agent.rpcPaths[0])
			})
		}
	})

	t.Run("a JSON-RPC error is returned as it is", func(t *testing.T) {
		agent := &fakeAgent{
			card:        a2aCard10,
			rpcResponse: `{"jsonrpc":"2.0","id":"1","error":{"code":-32001,"message":"task not found"}}`,
		}
		svc := newTestService(t, agent)

		resp, err := svc.Invoke(ctx, testNamespace, testBinding, map[string]any{
			"jsonrpc": "2.0", "id": "1", "method": "GetTask", "params": map[string]any{"id": "t-404"},
		})
		require.NoError(t, err)
		assert.Equal(t, "task not found", resp["error"].(map[string]any)["message"])
	})

	t.Run("an HTTP error without a JSON-RPC body is an upstream error", func(t *testing.T) {
		agent := &fakeAgent{card: a2aCard10, rpcStatus: http.StatusForbidden, rpcResponse: "Forbidden: Agent not authorized for CR default/default\n"}
		svc := newTestService(t, agent)

		_, err := svc.Invoke(ctx, testNamespace, testBinding, map[string]any{
			"jsonrpc": "2.0", "id": "1", "method": "CancelTask", "params": map[string]any{"id": "t-1"},
		})
		upstreamErr, ok := errors.AsType[*UpstreamError](err)
		require.True(t, ok, "expected an UpstreamError, got %v", err)
		assert.Equal(t, "the agent did not answer the request: HTTP 403: Forbidden: Agent not authorized for CR default/default",
			upstreamErr.Message)
	})

	t.Run("requests that are not allowed are rejected before the agent is called", func(t *testing.T) {
		tests := []struct {
			name    string
			request map[string]any
			wantMsg string
		}{
			{"not JSON-RPC 2.0", map[string]any{"jsonrpc": "1.0", "id": "1", "method": "GetTask", "params": map[string]any{}}, `jsonrpc must be "2.0"`},
			{"no id", map[string]any{"jsonrpc": "2.0", "method": "GetTask", "params": map[string]any{}}, "id must be"},
			{"streaming", map[string]any{"jsonrpc": "2.0", "id": "1", "method": "SendStreamingMessage", "params": map[string]any{}}, "is not allowed"},
			{"listing tasks", map[string]any{"jsonrpc": "2.0", "id": "1", "method": "tasks/list", "params": map[string]any{}}, "is not allowed"},
			{"no params", map[string]any{"jsonrpc": "2.0", "id": "1", "method": "GetTask"}, "params must be an object"},
			{"configuration not an object", map[string]any{"jsonrpc": "2.0", "id": "1", "method": "SendMessage",
				"params": map[string]any{"configuration": "blocking"}}, "params.configuration must be an object"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				agent := &fakeAgent{card: a2aCard10}
				svc := newTestService(t, agent)

				_, err := svc.Invoke(ctx, testNamespace, testBinding, tt.request)
				var vErr *services.ValidationError
				require.ErrorAs(t, err, &vErr)
				assert.Contains(t, vErr.Msg, tt.wantMsg)
				assert.Empty(t, agent.rpcBodies)
			})
		}
	})
}

func TestJSONRPCInterfaceURL(t *testing.T) {
	tests := []struct {
		name    string
		card    string
		version string
		want    string
	}{
		{
			name: "A2A 1.0 interface of the requested version",
			card: `{"supportedInterfaces":[
				{"url":"http://a/grpc","protocolBinding":"GRPC","protocolVersion":"1.0"},
				{"url":"http://a/v0","protocolBinding":"JSONRPC","protocolVersion":"0.3"},
				{"url":"http://a/v1","protocolBinding":"JSONRPC","protocolVersion":"1.0"}]}`,
			version: "1.0",
			want:    "http://a/v1",
		},
		{
			name:    "A2A 1.0 interface of another version when none matches",
			card:    `{"supportedInterfaces":[{"url":"http://a/v1","protocolBinding":"JSONRPC","protocolVersion":"1.0"}]}`,
			version: "0.3",
			want:    "http://a/v1",
		},
		{
			name:    "A2A 0.3 main url with JSONRPC as its omitted transport",
			card:    `{"url":"http://a/rpc"}`,
			version: "0.3",
			want:    "http://a/rpc",
		},
		{
			name:    "A2A 0.3 additional interface when the main one is not JSONRPC",
			card:    `{"url":"http://a/grpc","preferredTransport":"GRPC","additionalInterfaces":[{"url":"http://a/rpc","transport":"JSONRPC"}]}`,
			version: "0.3",
			want:    "http://a/rpc",
		},
		{
			name:    "no JSON-RPC interface",
			card:    `{"url":"http://a/grpc","preferredTransport":"GRPC"}`,
			version: "0.3",
			want:    "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var card map[string]any
			require.NoError(t, json.Unmarshal([]byte(tt.card), &card))
			assert.Equal(t, tt.want, jsonRPCInterfaceURL(card, tt.version))
		})
	}
}

func TestTargetServes(t *testing.T) {
	tgt := &target{namespace: "dp-ns", service: "triage", port: 8001, basePath: "/"}
	for _, raw := range []string{
		"http://triage:8001/a2a",
		"http://triage.dp-ns:8001/a2a",
		"http://triage.dp-ns.svc:8001/a2a",
		"http://TRIAGE.dp-ns.svc.cluster.local:8001/a2a",
	} {
		assert.Equal(t, "/a2a", tgt.jsonRPCPath(map[string]any{"url": raw}, "0.3"), raw)
	}
	for _, raw := range []string{
		"http://triage.dp-ns.svc.cluster.local/a2a",
		"http://triage.other-ns.svc.cluster.local:8001/a2a",
		"http://billing.dp-ns.svc.cluster.local:8001/a2a",
		"http://agents.example.com:8001/a2a",
	} {
		assert.Equal(t, "/", tgt.jsonRPCPath(map[string]any{"url": raw}, "0.3"), raw)
	}
}

func TestParseServiceHost(t *testing.T) {
	name, namespace, ok := parseServiceHost("triage.dp-ns.svc.cluster.local")
	require.True(t, ok)
	assert.Equal(t, "triage", name)
	assert.Equal(t, "dp-ns", namespace)

	for _, host := range []string{"triage", "triage.dp-ns", "agents.example.com", ".dp-ns.svc"} {
		_, _, ok := parseServiceHost(host)
		assert.False(t, ok, host)
	}
}
