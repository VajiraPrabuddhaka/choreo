// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/openchoreo/openchoreo/internal/observer/types"
)

// ErrAgentScopeNotSupported indicates the adapter cannot query the signals of an Agent.
var ErrAgentScopeNotSupported = errors.New("the adapter does not support agent scopes")

// resolvedAgentScope is an agent search scope resolved to UIDs.
type resolvedAgentScope struct {
	NamespaceName  string
	ProjectUID     string
	AgentUID       string
	EnvironmentUID string
}

// resolveAgentScope resolves the names of an agent search scope to UIDs. The Agent must belong
// to the named project.
func resolveAgentScope(
	ctx context.Context,
	resolver *ResourceUIDResolver,
	scope *types.AgentSearchScope,
) (*resolvedAgentScope, error) {
	if resolver == nil {
		return nil, fmt.Errorf("resource UID resolver is not initialized")
	}
	projectUID, err := resolver.GetProjectUID(ctx, scope.Namespace, scope.Project)
	if err != nil {
		return nil, err
	}
	agentUID, err := resolver.GetAgentUID(ctx, scope.Namespace, scope.Project, scope.Agent)
	if err != nil {
		return nil, err
	}
	environmentUID, err := resolver.GetEnvironmentUID(ctx, scope.Namespace, scope.Environment)
	if err != nil {
		return nil, err
	}
	// Each UID is a filter, so an empty one would widen the query beyond the Agent.
	if projectUID == "" || agentUID == "" || environmentUID == "" {
		return nil, fmt.Errorf("agent search scope requires project, agent and environment")
	}
	return &resolvedAgentScope{
		NamespaceName:  scope.Namespace,
		ProjectUID:     projectUID,
		AgentUID:       agentUID,
		EnvironmentUID: environmentUID,
	}, nil
}

// agentScopeHTTPError maps a non-2xx adapter response to an error. 404 and 405 come from an
// adapter without the agent endpoints, and 501 from one that declines them.
func agentScopeHTTPError(resp *http.Response, adapterName string) error {
	return scopeHTTPError(resp, adapterName, ErrAgentScopeNotSupported)
}
