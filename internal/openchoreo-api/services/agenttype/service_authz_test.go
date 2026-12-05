// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agenttype

import (
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	authzcore "github.com/openchoreo/openchoreo/internal/authz/core"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/agenttype/mocks"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/testutil"
)

const authzNamespace = "ns-a"

func newAuthzSvc(pdp *testutil.CapturingPDP, internal Service) Service {
	return &agentTypeServiceWithAuthz{
		internal: internal,
		authz:    testutil.NewTestAuthzChecker(pdp),
	}
}

func namespaceHierarchy() authzcore.ResourceHierarchy {
	return authzcore.ResourceHierarchy{Namespace: authzNamespace}
}

func TestGetAgentType_AuthzCheck(t *testing.T) {
	at := testutil.NewAgentType(authzNamespace, "my-at")

	t.Run("allowed", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		mockSvc := mocks.NewMockService(t)
		mockSvc.On("GetAgentType", mock.Anything, authzNamespace, "my-at").Return(at, nil)
		svc := newAuthzSvc(pdp, mockSvc)
		result, err := svc.GetAgentType(testutil.AuthzContext(), authzNamespace, "my-at")
		require.NoError(t, err)
		require.Equal(t, at, result)
		require.Len(t, pdp.Captured, 1)
		testutil.RequireEvalRequest(t, pdp.Captured[0], "agenttype:view", "agenttype", "my-at", namespaceHierarchy())
	})

	t.Run("denied", func(t *testing.T) {
		pdp := testutil.DenyPDP()
		mockSvc := mocks.NewMockService(t)
		svc := newAuthzSvc(pdp, mockSvc)
		_, err := svc.GetAgentType(testutil.AuthzContext(), authzNamespace, "my-at")
		require.ErrorIs(t, err, services.ErrForbidden)
	})
}

func TestListAgentTypes_AuthzCheck(t *testing.T) {
	items := []openchoreov1alpha1.AgentType{
		*testutil.NewAgentType(authzNamespace, "at-1"),
		*testutil.NewAgentType(authzNamespace, "at-2"),
	}

	t.Run("all allowed - per-item check request fields", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		mockSvc := mocks.NewMockService(t)
		mockSvc.On("ListAgentTypes", mock.Anything, authzNamespace, mock.Anything).Return(&services.ListResult[openchoreov1alpha1.AgentType]{Items: items}, nil)
		svc := newAuthzSvc(pdp, mockSvc)
		result, err := svc.ListAgentTypes(testutil.AuthzContext(), authzNamespace, services.ListOptions{Limit: 10})
		require.NoError(t, err)
		require.Len(t, result.Items, 2)
		require.Len(t, pdp.Captured, 2)
		testutil.RequireEvalRequest(t, pdp.Captured[0], "agenttype:view", "agenttype", "at-1", namespaceHierarchy())
		testutil.RequireEvalRequest(t, pdp.Captured[1], "agenttype:view", "agenttype", "at-2", namespaceHierarchy())
	})

	t.Run("all denied - empty result", func(t *testing.T) {
		pdp := testutil.DenyPDP()
		mockSvc := mocks.NewMockService(t)
		mockSvc.On("ListAgentTypes", mock.Anything, authzNamespace, mock.Anything).Return(&services.ListResult[openchoreov1alpha1.AgentType]{Items: items}, nil)
		svc := newAuthzSvc(pdp, mockSvc)
		result, err := svc.ListAgentTypes(testutil.AuthzContext(), authzNamespace, services.ListOptions{Limit: 10})
		require.NoError(t, err)
		require.Empty(t, result.Items)
	})
}
