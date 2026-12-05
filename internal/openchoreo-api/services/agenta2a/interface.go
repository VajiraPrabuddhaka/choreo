// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agenta2a

import (
	"context"
)

// Service talks to a deployed agent over A2A on behalf of a caller: it reads the agent card
// of an agent release binding and forwards A2A JSON-RPC requests to it.
type Service interface {
	// GetAgentCard returns the agent card that the agent of a binding serves.
	GetAgentCard(ctx context.Context, namespaceName, agentReleaseBindingName string) (map[string]any, error)
	// Invoke forwards one A2A JSON-RPC request to the agent of a binding and returns its
	// JSON-RPC response.
	Invoke(ctx context.Context, namespaceName, agentReleaseBindingName string, request map[string]any) (map[string]any, error)
}
