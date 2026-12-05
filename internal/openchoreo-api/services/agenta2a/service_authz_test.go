// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agenta2a_test

import (
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	authzcore "github.com/openchoreo/openchoreo/internal/authz/core"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/agenta2a"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/agenta2a/mocks"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/testutil"
	"github.com/openchoreo/openchoreo/internal/server/middleware/audit"
)

func newAuthzService(t *testing.T, pdp authzcore.PDP) (*mocks.MockService, agenta2a.Service) {
	t.Helper()
	binding := testutil.NewAgentReleaseBinding("ns-1", "proj-1", "triage", "dev", "triage-dev")
	internal := mocks.NewMockService(t)
	return internal, agenta2a.NewTestServiceWithAuthz(internal, testutil.NewFakeClient(binding), pdp, testutil.TestLogger())
}

// An agent has no level of its own in the authz hierarchy, so agent:invoke names the project.
var projectHierarchy = authzcore.ResourceHierarchy{Namespace: "ns-1", Project: "proj-1"}

func TestGetAgentCard_Authz(t *testing.T) {
	t.Run("allowed checks agent:invoke on the agent with the binding's environment", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		internal, svc := newAuthzService(t, pdp)
		internal.EXPECT().GetAgentCard(mock.Anything, "ns-1", "triage-dev").Return(map[string]any{"name": "triage"}, nil)

		card, err := svc.GetAgentCard(testutil.AuthzContext(), "ns-1", "triage-dev")
		require.NoError(t, err)
		require.Equal(t, "triage", card["name"])
		require.Len(t, pdp.Captured, 1)
		testutil.RequireEvalRequest(t, pdp.Captured[0], "agent:invoke", "agent", "triage", projectHierarchy)
		require.Equal(t, "ns-1/dev", pdp.Captured[0].Context.Resource.Environment)
	})

	t.Run("denied", func(t *testing.T) {
		_, svc := newAuthzService(t, testutil.DenyPDP())

		_, err := svc.GetAgentCard(testutil.AuthzContext(), "ns-1", "triage-dev")
		require.ErrorIs(t, err, services.ErrForbidden)
	})

	t.Run("binding not found skips authz", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		_, svc := newAuthzService(t, pdp)

		_, err := svc.GetAgentCard(testutil.AuthzContext(), "ns-1", "nonexistent")
		require.ErrorIs(t, err, agenta2a.ErrAgentReleaseBindingNotFound)
		require.Empty(t, pdp.Captured)
	})
}

func TestInvoke_Authz(t *testing.T) {
	getTask := map[string]any{"jsonrpc": "2.0", "id": "1", "method": "GetTask", "params": map[string]any{"id": "t-1"}}

	t.Run("allowed checks agent:invoke and records the method and the task", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		internal, svc := newAuthzService(t, pdp)
		internal.EXPECT().Invoke(mock.Anything, "ns-1", "triage-dev", getTask).
			Return(map[string]any{"jsonrpc": "2.0", "id": "1", "result": map[string]any{}}, nil)

		ctx, data := audit.NewAuditContext(testutil.AuthzContext(), &audit.Resource{}, audit.RequestInfo{})
		_, err := svc.Invoke(ctx, "ns-1", "triage-dev", getTask)
		require.NoError(t, err)
		require.Len(t, pdp.Captured, 1)
		testutil.RequireEvalRequest(t, pdp.Captured[0], "agent:invoke", "agent", "triage", projectHierarchy)
		require.Equal(t, "ns-1/dev", pdp.Captured[0].Context.Resource.Environment)
		require.Equal(t, map[string]any{"method": "GetTask", "taskId": "t-1"}, data.Parameters)
	})

	// The message is what the caller wrote for the agent, so it stays out of the audit record.
	t.Run("a message is not recorded", func(t *testing.T) {
		_, svc := newAuthzService(t, testutil.DenyPDP())
		sendMessage := map[string]any{"jsonrpc": "2.0", "id": "2", "method": "SendMessage", "params": map[string]any{
			"message": map[string]any{"messageId": "m-1", "parts": []any{map[string]any{"text": "a secret"}}},
		}}

		ctx, data := audit.NewAuditContext(testutil.AuthzContext(), &audit.Resource{}, audit.RequestInfo{})
		_, err := svc.Invoke(ctx, "ns-1", "triage-dev", sendMessage)
		require.ErrorIs(t, err, services.ErrForbidden)
		require.Equal(t, map[string]any{"method": "SendMessage"}, data.Parameters)
	})

	t.Run("binding not found skips authz", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		_, svc := newAuthzService(t, pdp)

		_, err := svc.Invoke(testutil.AuthzContext(), "ns-1", "nonexistent", getTask)
		require.ErrorIs(t, err, agenta2a.ErrAgentReleaseBindingNotFound)
		require.Empty(t, pdp.Captured)
	})
}
