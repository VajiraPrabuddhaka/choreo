// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agenta2a

import (
	"context"
	"net/http"

	"go.opentelemetry.io/otel/propagation"
)

// traceContext reads and writes W3C trace context headers. The API makes no spans of its own: it
// passes the caller's trace context on to the agent, so that the agent's spans join the caller's
// trace.
var traceContext = propagation.TraceContext{}

// WithCallerTrace returns ctx with the caller's W3C trace context, from the traceparent and
// tracestate headers of its request. A missing or malformed traceparent leaves ctx as it is.
func WithCallerTrace(ctx context.Context, traceparent, tracestate *string) context.Context {
	carrier := propagation.MapCarrier{}
	if traceparent != nil {
		carrier.Set("traceparent", *traceparent)
	}
	if tracestate != nil {
		carrier.Set("tracestate", *tracestate)
	}
	return traceContext.Extract(ctx, carrier)
}

// injectCallerTrace adds the caller's trace context in ctx, if any, to the headers of a request to
// the agent.
func injectCallerTrace(ctx context.Context, header http.Header) {
	traceContext.Inject(ctx, propagation.HeaderCarrier(header))
}
