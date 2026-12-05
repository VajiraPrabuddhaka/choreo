// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package k8sresources_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	authzcore "github.com/openchoreo/openchoreo/internal/authz/core"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/models"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/k8sresources"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/k8sresources/mocks"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/testutil"
)

func newAuthzSvcWithRB(t *testing.T, pdp authzcore.PDP) (*mocks.MockService, k8sresources.Service) {
	t.Helper()
	rb := testutil.NewReleaseBinding("ns-1", "proj-1", "comp-1", "dev", "rb-1")
	fakeClient := testutil.NewFakeClient(rb)
	mockSvc := mocks.NewMockService(t)
	svc := k8sresources.NewTestServiceWithAuthz(mockSvc, fakeClient, pdp, testutil.TestLogger())
	return mockSvc, svc
}

// actionPDP records every request like CapturingPDP, but allows only the listed actions.
type actionPDP struct {
	testutil.CapturingPDP
	allowed []string
}

func (p *actionPDP) Evaluate(_ context.Context, req *authzcore.EvaluateRequest) (*authzcore.Decision, error) {
	p.Captured = append(p.Captured, req)
	return &authzcore.Decision{Decision: slices.Contains(p.allowed, req.Action), Context: &authzcore.DecisionContext{}}, nil
}

// --- GetResourceTree ---

func TestGetResourceTree_AuthzCheck(t *testing.T) {
	t.Run("allowed", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		mockSvc, svc := newAuthzSvcWithRB(t, pdp)
		expected := &k8sresources.K8sResourceTreeResult{}
		mockSvc.On("GetResourceTree", mock.Anything, "ns-1", "rb-1").Return(expected, nil)

		result, err := svc.GetResourceTree(testutil.AuthzContext(), "ns-1", "rb-1")
		require.NoError(t, err)
		require.Equal(t, expected, result)
		require.Len(t, pdp.Captured, 1)
		testutil.RequireEvalRequest(t, pdp.Captured[0],
			"releasebinding:view", "releasebinding", "rb-1",
			authzcore.ResourceHierarchy{Namespace: "ns-1", Project: "proj-1", Component: "comp-1"})
		require.Equal(t, "ns-1/dev", pdp.Captured[0].Context.Resource.Environment)
	})

	t.Run("denied", func(t *testing.T) {
		pdp := testutil.DenyPDP()
		_, svc := newAuthzSvcWithRB(t, pdp)

		_, err := svc.GetResourceTree(testutil.AuthzContext(), "ns-1", "rb-1")
		require.ErrorIs(t, err, services.ErrForbidden)
	})

	t.Run("release binding not found skips authz", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		_, svc := newAuthzSvcWithRB(t, pdp)

		_, err := svc.GetResourceTree(testutil.AuthzContext(), "ns-1", "nonexistent")
		require.ErrorIs(t, err, k8sresources.ErrReleaseBindingNotFound)
		require.Empty(t, pdp.Captured)
	})

	t.Run("pdp error propagates", func(t *testing.T) {
		pdpErr := errors.New("pdp unavailable")
		pdp := testutil.ErrorPDP(pdpErr)
		_, svc := newAuthzSvcWithRB(t, pdp)

		_, err := svc.GetResourceTree(testutil.AuthzContext(), "ns-1", "rb-1")
		require.Error(t, err)
		require.NotErrorIs(t, err, k8sresources.ErrReleaseBindingNotFound)
	})
}

// --- GetResourceEvents ---

func TestGetResourceEvents_AuthzCheck(t *testing.T) {
	t.Run("allowed", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		mockSvc, svc := newAuthzSvcWithRB(t, pdp)
		expected := &models.ResourceEventsResponse{Events: []models.ResourceEvent{{Reason: "Scheduled"}}}
		mockSvc.On("GetResourceEvents", mock.Anything, "ns-1", "rb-1", "apps", "v1", "Deployment", "web").
			Return(expected, nil)

		result, err := svc.GetResourceEvents(testutil.AuthzContext(), "ns-1", "rb-1", "apps", "v1", "Deployment", "web")
		require.NoError(t, err)
		require.Equal(t, expected, result)
		require.Len(t, pdp.Captured, 2)
		testutil.RequireEvalRequest(t, pdp.Captured[0],
			"releasebinding:view", "releasebinding", "rb-1",
			authzcore.ResourceHierarchy{Namespace: "ns-1", Project: "proj-1", Component: "comp-1"})
		require.Equal(t, "ns-1/dev", pdp.Captured[0].Context.Resource.Environment)
		testutil.RequireEvalRequest(t, pdp.Captured[1],
			"events:view", "component", "comp-1",
			authzcore.ResourceHierarchy{Namespace: "ns-1", Project: "proj-1", Component: "comp-1"})
		require.Equal(t, "ns-1/dev", pdp.Captured[1].Context.Resource.Environment)
	})

	t.Run("denied", func(t *testing.T) {
		pdp := testutil.DenyPDP()
		_, svc := newAuthzSvcWithRB(t, pdp)

		_, err := svc.GetResourceEvents(testutil.AuthzContext(), "ns-1", "rb-1", "apps", "v1", "Deployment", "web")
		require.ErrorIs(t, err, services.ErrForbidden)
	})

	// releasebinding:view alone used to be enough to read events.
	t.Run("denied without events:view", func(t *testing.T) {
		pdp := &actionPDP{allowed: []string{"releasebinding:view"}}
		_, svc := newAuthzSvcWithRB(t, pdp)

		_, err := svc.GetResourceEvents(testutil.AuthzContext(), "ns-1", "rb-1", "apps", "v1", "Deployment", "web")
		require.ErrorIs(t, err, services.ErrForbidden)
		require.Len(t, pdp.Captured, 2)
		require.Equal(t, "events:view", pdp.Captured[1].Action)
	})

	t.Run("denied without releasebinding:view", func(t *testing.T) {
		pdp := &actionPDP{allowed: []string{"events:view"}}
		_, svc := newAuthzSvcWithRB(t, pdp)

		_, err := svc.GetResourceEvents(testutil.AuthzContext(), "ns-1", "rb-1", "apps", "v1", "Deployment", "web")
		require.ErrorIs(t, err, services.ErrForbidden)
		require.Len(t, pdp.Captured, 1, "events:view is not checked once the binding is denied")
	})

	t.Run("release binding not found skips authz", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		_, svc := newAuthzSvcWithRB(t, pdp)

		_, err := svc.GetResourceEvents(testutil.AuthzContext(), "ns-1", "nonexistent", "apps", "v1", "Deployment", "web")
		require.ErrorIs(t, err, k8sresources.ErrReleaseBindingNotFound)
		require.Empty(t, pdp.Captured)
	})
}

// --- GetResourceLogs ---

func TestGetResourceLogs_AuthzCheck(t *testing.T) {
	t.Run("allowed", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		mockSvc, svc := newAuthzSvcWithRB(t, pdp)
		expected := &models.ResourcePodLogsResponse{LogEntries: []models.PodLogEntry{{Log: "hello"}}}
		mockSvc.On("GetResourceLogs", mock.Anything, "ns-1", "rb-1", "pod-1", "", (*int64)(nil)).
			Return(expected, nil)

		result, err := svc.GetResourceLogs(testutil.AuthzContext(), "ns-1", "rb-1", "pod-1", "", nil)
		require.NoError(t, err)
		require.Equal(t, expected, result)
		require.Len(t, pdp.Captured, 2)
		testutil.RequireEvalRequest(t, pdp.Captured[0],
			"releasebinding:view", "releasebinding", "rb-1",
			authzcore.ResourceHierarchy{Namespace: "ns-1", Project: "proj-1", Component: "comp-1"})
		require.Equal(t, "ns-1/dev", pdp.Captured[0].Context.Resource.Environment)
		testutil.RequireEvalRequest(t, pdp.Captured[1],
			"logs:view", "component", "comp-1",
			authzcore.ResourceHierarchy{Namespace: "ns-1", Project: "proj-1", Component: "comp-1"})
		require.Equal(t, "ns-1/dev", pdp.Captured[1].Context.Resource.Environment)
	})

	t.Run("denied", func(t *testing.T) {
		pdp := testutil.DenyPDP()
		_, svc := newAuthzSvcWithRB(t, pdp)

		_, err := svc.GetResourceLogs(testutil.AuthzContext(), "ns-1", "rb-1", "pod-1", "", nil)
		require.ErrorIs(t, err, services.ErrForbidden)
	})

	// releasebinding:view alone used to be enough to read pod logs.
	t.Run("denied without logs:view", func(t *testing.T) {
		pdp := &actionPDP{allowed: []string{"releasebinding:view"}}
		_, svc := newAuthzSvcWithRB(t, pdp)

		_, err := svc.GetResourceLogs(testutil.AuthzContext(), "ns-1", "rb-1", "pod-1", "", nil)
		require.ErrorIs(t, err, services.ErrForbidden)
		require.Len(t, pdp.Captured, 2)
		require.Equal(t, "logs:view", pdp.Captured[1].Action)
	})

	t.Run("denied without releasebinding:view", func(t *testing.T) {
		pdp := &actionPDP{allowed: []string{"logs:view"}}
		_, svc := newAuthzSvcWithRB(t, pdp)

		_, err := svc.GetResourceLogs(testutil.AuthzContext(), "ns-1", "rb-1", "pod-1", "", nil)
		require.ErrorIs(t, err, services.ErrForbidden)
		require.Len(t, pdp.Captured, 1, "logs:view is not checked once the binding is denied")
	})

	t.Run("release binding not found skips authz", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		_, svc := newAuthzSvcWithRB(t, pdp)

		_, err := svc.GetResourceLogs(testutil.AuthzContext(), "ns-1", "nonexistent", "pod-1", "", nil)
		require.ErrorIs(t, err, k8sresources.ErrReleaseBindingNotFound)
		require.Empty(t, pdp.Captured)
	})

	t.Run("with sinceSeconds", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		mockSvc, svc := newAuthzSvcWithRB(t, pdp)
		since := int64(300)
		expected := &models.ResourcePodLogsResponse{LogEntries: []models.PodLogEntry{{Log: "recent"}}}
		mockSvc.On("GetResourceLogs", mock.Anything, "ns-1", "rb-1", "pod-1", "", &since).
			Return(expected, nil)

		result, err := svc.GetResourceLogs(testutil.AuthzContext(), "ns-1", "rb-1", "pod-1", "", &since)
		require.NoError(t, err)
		require.Equal(t, expected, result)
	})
}

// --- TriggerCronJob ---

func TestTriggerCronJob_AuthzCheck(t *testing.T) {
	t.Run("allowed", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		mockSvc, svc := newAuthzSvcWithRB(t, pdp)
		expected := &models.CronJobTriggerResponse{JobName: "job-1"}
		mockSvc.On("TriggerCronJob", mock.Anything, "ns-1", "rb-1", (*models.CronJobTriggerRequest)(nil)).
			Return(expected, nil)

		result, err := svc.TriggerCronJob(testutil.AuthzContext(), "ns-1", "rb-1", nil)
		require.NoError(t, err)
		require.Equal(t, expected, result)
		require.Len(t, pdp.Captured, 1)
		testutil.RequireEvalRequest(t, pdp.Captured[0],
			"releasebinding:update", "releasebinding", "rb-1",
			authzcore.ResourceHierarchy{Namespace: "ns-1", Project: "proj-1", Component: "comp-1"})
		require.Equal(t, "ns-1/dev", pdp.Captured[0].Context.Resource.Environment)
	})

	t.Run("denied", func(t *testing.T) {
		pdp := testutil.DenyPDP()
		_, svc := newAuthzSvcWithRB(t, pdp)

		_, err := svc.TriggerCronJob(testutil.AuthzContext(), "ns-1", "rb-1", nil)
		require.ErrorIs(t, err, services.ErrForbidden)
	})

	// Args ride on the same update action as a plain trigger; no extra check is made.
	t.Run("args use the same update action", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		mockSvc, svc := newAuthzSvcWithRB(t, pdp)
		overrides := &models.CronJobTriggerRequest{Args: []string{"--mode", "backfill"}}
		expected := &models.CronJobTriggerResponse{JobName: "job-1"}
		mockSvc.On("TriggerCronJob", mock.Anything, "ns-1", "rb-1", overrides).Return(expected, nil)

		result, err := svc.TriggerCronJob(testutil.AuthzContext(), "ns-1", "rb-1", overrides)
		require.NoError(t, err)
		require.Equal(t, expected, result)
		require.Len(t, pdp.Captured, 1)
		require.Equal(t, "releasebinding:update", pdp.Captured[0].Action)
	})

	t.Run("passes the binding's release line", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		rb := testutil.NewReleaseBinding("ns-1", "proj-1", "comp-1", "dev", "comp-1-next-dev")
		rb.Spec.Owner.ReleaseLine = "next"
		mockSvc := mocks.NewMockService(t)
		svc := k8sresources.NewTestServiceWithAuthz(mockSvc, testutil.NewFakeClient(rb), pdp, testutil.TestLogger())
		mockSvc.On("TriggerCronJob", mock.Anything, "ns-1", "comp-1-next-dev", (*models.CronJobTriggerRequest)(nil)).
			Return(&models.CronJobTriggerResponse{JobName: "job-1"}, nil)

		_, err := svc.TriggerCronJob(testutil.AuthzContext(), "ns-1", "comp-1-next-dev", nil)
		require.NoError(t, err)
		require.Len(t, pdp.Captured, 1)
		require.Equal(t, "next", pdp.Captured[0].Context.Resource.ReleaseLine)
	})

	t.Run("release binding not found skips authz", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		_, svc := newAuthzSvcWithRB(t, pdp)

		_, err := svc.TriggerCronJob(testutil.AuthzContext(), "ns-1", "nonexistent", nil)
		require.ErrorIs(t, err, k8sresources.ErrReleaseBindingNotFound)
		require.Empty(t, pdp.Captured)
	})
}

// --- Agent release bindings ---

func newAuthzSvcWithARB(t *testing.T, pdp authzcore.PDP) (*mocks.MockService, k8sresources.Service) {
	t.Helper()
	arb := testutil.NewAgentReleaseBinding("ns-1", "proj-1", "triage", "dev", "triage-dev")
	mockSvc := mocks.NewMockService(t)
	svc := k8sresources.NewTestServiceWithAuthz(mockSvc, testutil.NewFakeClient(arb), pdp, testutil.TestLogger())
	return mockSvc, svc
}

// An agent has no level of its own in the authz hierarchy, so every check names the project.
var agentProjectHierarchy = authzcore.ResourceHierarchy{Namespace: "ns-1", Project: "proj-1"}

func TestGetAgentResourceTree_AuthzCheck(t *testing.T) {
	t.Run("allowed", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		mockSvc, svc := newAuthzSvcWithARB(t, pdp)
		expected := &k8sresources.K8sResourceTreeResult{}
		mockSvc.On("GetAgentResourceTree", mock.Anything, "ns-1", "triage-dev").Return(expected, nil)

		result, err := svc.GetAgentResourceTree(testutil.AuthzContext(), "ns-1", "triage-dev")
		require.NoError(t, err)
		require.Equal(t, expected, result)
		require.Len(t, pdp.Captured, 1)
		testutil.RequireEvalRequest(t, pdp.Captured[0],
			"agentreleasebinding:view", "agentreleasebinding", "triage-dev", agentProjectHierarchy)
		require.Equal(t, "ns-1/dev", pdp.Captured[0].Context.Resource.Environment)
	})

	t.Run("denied", func(t *testing.T) {
		_, svc := newAuthzSvcWithARB(t, testutil.DenyPDP())

		_, err := svc.GetAgentResourceTree(testutil.AuthzContext(), "ns-1", "triage-dev")
		require.ErrorIs(t, err, services.ErrForbidden)
	})

	t.Run("agent release binding not found skips authz", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		_, svc := newAuthzSvcWithARB(t, pdp)

		_, err := svc.GetAgentResourceTree(testutil.AuthzContext(), "ns-1", "nonexistent")
		require.ErrorIs(t, err, k8sresources.ErrAgentReleaseBindingNotFound)
		require.Empty(t, pdp.Captured)
	})

	// A ReleaseBinding of the same name is not an agent release binding.
	t.Run("a release binding of the same name is not found", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		rb := testutil.NewReleaseBinding("ns-1", "proj-1", "triage", "dev", "triage-dev")
		svc := k8sresources.NewTestServiceWithAuthz(mocks.NewMockService(t), testutil.NewFakeClient(rb), pdp, testutil.TestLogger())

		_, err := svc.GetAgentResourceTree(testutil.AuthzContext(), "ns-1", "triage-dev")
		require.ErrorIs(t, err, k8sresources.ErrAgentReleaseBindingNotFound)
		require.Empty(t, pdp.Captured)
	})
}

func TestGetAgentResourceEvents_AuthzCheck(t *testing.T) {
	t.Run("allowed", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		mockSvc, svc := newAuthzSvcWithARB(t, pdp)
		expected := &models.ResourceEventsResponse{Events: []models.ResourceEvent{{Reason: "Scheduled"}}}
		mockSvc.On("GetAgentResourceEvents", mock.Anything, "ns-1", "triage-dev", "", "v1", "Pod", "triage-0").
			Return(expected, nil)

		result, err := svc.GetAgentResourceEvents(testutil.AuthzContext(), "ns-1", "triage-dev", "", "v1", "Pod", "triage-0")
		require.NoError(t, err)
		require.Equal(t, expected, result)
		require.Len(t, pdp.Captured, 2)
		testutil.RequireEvalRequest(t, pdp.Captured[0],
			"agentreleasebinding:view", "agentreleasebinding", "triage-dev", agentProjectHierarchy)
		testutil.RequireEvalRequest(t, pdp.Captured[1], "events:view", "agent", "triage", agentProjectHierarchy)
		require.Equal(t, "ns-1/dev", pdp.Captured[1].Context.Resource.Environment)
	})

	t.Run("denied without events:view", func(t *testing.T) {
		pdp := &actionPDP{allowed: []string{"agentreleasebinding:view"}}
		_, svc := newAuthzSvcWithARB(t, pdp)

		_, err := svc.GetAgentResourceEvents(testutil.AuthzContext(), "ns-1", "triage-dev", "", "v1", "Pod", "triage-0")
		require.ErrorIs(t, err, services.ErrForbidden)
		require.Len(t, pdp.Captured, 2)
		require.Equal(t, "events:view", pdp.Captured[1].Action)
	})

	t.Run("denied without agentreleasebinding:view", func(t *testing.T) {
		pdp := &actionPDP{allowed: []string{"events:view"}}
		_, svc := newAuthzSvcWithARB(t, pdp)

		_, err := svc.GetAgentResourceEvents(testutil.AuthzContext(), "ns-1", "triage-dev", "", "v1", "Pod", "triage-0")
		require.ErrorIs(t, err, services.ErrForbidden)
		require.Len(t, pdp.Captured, 1, "events:view is not checked once the binding is denied")
	})
}

func TestGetAgentResourceLogs_AuthzCheck(t *testing.T) {
	t.Run("allowed", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		mockSvc, svc := newAuthzSvcWithARB(t, pdp)
		expected := &models.ResourcePodLogsResponse{LogEntries: []models.PodLogEntry{{Log: "serving A2A"}}}
		mockSvc.On("GetAgentResourceLogs", mock.Anything, "ns-1", "triage-dev", "triage-0", "", (*int64)(nil)).
			Return(expected, nil)

		result, err := svc.GetAgentResourceLogs(testutil.AuthzContext(), "ns-1", "triage-dev", "triage-0", "", nil)
		require.NoError(t, err)
		require.Equal(t, expected, result)
		require.Len(t, pdp.Captured, 2)
		testutil.RequireEvalRequest(t, pdp.Captured[0],
			"agentreleasebinding:view", "agentreleasebinding", "triage-dev", agentProjectHierarchy)
		testutil.RequireEvalRequest(t, pdp.Captured[1], "logs:view", "agent", "triage", agentProjectHierarchy)
		require.Equal(t, "ns-1/dev", pdp.Captured[1].Context.Resource.Environment)
	})

	t.Run("denied without logs:view", func(t *testing.T) {
		pdp := &actionPDP{allowed: []string{"agentreleasebinding:view"}}
		_, svc := newAuthzSvcWithARB(t, pdp)

		_, err := svc.GetAgentResourceLogs(testutil.AuthzContext(), "ns-1", "triage-dev", "triage-0", "", nil)
		require.ErrorIs(t, err, services.ErrForbidden)
		require.Len(t, pdp.Captured, 2)
		require.Equal(t, "logs:view", pdp.Captured[1].Action)
	})

	t.Run("agent release binding not found skips authz", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		_, svc := newAuthzSvcWithARB(t, pdp)

		_, err := svc.GetAgentResourceLogs(testutil.AuthzContext(), "ns-1", "nonexistent", "triage-0", "", nil)
		require.ErrorIs(t, err, k8sresources.ErrAgentReleaseBindingNotFound)
		require.Empty(t, pdp.Captured)
	})
}
