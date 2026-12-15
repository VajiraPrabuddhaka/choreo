// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agenta2a

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"sigs.k8s.io/controller-runtime/pkg/client"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/clients/gateway"
	"github.com/openchoreo/openchoreo/internal/controller"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
)

const (
	planeTypeDataPlane = "dataplane"
	// agentCardPath is where an A2A agent serves its agent card.
	agentCardPath = "/.well-known/agent-card.json"
	// versionHeader carries the A2A protocol version of a request. A server that gets
	// none takes the request for A2A 0.3.
	versionHeader = "A2A-Version"
	// maxResponseBytes bounds what is read from the agent.
	maxResponseBytes = 10 * 1024 * 1024
	// maxErrorDetail bounds the error text of the agent or the data plane that is
	// returned to the caller.
	maxErrorDetail = 300
)

// a2aMethod is an A2A JSON-RPC method that the API forwards.
type a2aMethod struct {
	// version is the A2A protocol version that defines the method.
	version string
	// nonBlockingKey is the key in params.configuration that makes a send return at
	// once, and nonBlockingValue its value. Empty for a method that is not a send.
	nonBlockingKey   string
	nonBlockingValue bool
}

const a2aVersion03 = "0.3"

// allowedMethods are the methods the API forwards: sending a message, and reading
// and canceling a task, of A2A 0.3 and 1.0. A send is made non-blocking, as the
// tunnel to the agent cannot hold a request open for as long as an agent works.
var allowedMethods = map[string]a2aMethod{
	"message/send": {version: a2aVersion03, nonBlockingKey: "blocking", nonBlockingValue: false},
	"tasks/get":    {version: a2aVersion03},
	"tasks/cancel": {version: a2aVersion03},
	"SendMessage":  {version: "1.0", nonBlockingKey: "returnImmediately", nonBlockingValue: true},
	"GetTask":      {version: "1.0"},
	"CancelTask":   {version: "1.0"},
}

// agentA2AService talks to agents without authorization checks.
type agentA2AService struct {
	k8sClient     client.Client
	gatewayClient *gateway.Client
	logger        *slog.Logger
}

var _ Service = (*agentA2AService)(nil)

// NewService creates an agent A2A service without authorization.
func NewService(k8sClient client.Client, gatewayClient *gateway.Client, logger *slog.Logger) Service {
	return &agentA2AService{
		k8sClient:     k8sClient,
		gatewayClient: gatewayClient,
		logger:        logger,
	}
}

// target is the Service that serves the A2A endpoint of a binding, and the data plane
// it runs in.
type target struct {
	planeID     string
	crNamespace string
	crName      string
	namespace   string
	service     string
	scheme      string
	port        int32
	// basePath is the path of the endpoint, "/" when it has none.
	basePath string
}

func (s *agentA2AService) GetAgentCard(ctx context.Context, namespaceName, agentReleaseBindingName string) (map[string]any, error) {
	s.logger.Debug("Getting agent card", "namespace", namespaceName, "agentReleaseBinding", agentReleaseBindingName)

	t, err := s.resolveTarget(ctx, namespaceName, agentReleaseBindingName)
	if err != nil {
		return nil, err
	}
	return s.fetchAgentCard(ctx, t)
}

func (s *agentA2AService) Invoke(ctx context.Context, namespaceName, agentReleaseBindingName string, request map[string]any) (map[string]any, error) {
	method, err := prepareRequest(request)
	if err != nil {
		return nil, err
	}
	s.logger.Debug("Invoking agent", "namespace", namespaceName, "agentReleaseBinding", agentReleaseBindingName,
		"method", request["method"])

	t, err := s.resolveTarget(ctx, namespaceName, agentReleaseBindingName)
	if err != nil {
		return nil, err
	}
	card, err := s.fetchAgentCard(ctx, t)
	if err != nil {
		return nil, err
	}

	body, err := json.Marshal(request)
	if err != nil {
		return nil, fmt.Errorf("failed to encode the request: %w", err)
	}
	header := http.Header{
		"Content-Type": {"application/json"},
		"Accept":       {"application/json"},
	}
	if method.version != a2aVersion03 {
		header.Set(versionHeader, method.version)
	}
	injectCallerTrace(ctx, header)

	resp, err := s.gatewayClient.ProxyServiceRequest(ctx, planeTypeDataPlane, t.planeID, t.crNamespace, t.crName,
		&gateway.ServiceProxyRequest{
			Method:    http.MethodPost,
			Namespace: t.namespace,
			Name:      t.service,
			Scheme:    t.scheme,
			Port:      t.port,
			Path:      t.jsonRPCPath(card, method.version),
			Header:    header,
			Body:      body,
		})
	if err != nil {
		return nil, &UpstreamError{Message: "the agent could not be reached", Err: err}
	}
	defer resp.Body.Close()

	return readJSONRPCResponse(resp)
}

// prepareRequest checks that request is an A2A JSON-RPC request of an allowed method,
// and makes a send non-blocking, so that the agent answers at once with a Task to poll.
func prepareRequest(request map[string]any) (a2aMethod, error) {
	if request == nil {
		return a2aMethod{}, &services.ValidationError{Msg: "the request must be a JSON-RPC 2.0 object"}
	}
	if v, _ := request["jsonrpc"].(string); v != "2.0" {
		return a2aMethod{}, &services.ValidationError{Msg: `jsonrpc must be "2.0"`}
	}
	switch request["id"].(type) {
	case string, float64:
	default:
		return a2aMethod{}, &services.ValidationError{Msg: "id must be a string or a number"}
	}
	name, _ := request["method"].(string)
	method, ok := allowedMethods[name]
	if !ok {
		allowed := make([]string, 0, len(allowedMethods))
		for m := range allowedMethods {
			allowed = append(allowed, m)
		}
		slices.Sort(allowed)
		return a2aMethod{}, &services.ValidationError{Msg: fmt.Sprintf(
			"method %q is not allowed; use one of %s", name, strings.Join(allowed, ", "))}
	}
	params, ok := request["params"].(map[string]any)
	if !ok {
		return a2aMethod{}, &services.ValidationError{Msg: "params must be an object"}
	}
	if method.nonBlockingKey != "" {
		configuration := map[string]any{}
		if raw, present := params["configuration"]; present && raw != nil {
			c, ok := raw.(map[string]any)
			if !ok {
				return a2aMethod{}, &services.ValidationError{Msg: "params.configuration must be an object"}
			}
			configuration = c
		}
		configuration[method.nonBlockingKey] = method.nonBlockingValue
		params["configuration"] = configuration
	}
	return method, nil
}

// resolveTarget finds the Service of the A2A endpoint of a binding in its status, and
// the data plane of the binding's environment.
func (s *agentA2AService) resolveTarget(ctx context.Context, namespaceName, agentReleaseBindingName string) (*target, error) {
	if s.gatewayClient == nil {
		return nil, errors.New("gateway client is not configured")
	}

	binding := &openchoreov1alpha1.AgentReleaseBinding{}
	if err := s.k8sClient.Get(ctx, client.ObjectKey{Namespace: namespaceName, Name: agentReleaseBindingName}, binding); err != nil {
		if client.IgnoreNotFound(err) == nil {
			return nil, ErrAgentReleaseBindingNotFound
		}
		return nil, fmt.Errorf("failed to get agent release binding: %w", err)
	}

	var serviceURL *openchoreov1alpha1.EndpointURL
	for i := range binding.Status.Endpoints {
		if ep := &binding.Status.Endpoints[i]; ep.Type == openchoreov1alpha1.EndpointProtocolA2A && ep.ServiceURL != nil {
			serviceURL = ep.ServiceURL
			break
		}
	}
	if serviceURL == nil {
		return nil, ErrA2AEndpointNotFound
	}
	service, serviceNamespace, ok := parseServiceHost(serviceURL.Host)
	if !ok {
		return nil, fmt.Errorf("%w: %q is not the address of a Service", ErrA2AEndpointNotFound, serviceURL.Host)
	}
	scheme := strings.ToLower(serviceURL.Scheme)
	if scheme == "" {
		scheme = "http"
	}
	if scheme != "http" && scheme != "https" {
		return nil, fmt.Errorf("%w: scheme %q is not http or https", ErrA2AEndpointNotFound, serviceURL.Scheme)
	}
	port := serviceURL.Port
	if port == 0 {
		port = defaultPort(scheme)
	}
	basePath := serviceURL.Path
	if basePath == "" {
		basePath = "/"
	}
	if err := gateway.ValidateServicePath(basePath); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrA2AEndpointNotFound, err)
	}

	env := &openchoreov1alpha1.Environment{}
	if err := s.k8sClient.Get(ctx, client.ObjectKey{Namespace: namespaceName, Name: binding.Spec.Environment}, env); err != nil {
		if client.IgnoreNotFound(err) == nil {
			return nil, ErrEnvironmentNotFound
		}
		return nil, fmt.Errorf("failed to get environment: %w", err)
	}
	dpResult, err := controller.GetDataPlaneFromRef(ctx, s.k8sClient, env.Namespace, env.Spec.DataPlaneRef)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve data plane: %w", err)
	}

	t := &target{
		namespace: serviceNamespace,
		service:   service,
		scheme:    scheme,
		port:      port,
		basePath:  basePath,
	}
	switch {
	case dpResult.DataPlane != nil:
		dp := dpResult.DataPlane
		t.planeID, t.crNamespace, t.crName = dp.Spec.PlaneID, dp.Namespace, dp.Name
	case dpResult.ClusterDataPlane != nil:
		cdp := dpResult.ClusterDataPlane
		t.planeID, t.crNamespace, t.crName = cdp.Spec.PlaneID, "_cluster", cdp.Name
	default:
		return nil, fmt.Errorf("no data plane found for environment %q", env.Name)
	}
	if t.planeID == "" {
		t.planeID = t.crName
	}
	return t, nil
}

// fetchAgentCard reads the agent card that the agent serves.
func (s *agentA2AService) fetchAgentCard(ctx context.Context, t *target) (map[string]any, error) {
	resp, err := s.gatewayClient.ProxyServiceRequest(ctx, planeTypeDataPlane, t.planeID, t.crNamespace, t.crName,
		&gateway.ServiceProxyRequest{
			Method:    http.MethodGet,
			Namespace: t.namespace,
			Name:      t.service,
			Scheme:    t.scheme,
			Port:      t.port,
			Path:      agentCardPath,
			Header:    http.Header{"Accept": {"application/json"}},
		})
	if err != nil {
		return nil, &UpstreamError{Message: "the agent could not be reached", Err: err}
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, &UpstreamError{Message: "the agent card could not be read", Err: err}
	}
	if resp.StatusCode != http.StatusOK {
		return nil, upstreamStatusError("the agent card could not be read", resp.StatusCode, body)
	}
	var card map[string]any
	if err := json.Unmarshal(body, &card); err != nil || card == nil {
		return nil, &UpstreamError{Message: "the agent did not return a JSON agent card", Err: err}
	}
	return card, nil
}

// readJSONRPCResponse returns the JSON-RPC response of the agent, a result or an error.
// A JSON-RPC error is returned as it is, whatever the HTTP status it came with.
func readJSONRPCResponse(resp *http.Response) (map[string]any, error) {
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, &UpstreamError{Message: "the response of the agent could not be read", Err: err}
	}
	var out map[string]any
	if json.Unmarshal(body, &out) == nil && out["jsonrpc"] != nil &&
		(resp.StatusCode == http.StatusOK || out["error"] != nil) {
		return out, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, upstreamStatusError("the agent did not answer the request", resp.StatusCode, body)
	}
	return nil, &UpstreamError{Message: "the agent did not return a JSON-RPC response"}
}

// jsonRPCPath returns the path on the Service to send the JSON-RPC requests of an A2A
// version to: the path of the agent card's JSON-RPC interface when its URL points at
// the Service, and the path of the endpoint otherwise, e.g. when the card names a
// public URL of the agent. The agent writes its own card, so a card path that could
// leave the Service through the service proxy, such as one with ".." segments, is not
// used either.
func (t *target) jsonRPCPath(card map[string]any, version string) string {
	u, err := url.Parse(jsonRPCInterfaceURL(card, version))
	if err != nil || u.Host == "" || !t.serves(u) {
		return t.basePath
	}
	p := u.EscapedPath()
	if p == "" {
		return "/"
	}
	if gateway.ValidateServicePath(p) != nil {
		return t.basePath
	}
	return p
}

// serves reports whether a URL points at the Service of the target, by one of the
// names of the Service in cluster DNS.
func (t *target) serves(u *url.URL) bool {
	host := strings.ToLower(u.Hostname())
	short := t.service + "." + t.namespace
	if host != t.service && host != short && host != short+".svc" && !strings.HasPrefix(host, short+".svc.") {
		return false
	}
	port := u.Port()
	if port == "" {
		port = strconv.Itoa(int(defaultPort(strings.ToLower(u.Scheme))))
	}
	return port == strconv.Itoa(int(t.port))
}

// jsonRPCInterfaceURL returns the URL of the JSON-RPC interface in an agent card,
// preferring one of the given A2A version. An A2A 1.0 card lists its interfaces in
// supportedInterfaces, with a protocolBinding and a protocolVersion each. An A2A 0.3
// card has a main url with its preferredTransport, JSONRPC when omitted, and lists
// the others in additionalInterfaces.
func jsonRPCInterfaceURL(card map[string]any, version string) string {
	var otherVersion string
	for _, iface := range objects(card["supportedInterfaces"]) {
		u := stringField(iface, "url")
		if u == "" || !strings.EqualFold(stringField(iface, "protocolBinding"), "JSONRPC") {
			continue
		}
		if strings.HasPrefix(stringField(iface, "protocolVersion"), version) {
			return u
		}
		if otherVersion == "" {
			otherVersion = u
		}
	}
	if otherVersion != "" {
		return otherVersion
	}
	if transport := stringField(card, "preferredTransport"); transport == "" || strings.EqualFold(transport, "JSONRPC") {
		if u := stringField(card, "url"); u != "" {
			return u
		}
	}
	for _, iface := range objects(card["additionalInterfaces"]) {
		if u := stringField(iface, "url"); u != "" && strings.EqualFold(stringField(iface, "transport"), "JSONRPC") {
			return u
		}
	}
	return ""
}

// parseServiceHost splits the cluster DNS name of a Service, <name>.<namespace>.svc
// followed by the cluster domain, into the Service name and namespace.
func parseServiceHost(host string) (name, namespace string, ok bool) {
	parts := strings.Split(strings.ToLower(host), ".")
	if len(parts) < 3 || parts[0] == "" || parts[1] == "" || parts[2] != "svc" {
		return "", "", false
	}
	return parts[0], parts[1], true
}

func defaultPort(scheme string) int32 {
	if scheme == "https" {
		return 443
	}
	return 80
}

// upstreamStatusError describes an HTTP error from the data plane or the agent with
// the message in its body: the message of a Kubernetes Status, or the first line of a
// text body, as the cluster gateway writes them.
func upstreamStatusError(what string, statusCode int, body []byte) *UpstreamError {
	detail := ""
	var status struct {
		Kind    string `json:"kind"`
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &status) == nil {
		if status.Kind == "Status" {
			detail = status.Message
		}
	} else {
		detail, _, _ = strings.Cut(strings.TrimSpace(string(body)), "\n")
	}
	if runes := []rune(detail); len(runes) > maxErrorDetail {
		detail = string(runes[:maxErrorDetail]) + "..."
	}
	message := fmt.Sprintf("%s: HTTP %d", what, statusCode)
	if detail != "" {
		message += ": " + detail
	}
	return &UpstreamError{Message: message}
}

func objects(v any) []map[string]any {
	list, _ := v.([]any)
	out := make([]map[string]any, 0, len(list))
	for _, item := range list {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func stringField(m map[string]any, key string) string {
	v, _ := m[key].(string)
	return v
}
