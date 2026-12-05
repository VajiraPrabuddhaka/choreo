// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agentreleasebinding

import (
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	authzcore "github.com/openchoreo/openchoreo/internal/authz/core"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/agentreleasebinding/mocks"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/testutil"
)

const (
	authzNamespace = "ns-a"
	authzProject   = "proj-1"
	authzAgent     = "triage"
	authzEnv       = "dev"
)

// expectedEnvAttr is the Context.Resource.Environment value the authz wrapper
// attaches for a binding in authzEnv.
var expectedEnvAttr = authzNamespace + "/" + authzEnv

func newAuthzSvc(pdp *testutil.CapturingPDP, internal Service) Service {
	return &agentReleaseBindingServiceWithAuthz{
		internal: internal,
		authz:    testutil.NewTestAuthzChecker(pdp),
	}
}

func projectHierarchy() authzcore.ResourceHierarchy {
	return authzcore.ResourceHierarchy{Namespace: authzNamespace, Project: authzProject}
}

// newBindingFixture returns the binding "triage-dev" of authzAgent in authzEnv.
func newBindingFixture() *openchoreov1alpha1.AgentReleaseBinding {
	return testutil.NewAgentReleaseBinding(authzNamespace, authzProject, authzAgent, authzEnv, "triage-dev")
}

func TestCreateAgentReleaseBinding_AuthzCheck(t *testing.T) {
	rb := newBindingFixture()

	t.Run("allowed", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		mockSvc := mocks.NewMockService(t)
		mockSvc.On("CreateAgentReleaseBinding", mock.Anything, authzNamespace, rb).Return(rb, nil)
		svc := newAuthzSvc(pdp, mockSvc)
		result, err := svc.CreateAgentReleaseBinding(testutil.AuthzContext(), authzNamespace, rb)
		require.NoError(t, err)
		require.Equal(t, rb, result)
		require.Len(t, pdp.Captured, 1)
		testutil.RequireEvalRequest(t, pdp.Captured[0], "agentreleasebinding:create", "agentreleasebinding", "triage-dev", projectHierarchy())
		require.Equal(t, expectedEnvAttr, pdp.Captured[0].Context.Resource.Environment)
	})

	t.Run("denied", func(t *testing.T) {
		pdp := testutil.DenyPDP()
		mockSvc := mocks.NewMockService(t)
		svc := newAuthzSvc(pdp, mockSvc)
		_, err := svc.CreateAgentReleaseBinding(testutil.AuthzContext(), authzNamespace, rb)
		require.ErrorIs(t, err, services.ErrForbidden)
	})
}

func TestUpdateAgentReleaseBinding_AuthzCheck(t *testing.T) {
	stored := newBindingFixture()

	t.Run("allowed", func(t *testing.T) {
		update := newBindingFixture()
		update.Spec.ReleaseName = "triage-r2"

		pdp := testutil.AllowPDP()
		mockSvc := mocks.NewMockService(t)
		mockSvc.On("GetAgentReleaseBinding", mock.Anything, authzNamespace, "triage-dev").Return(stored, nil)
		mockSvc.On("UpdateAgentReleaseBinding", mock.Anything, authzNamespace, update).Return(update, nil)
		svc := newAuthzSvc(pdp, mockSvc)
		result, err := svc.UpdateAgentReleaseBinding(testutil.AuthzContext(), authzNamespace, update)
		require.NoError(t, err)
		require.Equal(t, update, result)
		require.Len(t, pdp.Captured, 1)
		testutil.RequireEvalRequest(t, pdp.Captured[0], "agentreleasebinding:update", "agentreleasebinding", "triage-dev", projectHierarchy())
		require.Equal(t, expectedEnvAttr, pdp.Captured[0].Context.Resource.Environment)
	})

	t.Run("checks the stored project and environment, not the ones in the request", func(t *testing.T) {
		claimed := newBindingFixture()
		claimed.Spec.Owner.ProjectName = "project-the-caller-holds"
		claimed.Spec.Environment = "env-the-caller-holds"

		pdp := testutil.AllowPDP()
		mockSvc := mocks.NewMockService(t)
		mockSvc.On("GetAgentReleaseBinding", mock.Anything, authzNamespace, "triage-dev").Return(stored, nil)
		mockSvc.On("UpdateAgentReleaseBinding", mock.Anything, authzNamespace, claimed).Return(claimed, nil)
		svc := newAuthzSvc(pdp, mockSvc)

		_, err := svc.UpdateAgentReleaseBinding(testutil.AuthzContext(), authzNamespace, claimed)
		require.NoError(t, err)
		require.Len(t, pdp.Captured, 1)
		require.Equal(t, authzProject, pdp.Captured[0].Resource.Hierarchy.Project)
		require.Equal(t, expectedEnvAttr, pdp.Captured[0].Context.Resource.Environment)
	})

	t.Run("denied", func(t *testing.T) {
		pdp := testutil.DenyPDP()
		mockSvc := mocks.NewMockService(t)
		mockSvc.On("GetAgentReleaseBinding", mock.Anything, authzNamespace, "triage-dev").Return(stored, nil)
		svc := newAuthzSvc(pdp, mockSvc)
		_, err := svc.UpdateAgentReleaseBinding(testutil.AuthzContext(), authzNamespace, newBindingFixture())
		require.ErrorIs(t, err, services.ErrForbidden)
	})
}

func TestGetAgentReleaseBinding_AuthzCheck(t *testing.T) {
	rb := newBindingFixture()

	t.Run("allowed", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		mockSvc := mocks.NewMockService(t)
		mockSvc.On("GetAgentReleaseBinding", mock.Anything, authzNamespace, "triage-dev").Return(rb, nil)
		svc := newAuthzSvc(pdp, mockSvc)
		result, err := svc.GetAgentReleaseBinding(testutil.AuthzContext(), authzNamespace, "triage-dev")
		require.NoError(t, err)
		require.Equal(t, rb, result)
		require.Len(t, pdp.Captured, 1)
		testutil.RequireEvalRequest(t, pdp.Captured[0], "agentreleasebinding:view", "agentreleasebinding", "triage-dev", projectHierarchy())
		require.Equal(t, expectedEnvAttr, pdp.Captured[0].Context.Resource.Environment)
	})

	t.Run("denied", func(t *testing.T) {
		pdp := testutil.DenyPDP()
		mockSvc := mocks.NewMockService(t)
		mockSvc.On("GetAgentReleaseBinding", mock.Anything, authzNamespace, "triage-dev").Return(rb, nil)
		svc := newAuthzSvc(pdp, mockSvc)
		_, err := svc.GetAgentReleaseBinding(testutil.AuthzContext(), authzNamespace, "triage-dev")
		require.ErrorIs(t, err, services.ErrForbidden)
	})

	t.Run("not found bypasses authz", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		mockSvc := mocks.NewMockService(t)
		mockSvc.On("GetAgentReleaseBinding", mock.Anything, authzNamespace, "missing").Return(nil, ErrAgentReleaseBindingNotFound)
		svc := newAuthzSvc(pdp, mockSvc)
		_, err := svc.GetAgentReleaseBinding(testutil.AuthzContext(), authzNamespace, "missing")
		require.ErrorIs(t, err, ErrAgentReleaseBindingNotFound)
		require.Empty(t, pdp.Captured)
	})
}

func TestDeleteAgentReleaseBinding_AuthzCheck(t *testing.T) {
	rb := newBindingFixture()

	t.Run("allowed", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		mockSvc := mocks.NewMockService(t)
		mockSvc.On("GetAgentReleaseBinding", mock.Anything, authzNamespace, "triage-dev").Return(rb, nil)
		mockSvc.On("DeleteAgentReleaseBinding", mock.Anything, authzNamespace, "triage-dev").Return(nil)
		svc := newAuthzSvc(pdp, mockSvc)
		require.NoError(t, svc.DeleteAgentReleaseBinding(testutil.AuthzContext(), authzNamespace, "triage-dev"))
		require.Len(t, pdp.Captured, 1)
		testutil.RequireEvalRequest(t, pdp.Captured[0], "agentreleasebinding:delete", "agentreleasebinding", "triage-dev", projectHierarchy())
		require.Equal(t, expectedEnvAttr, pdp.Captured[0].Context.Resource.Environment)
	})

	t.Run("denied", func(t *testing.T) {
		pdp := testutil.DenyPDP()
		mockSvc := mocks.NewMockService(t)
		mockSvc.On("GetAgentReleaseBinding", mock.Anything, authzNamespace, "triage-dev").Return(rb, nil)
		svc := newAuthzSvc(pdp, mockSvc)
		err := svc.DeleteAgentReleaseBinding(testutil.AuthzContext(), authzNamespace, "triage-dev")
		require.ErrorIs(t, err, services.ErrForbidden)
	})
}

func TestListAgentReleaseBindings_AuthzCheck(t *testing.T) {
	items := []openchoreov1alpha1.AgentReleaseBinding{
		*newBindingFixture(),
		*testutil.NewAgentReleaseBinding(authzNamespace, authzProject, authzAgent, "prod", "triage-prod"),
	}

	t.Run("all allowed - per-item check request fields", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		mockSvc := mocks.NewMockService(t)
		mockSvc.On("ListAgentReleaseBindings", mock.Anything, authzNamespace, authzAgent, mock.Anything).Return(&services.ListResult[openchoreov1alpha1.AgentReleaseBinding]{Items: items}, nil)
		svc := newAuthzSvc(pdp, mockSvc)
		result, err := svc.ListAgentReleaseBindings(testutil.AuthzContext(), authzNamespace, authzAgent, services.ListOptions{Limit: 10})
		require.NoError(t, err)
		require.Len(t, result.Items, 2)
		require.Len(t, pdp.Captured, 2)
		testutil.RequireEvalRequest(t, pdp.Captured[0], "agentreleasebinding:view", "agentreleasebinding", "triage-dev", projectHierarchy())
		require.Equal(t, expectedEnvAttr, pdp.Captured[0].Context.Resource.Environment)
		testutil.RequireEvalRequest(t, pdp.Captured[1], "agentreleasebinding:view", "agentreleasebinding", "triage-prod", projectHierarchy())
		require.Equal(t, authzNamespace+"/prod", pdp.Captured[1].Context.Resource.Environment)
	})

	t.Run("all denied - empty result", func(t *testing.T) {
		pdp := testutil.DenyPDP()
		mockSvc := mocks.NewMockService(t)
		mockSvc.On("ListAgentReleaseBindings", mock.Anything, authzNamespace, "", mock.Anything).Return(&services.ListResult[openchoreov1alpha1.AgentReleaseBinding]{Items: items}, nil)
		svc := newAuthzSvc(pdp, mockSvc)
		result, err := svc.ListAgentReleaseBindings(testutil.AuthzContext(), authzNamespace, "", services.ListOptions{Limit: 10})
		require.NoError(t, err)
		require.Empty(t, result.Items)
	})
}
