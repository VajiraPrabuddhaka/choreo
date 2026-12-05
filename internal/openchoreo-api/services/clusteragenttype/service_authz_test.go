// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package clusteragenttype

import (
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	authzcore "github.com/openchoreo/openchoreo/internal/authz/core"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/clusteragenttype/mocks"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/testutil"
)

func newAuthzSvc(pdp *testutil.CapturingPDP, internal Service) Service {
	return &clusterAgentTypeServiceWithAuthz{
		internal: internal,
		authz:    testutil.NewTestAuthzChecker(pdp),
	}
}

func TestGetClusterAgentType_AuthzCheck(t *testing.T) {
	cat := testutil.NewClusterAgentType("my-cat")

	t.Run("allowed", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		mockSvc := mocks.NewMockService(t)
		mockSvc.On("GetClusterAgentType", mock.Anything, "my-cat").Return(cat, nil)
		svc := newAuthzSvc(pdp, mockSvc)
		result, err := svc.GetClusterAgentType(testutil.AuthzContext(), "my-cat")
		require.NoError(t, err)
		require.Equal(t, cat, result)
		require.Len(t, pdp.Captured, 1)
		testutil.RequireEvalRequest(t, pdp.Captured[0], "clusteragenttype:view", "clusteragenttype", "my-cat", authzcore.ResourceHierarchy{})
	})

	t.Run("denied", func(t *testing.T) {
		pdp := testutil.DenyPDP()
		mockSvc := mocks.NewMockService(t)
		svc := newAuthzSvc(pdp, mockSvc)
		_, err := svc.GetClusterAgentType(testutil.AuthzContext(), "my-cat")
		require.ErrorIs(t, err, services.ErrForbidden)
	})
}

func TestListClusterAgentTypes_AuthzCheck(t *testing.T) {
	items := []openchoreov1alpha1.ClusterAgentType{
		*testutil.NewClusterAgentType("cat-1"),
		*testutil.NewClusterAgentType("cat-2"),
	}

	t.Run("all allowed - per-item check request fields", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		mockSvc := mocks.NewMockService(t)
		mockSvc.On("ListClusterAgentTypes", mock.Anything, mock.Anything).Return(&services.ListResult[openchoreov1alpha1.ClusterAgentType]{Items: items}, nil)
		svc := newAuthzSvc(pdp, mockSvc)
		result, err := svc.ListClusterAgentTypes(testutil.AuthzContext(), services.ListOptions{Limit: 10})
		require.NoError(t, err)
		require.Len(t, result.Items, 2)
		require.Len(t, pdp.Captured, 2)
		testutil.RequireEvalRequest(t, pdp.Captured[0], "clusteragenttype:view", "clusteragenttype", "cat-1", authzcore.ResourceHierarchy{})
		testutil.RequireEvalRequest(t, pdp.Captured[1], "clusteragenttype:view", "clusteragenttype", "cat-2", authzcore.ResourceHierarchy{})
	})

	t.Run("all denied - empty result", func(t *testing.T) {
		pdp := testutil.DenyPDP()
		mockSvc := mocks.NewMockService(t)
		mockSvc.On("ListClusterAgentTypes", mock.Anything, mock.Anything).Return(&services.ListResult[openchoreov1alpha1.ClusterAgentType]{Items: items}, nil)
		svc := newAuthzSvc(pdp, mockSvc)
		result, err := svc.ListClusterAgentTypes(testutil.AuthzContext(), services.ListOptions{Limit: 10})
		require.NoError(t, err)
		require.Empty(t, result.Items)
	})
}
