// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agentrelease

import (
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	authzcore "github.com/openchoreo/openchoreo/internal/authz/core"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/agentrelease/mocks"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/testutil"
)

const (
	authzNamespace = "ns-a"
	authzProject   = "proj-1"
)

func newAuthzSvc(pdp *testutil.CapturingPDP, internal Service) Service {
	return &agentReleaseServiceWithAuthz{
		internal: internal,
		authz:    testutil.NewTestAuthzChecker(pdp),
	}
}

func projectHierarchy() authzcore.ResourceHierarchy {
	return authzcore.ResourceHierarchy{Namespace: authzNamespace, Project: authzProject}
}

func TestGetAgentRelease_AuthzCheck(t *testing.T) {
	ar := testutil.NewAgentRelease(authzNamespace, authzProject, "triage", "triage-r1")

	t.Run("allowed", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		mockSvc := mocks.NewMockService(t)
		mockSvc.On("GetAgentRelease", mock.Anything, authzNamespace, "triage-r1").Return(ar, nil)
		svc := newAuthzSvc(pdp, mockSvc)
		result, err := svc.GetAgentRelease(testutil.AuthzContext(), authzNamespace, "triage-r1")
		require.NoError(t, err)
		require.Equal(t, ar, result)
		require.Len(t, pdp.Captured, 1)
		testutil.RequireEvalRequest(t, pdp.Captured[0], "agentrelease:view", "agentrelease", "triage-r1", projectHierarchy())
	})

	t.Run("denied", func(t *testing.T) {
		pdp := testutil.DenyPDP()
		mockSvc := mocks.NewMockService(t)
		mockSvc.On("GetAgentRelease", mock.Anything, authzNamespace, "triage-r1").Return(ar, nil)
		svc := newAuthzSvc(pdp, mockSvc)
		_, err := svc.GetAgentRelease(testutil.AuthzContext(), authzNamespace, "triage-r1")
		require.ErrorIs(t, err, services.ErrForbidden)
	})

	t.Run("not found bypasses authz", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		mockSvc := mocks.NewMockService(t)
		mockSvc.On("GetAgentRelease", mock.Anything, authzNamespace, "missing").Return(nil, ErrAgentReleaseNotFound)
		svc := newAuthzSvc(pdp, mockSvc)
		_, err := svc.GetAgentRelease(testutil.AuthzContext(), authzNamespace, "missing")
		require.ErrorIs(t, err, ErrAgentReleaseNotFound)
		require.Empty(t, pdp.Captured)
	})
}

func TestListAgentReleases_AuthzCheck(t *testing.T) {
	items := []openchoreov1alpha1.AgentRelease{
		*testutil.NewAgentRelease(authzNamespace, authzProject, "triage", "triage-r1"),
		*testutil.NewAgentRelease(authzNamespace, authzProject, "triage", "triage-r2"),
	}

	t.Run("all allowed - per-item check request fields", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		mockSvc := mocks.NewMockService(t)
		mockSvc.On("ListAgentReleases", mock.Anything, authzNamespace, "triage", mock.Anything).Return(&services.ListResult[openchoreov1alpha1.AgentRelease]{Items: items}, nil)
		svc := newAuthzSvc(pdp, mockSvc)
		result, err := svc.ListAgentReleases(testutil.AuthzContext(), authzNamespace, "triage", services.ListOptions{Limit: 10})
		require.NoError(t, err)
		require.Len(t, result.Items, 2)
		require.Len(t, pdp.Captured, 2)
		testutil.RequireEvalRequest(t, pdp.Captured[0], "agentrelease:view", "agentrelease", "triage-r1", projectHierarchy())
		testutil.RequireEvalRequest(t, pdp.Captured[1], "agentrelease:view", "agentrelease", "triage-r2", projectHierarchy())
	})

	t.Run("all denied - empty result", func(t *testing.T) {
		pdp := testutil.DenyPDP()
		mockSvc := mocks.NewMockService(t)
		mockSvc.On("ListAgentReleases", mock.Anything, authzNamespace, "", mock.Anything).Return(&services.ListResult[openchoreov1alpha1.AgentRelease]{Items: items}, nil)
		svc := newAuthzSvc(pdp, mockSvc)
		result, err := svc.ListAgentReleases(testutil.AuthzContext(), authzNamespace, "", services.ListOptions{Limit: 10})
		require.NoError(t, err)
		require.Empty(t, result.Items)
	})
}
