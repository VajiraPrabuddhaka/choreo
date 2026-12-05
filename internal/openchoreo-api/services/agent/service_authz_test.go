// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	authzcore "github.com/openchoreo/openchoreo/internal/authz/core"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/agent/mocks"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/testutil"
)

const (
	authzNamespace = "ns-a"
	authzProject   = "proj-1"
)

func newAuthzSvc(pdp *testutil.CapturingPDP, internal Service) Service {
	return &agentServiceWithAuthz{
		internal: internal,
		authz:    testutil.NewTestAuthzChecker(pdp),
	}
}

func projectHierarchy() authzcore.ResourceHierarchy {
	return authzcore.ResourceHierarchy{
		Namespace: authzNamespace,
		Project:   authzProject,
	}
}

func newAgentFixture(name string) *openchoreov1alpha1.Agent {
	return testutil.NewAgent(authzNamespace, authzProject, name)
}

func TestCreateAgent_AuthzCheck(t *testing.T) {
	agent := newAgentFixture("my-agent")

	t.Run("allowed", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		mockSvc := mocks.NewMockService(t)
		mockSvc.On("CreateAgent", mock.Anything, authzNamespace, agent).Return(agent, nil)
		svc := newAuthzSvc(pdp, mockSvc)
		result, err := svc.CreateAgent(testutil.AuthzContext(), authzNamespace, agent)
		require.NoError(t, err)
		require.Equal(t, agent, result)
		require.Len(t, pdp.Captured, 1)
		testutil.RequireEvalRequest(t, pdp.Captured[0], "agent:create", "agent", "my-agent", projectHierarchy())
	})

	t.Run("denied", func(t *testing.T) {
		pdp := testutil.DenyPDP()
		mockSvc := mocks.NewMockService(t)
		svc := newAuthzSvc(pdp, mockSvc)
		_, err := svc.CreateAgent(testutil.AuthzContext(), authzNamespace, agent)
		require.ErrorIs(t, err, services.ErrForbidden)
	})
}

func TestUpdateAgent_AuthzCheck(t *testing.T) {
	agent := newAgentFixture("my-agent")

	t.Run("allowed", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		mockSvc := mocks.NewMockService(t)
		mockSvc.On("GetAgent", mock.Anything, authzNamespace, "my-agent").Return(agent, nil)
		mockSvc.On("UpdateAgent", mock.Anything, authzNamespace, agent).Return(agent, nil)
		svc := newAuthzSvc(pdp, mockSvc)
		result, err := svc.UpdateAgent(testutil.AuthzContext(), authzNamespace, agent)
		require.NoError(t, err)
		require.Equal(t, agent, result)
		require.Len(t, pdp.Captured, 1)
		testutil.RequireEvalRequest(t, pdp.Captured[0], "agent:update", "agent", "my-agent", projectHierarchy())
	})

	t.Run("denied", func(t *testing.T) {
		pdp := testutil.DenyPDP()
		mockSvc := mocks.NewMockService(t)
		mockSvc.On("GetAgent", mock.Anything, authzNamespace, "my-agent").Return(agent, nil)
		svc := newAuthzSvc(pdp, mockSvc)
		_, err := svc.UpdateAgent(testutil.AuthzContext(), authzNamespace, agent)
		require.ErrorIs(t, err, services.ErrForbidden)
	})

	t.Run("checks the stored project, not the one in the request", func(t *testing.T) {
		claimed := newAgentFixture("my-agent")
		claimed.Spec.Owner.ProjectName = "project-the-caller-holds"

		pdp := testutil.AllowPDP()
		mockSvc := mocks.NewMockService(t)
		mockSvc.On("GetAgent", mock.Anything, authzNamespace, "my-agent").Return(agent, nil)
		mockSvc.On("UpdateAgent", mock.Anything, authzNamespace, claimed).Return(claimed, nil)
		svc := newAuthzSvc(pdp, mockSvc)

		_, err := svc.UpdateAgent(testutil.AuthzContext(), authzNamespace, claimed)
		require.NoError(t, err)
		require.Len(t, pdp.Captured, 1)
		require.Equal(t, authzProject, pdp.Captured[0].Resource.Hierarchy.Project)
	})
}

func TestGetAgent_AuthzCheck(t *testing.T) {
	agent := newAgentFixture("my-agent")

	t.Run("allowed", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		mockSvc := mocks.NewMockService(t)
		mockSvc.On("GetAgent", mock.Anything, authzNamespace, "my-agent").Return(agent, nil)
		svc := newAuthzSvc(pdp, mockSvc)
		result, err := svc.GetAgent(testutil.AuthzContext(), authzNamespace, "my-agent")
		require.NoError(t, err)
		require.Equal(t, agent, result)
		require.Len(t, pdp.Captured, 1)
		testutil.RequireEvalRequest(t, pdp.Captured[0], "agent:view", "agent", "my-agent", projectHierarchy())
	})

	t.Run("denied", func(t *testing.T) {
		pdp := testutil.DenyPDP()
		mockSvc := mocks.NewMockService(t)
		mockSvc.On("GetAgent", mock.Anything, authzNamespace, "my-agent").Return(agent, nil)
		svc := newAuthzSvc(pdp, mockSvc)
		_, err := svc.GetAgent(testutil.AuthzContext(), authzNamespace, "my-agent")
		require.ErrorIs(t, err, services.ErrForbidden)
	})

	t.Run("not found bypasses authz", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		mockSvc := mocks.NewMockService(t)
		mockSvc.On("GetAgent", mock.Anything, authzNamespace, "missing").Return(nil, ErrAgentNotFound)
		svc := newAuthzSvc(pdp, mockSvc)
		_, err := svc.GetAgent(testutil.AuthzContext(), authzNamespace, "missing")
		require.ErrorIs(t, err, ErrAgentNotFound)
		require.Empty(t, pdp.Captured, "PDP should not be queried when the agent is not found")
	})
}

func TestDeleteAgent_AuthzCheck(t *testing.T) {
	agent := newAgentFixture("my-agent")

	t.Run("allowed", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		mockSvc := mocks.NewMockService(t)
		mockSvc.On("GetAgent", mock.Anything, authzNamespace, "my-agent").Return(agent, nil)
		mockSvc.On("DeleteAgent", mock.Anything, authzNamespace, "my-agent").Return(nil)
		svc := newAuthzSvc(pdp, mockSvc)
		require.NoError(t, svc.DeleteAgent(testutil.AuthzContext(), authzNamespace, "my-agent"))
		require.Len(t, pdp.Captured, 1)
		testutil.RequireEvalRequest(t, pdp.Captured[0], "agent:delete", "agent", "my-agent", projectHierarchy())
	})

	t.Run("denied", func(t *testing.T) {
		pdp := testutil.DenyPDP()
		mockSvc := mocks.NewMockService(t)
		mockSvc.On("GetAgent", mock.Anything, authzNamespace, "my-agent").Return(agent, nil)
		svc := newAuthzSvc(pdp, mockSvc)
		err := svc.DeleteAgent(testutil.AuthzContext(), authzNamespace, "my-agent")
		require.ErrorIs(t, err, services.ErrForbidden)
	})

	t.Run("not found bypasses authz", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		mockSvc := mocks.NewMockService(t)
		mockSvc.On("GetAgent", mock.Anything, authzNamespace, "missing").Return(nil, ErrAgentNotFound)
		svc := newAuthzSvc(pdp, mockSvc)
		err := svc.DeleteAgent(testutil.AuthzContext(), authzNamespace, "missing")
		require.ErrorIs(t, err, ErrAgentNotFound)
		require.Empty(t, pdp.Captured)
	})
}

func TestListAgents_AuthzCheck(t *testing.T) {
	items := []openchoreov1alpha1.Agent{
		*newAgentFixture("a-1"),
		*newAgentFixture("a-2"),
	}

	t.Run("all allowed - per-item check request fields", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		mockSvc := mocks.NewMockService(t)
		mockSvc.On("ListAgents", mock.Anything, authzNamespace, "", mock.Anything).Return(&services.ListResult[openchoreov1alpha1.Agent]{Items: items}, nil)
		svc := newAuthzSvc(pdp, mockSvc)
		result, err := svc.ListAgents(testutil.AuthzContext(), authzNamespace, "", services.ListOptions{Limit: 10})
		require.NoError(t, err)
		require.Len(t, result.Items, 2)
		require.Len(t, pdp.Captured, 2)
		testutil.RequireEvalRequest(t, pdp.Captured[0], "agent:view", "agent", "a-1", projectHierarchy())
		testutil.RequireEvalRequest(t, pdp.Captured[1], "agent:view", "agent", "a-2", projectHierarchy())
	})

	t.Run("all denied - empty result", func(t *testing.T) {
		pdp := testutil.DenyPDP()
		mockSvc := mocks.NewMockService(t)
		mockSvc.On("ListAgents", mock.Anything, authzNamespace, "", mock.Anything).Return(&services.ListResult[openchoreov1alpha1.Agent]{Items: items}, nil)
		svc := newAuthzSvc(pdp, mockSvc)
		result, err := svc.ListAgents(testutil.AuthzContext(), authzNamespace, "", services.ListOptions{Limit: 10})
		require.NoError(t, err)
		require.Empty(t, result.Items)
	})
}
