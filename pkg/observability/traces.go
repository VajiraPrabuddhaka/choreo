// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package observability

import (
	"context"
	"encoding/json"
	"time"
)

// TracingAdapter defines the interface for retrieving traces from an external adapter
type TracingAdapter interface {
	// GetTraces retrieves traces based on query parameters
	GetTraces(ctx context.Context, params TracesQueryParams) (*TracesQueryResult, error)
	// GetSpans retrieves spans for a specific trace
	GetSpans(ctx context.Context, traceID string, params TracesQueryParams) (*SpansResult, error)
	// GetSpanDetails retrieves detailed information about a specific span
	GetSpanDetails(ctx context.Context, traceID string, spanID string) (*SpanDetail, error)
	// QueryRawTraces runs a read-only request, written for the tracing backend's
	// own API, and returns the backend's own response
	QueryRawTraces(ctx context.Context, params RawTracesQueryParams) (*RawTracesQueryResult, error)
}

// RawTracesQueryParams is a raw trace query: the tracing backend's native
// request and its media type (application/json or text/plain).
type RawTracesQueryParams struct {
	ContentType string
	Body        []byte
}

// RawTracesQueryResult holds the tracing backend's own response to a raw query.
type RawTracesQueryResult struct {
	Body json.RawMessage
}

// SpanStatus represents the execution status of a span, following the
// OpenTelemetry span Status model (a status code plus an optional message).
type SpanStatus struct {
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
}

// SpanDetail represents detailed information about a single span
type SpanDetail struct {
	SpanID             string                 `json:"spanId"`
	SpanName           string                 `json:"spanName"`
	SpanKind           string                 `json:"spanKind,omitempty"`
	ParentSpanID       string                 `json:"parentSpanId,omitempty"`
	StartTime          time.Time              `json:"startTime"`
	EndTime            time.Time              `json:"endTime"`
	DurationNs         int64                  `json:"durationNs"`
	Status             *SpanStatus            `json:"status,omitempty"`
	Attributes         map[string]interface{} `json:"attributes,omitempty"`
	ResourceAttributes map[string]interface{} `json:"resourceAttributes,omitempty"`
}

// SpansResult defines the result structure for span queries
type SpansResult struct {
	Spans      []TraceSpan `json:"spans"`
	TotalCount int         `json:"totalCount"`
	Took       int         `json:"tookMs"`
	// ReleaseLineApplied is true when the adapter applied the release line part of the scope.
	ReleaseLineApplied bool `json:"releaseLineApplied,omitempty"`
}

// TracesQueryParams defines parameters for querying traces
type TracesQueryParams struct {
	// Time range
	StartTime time.Time `json:"startTime"`
	EndTime   time.Time `json:"endTime"`

	// Resource identifiers
	Namespace     string `json:"namespace"`
	ProjectID     string `json:"projectId"`
	ComponentID   string `json:"componentId,omitempty"`
	EnvironmentID string `json:"environmentId,omitempty"`
	ReleaseLineID string `json:"releaseLineId,omitempty"`
	// AllReleaseLines covers every line of the component instead of its main line.
	AllReleaseLines bool `json:"allReleaseLines,omitempty"`

	// Query options
	TraceID           string `json:"traceId,omitempty"`
	Limit             int    `json:"limit"`
	SortOrder         string `json:"sortOrder"`
	IncludeAttributes bool   `json:"includeAttributes,omitempty"`
}

// TracesQueryResult defines the result structure for trace queries
type TracesQueryResult struct {
	Traces     []Trace `json:"traces"`
	TotalCount int     `json:"totalCount"`
	Took       int     `json:"tookMs"`
	// ReleaseLineApplied is true when the adapter applied the release line part of the scope.
	ReleaseLineApplied bool `json:"releaseLineApplied,omitempty"`
}

// AgentTracesAdapter is implemented by tracing adapters that can list the traces of one
// agent. It is optional: an adapter without it answers that agents are not supported.
type AgentTracesAdapter interface {
	// GetAgentTraces lists the traces that have spans from the agent's pods, each summed up
	// from the agent's own spans.
	GetAgentTraces(ctx context.Context, params AgentTracesParams) (*AgentTracesResult, error)
}

// AgentTracesParams scopes a trace query to one agent in one environment, by UID.
type AgentTracesParams struct {
	StartTime     time.Time `json:"startTime"`
	EndTime       time.Time `json:"endTime"`
	Namespace     string    `json:"namespace"`
	ProjectID     string    `json:"projectId"`
	AgentID       string    `json:"agentId"`
	EnvironmentID string    `json:"environmentId"`
	Limit         int       `json:"limit"`
	SortOrder     string    `json:"sortOrder"`
	// HasErrors, when set, keeps the traces in which a span of the agent has the status error
	// (true), or the others (false).
	HasErrors *bool `json:"hasErrors,omitempty"`
	// ConversationID keeps the traces in which a span of the agent carries this
	// gen_ai.conversation.id.
	ConversationID string `json:"conversationId,omitempty"`
	// MinDurationNs keeps the traces in which the agent's part lasts at least this long.
	MinDurationNs int64 `json:"minDurationNs,omitempty"`
}

// AgentTracesResult is the result of an agent trace query.
type AgentTracesResult struct {
	Traces     []AgentTrace `json:"traces"`
	TotalCount int          `json:"totalCount"`
	Took       int          `json:"tookMs"`
}

// AgentTrace is the part that an agent took in one trace, from the agent's own spans.
type AgentTrace struct {
	TraceID       string `json:"traceId"`
	EntrySpanID   string `json:"entrySpanId,omitempty"`
	EntrySpanName string `json:"entrySpanName,omitempty"`
	EntrySpanKind string `json:"entrySpanKind,omitempty"`
	// StartTime and EndTime run from the agent's earliest span to its latest one.
	StartTime  time.Time `json:"startTime"`
	EndTime    time.Time `json:"endTime"`
	DurationNs int64     `json:"durationNs"`
	SpanCount  int       `json:"spanCount"`
	HasErrors  bool      `json:"hasErrors"`
	// Models, InputTokens and OutputTokens come from the agent's model calls, and ToolCalls
	// counts its tool calls, as the OpenTelemetry GenAI conventions name them.
	Models         []string `json:"models,omitempty"`
	InputTokens    int64    `json:"inputTokens"`
	OutputTokens   int64    `json:"outputTokens"`
	ToolCalls      int      `json:"toolCalls"`
	ConversationID string   `json:"conversationId,omitempty"`
}

// Trace represents a distributed trace
type Trace struct {
	TraceID      string      `json:"traceId"`
	TraceName    string      `json:"traceName"`
	SpanCount    int         `json:"spanCount"`
	RootSpanID   string      `json:"rootSpanId"`
	RootSpanName string      `json:"rootSpanName"`
	RootSpanKind string      `json:"rootSpanKind"`
	StartTime    time.Time   `json:"startTime"`
	EndTime      time.Time   `json:"endTime"`
	DurationNs   int64       `json:"durationNs"`
	HasErrors    bool        `json:"hasErrors"`
	Spans        []TraceSpan `json:"spans,omitempty"`
}

// TraceSpan represents a span within a trace with all details
type TraceSpan struct {
	SpanID             string                 `json:"spanId"`
	Name               string                 `json:"name"`
	SpanKind           string                 `json:"spanKind,omitempty"`
	ParentSpanID       string                 `json:"parentSpanId,omitempty"`
	StartTime          time.Time              `json:"startTime"`
	EndTime            time.Time              `json:"endTime"`
	DurationNs         int64                  `json:"durationNs"`
	Status             *SpanStatus            `json:"status,omitempty"`
	Attributes         map[string]interface{} `json:"attributes,omitempty"`
	ResourceAttributes map[string]interface{} `json:"resourceAttributes,omitempty"`
}
