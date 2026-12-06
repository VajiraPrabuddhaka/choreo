// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package releasebinding

import (
	"context"
	"fmt"

	"sigs.k8s.io/controller-runtime/pkg/client"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/controller"
)

// AgentEndpoint names an endpoint of an Agent in one environment, and the visibility at
// which a caller consumes it.
type AgentEndpoint struct {
	Namespace   string
	Project     string
	Agent       string
	Environment string
	Endpoint    string
	Visibility  openchoreov1alpha1.EndpointVisibility
}

// ResolveAgentEndpoint finds the AgentReleaseBinding of an agent in an environment, and
// returns it with the address of the endpoint for the visibility at which the caller
// consumes it. When there is no address yet, it returns the reason: the agent has no
// binding in the environment or more than one, it is undeployed, or its binding has not
// published the endpoint. It returns an error only for a failure to read from the API
// server.
//
// A component that depends on an agent and an agent that calls another over A2A both
// resolve the agent through this, so they get the same address and the same reasons.
func ResolveAgentEndpoint(ctx context.Context, c client.Reader, e AgentEndpoint) (
	*openchoreov1alpha1.AgentReleaseBinding, *openchoreov1alpha1.EndpointURL, string, error) {
	bindings := &openchoreov1alpha1.AgentReleaseBindingList{}
	if err := c.List(ctx, bindings, client.InNamespace(e.Namespace), client.MatchingFields{
		controller.IndexKeyAgentReleaseBindingOwnerEnv: controller.MakeAgentReleaseBindingOwnerEnvKey(e.Project, e.Agent, e.Environment),
	}); err != nil {
		return nil, nil, "", fmt.Errorf("failed to list AgentReleaseBindings of agent %s/%s: %w", e.Project, e.Agent, err)
	}
	switch {
	case len(bindings.Items) == 0:
		return nil, nil, fmt.Sprintf("AgentReleaseBinding not found for agent %s/%s in environment %s",
			e.Project, e.Agent, e.Environment), nil
	case len(bindings.Items) > 1:
		return nil, nil, fmt.Sprintf("multiple AgentReleaseBindings found for agent %s/%s in environment %s",
			e.Project, e.Agent, e.Environment), nil
	}
	b := &bindings.Items[0]
	if b.Spec.State == openchoreov1alpha1.ReleaseStateUndeploy {
		return nil, nil, "agent is undeployed", nil
	}
	url, reason := EndpointURLForVisibility(b.Status.Endpoints, e.Endpoint, e.Visibility)
	if url == nil {
		return nil, nil, reason, nil
	}
	return b, url, "", nil
}

// EndpointURLForVisibility returns the address of the named endpoint among the
// endpoints that a binding publishes, for the visibility at which a caller consumes it,
// or the reason it has none yet.
func EndpointURLForVisibility(
	endpoints []openchoreov1alpha1.EndpointURLStatus,
	endpoint string,
	visibility openchoreov1alpha1.EndpointVisibility,
) (*openchoreov1alpha1.EndpointURL, string) {
	for _, ep := range endpoints {
		if ep.Name != endpoint {
			continue
		}
		if url := resolveURLForVisibility(ep, visibility); url != nil {
			return url, ""
		}
		return nil, fmt.Sprintf("endpoint %q has no URL for visibility %s", endpoint, visibility)
	}
	return nil, fmt.Sprintf("endpoint %q not yet resolved", endpoint)
}

// resolveAgentConnection resolves a connection target that is an agent, from the
// agent's AgentReleaseBinding in the consumer's environment. It returns a non-nil error
// only for transient API failures that should trigger a requeue.
func (r *Reconciler) resolveAgentConnection(
	ctx context.Context,
	conn openchoreov1alpha1.ConnectionTarget,
) (*openchoreov1alpha1.ResolvedConnection, *openchoreov1alpha1.PendingConnection, error) {
	_, url, reason, err := ResolveAgentEndpoint(ctx, r.Client, AgentEndpoint{
		Namespace:   conn.Namespace,
		Project:     conn.Project,
		Agent:       conn.Agent,
		Environment: conn.Environment,
		Endpoint:    conn.Endpoint,
		Visibility:  conn.Visibility,
	})
	if err != nil {
		return nil, nil, err
	}
	if url == nil {
		return nil, &openchoreov1alpha1.PendingConnection{
			Namespace: conn.Namespace,
			Project:   conn.Project,
			Agent:     conn.Agent,
			Endpoint:  conn.Endpoint,
			Reason:    reason,
		}, nil
	}
	return &openchoreov1alpha1.ResolvedConnection{
		Namespace:  conn.Namespace,
		Project:    conn.Project,
		Agent:      conn.Agent,
		Endpoint:   conn.Endpoint,
		Visibility: conn.Visibility,
		URL:        *url,
	}, nil, nil
}
