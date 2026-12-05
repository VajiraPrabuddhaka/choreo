// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package workflowrun_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	authz "github.com/openchoreo/openchoreo/internal/authz/core"
	authzmocks "github.com/openchoreo/openchoreo/internal/authz/core/mocks"
	ocLabels "github.com/openchoreo/openchoreo/internal/labels"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/models"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
	agentsvc "github.com/openchoreo/openchoreo/internal/openchoreo-api/services/agent"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/testutil"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/workflowrun"
	wfrmocks "github.com/openchoreo/openchoreo/internal/openchoreo-api/services/workflowrun/mocks"
)

const testAgentName = "triage"

// newAgentBuildRun is a build of an Agent: a run labeled with its project and the agent.
func newAgentBuildRun(name string) *openchoreov1alpha1.WorkflowRun {
	run := testutil.NewWorkflowRun(testNamespace, testWorkflowName, name)
	run.Labels = map[string]string{
		ocLabels.LabelKeyProjectName: testProjectName,
		ocLabels.LabelKeyAgentName:   testAgentName,
	}
	return run
}

// agentBuildHierarchy is where a build of an Agent is authorized: the project, as an Agent
// has no level of its own in the hierarchy.
var agentBuildHierarchy = authz.ResourceHierarchy{Namespace: testNamespace, Project: testProjectName}

func TestConstructHierarchyForAuthzCheck_AgentBuild(t *testing.T) {
	t.Run("project and agent labels give the project", func(t *testing.T) {
		h := workflowrun.ExportConstructHierarchy(testNamespace, map[string]string{
			ocLabels.LabelKeyProjectName: testProjectName,
			ocLabels.LabelKeyAgentName:   testAgentName,
		})
		assert.Equal(t, agentBuildHierarchy, h)
	})

	t.Run("an agent label without the project label falls back to namespace", func(t *testing.T) {
		h := workflowrun.ExportConstructHierarchy(testNamespace, map[string]string{
			ocLabels.LabelKeyAgentName: testAgentName,
		})
		assert.Equal(t, authz.ResourceHierarchy{Namespace: testNamespace}, h)
	})

	t.Run("a component label takes precedence over an agent label", func(t *testing.T) {
		h := workflowrun.ExportConstructHierarchy(testNamespace, map[string]string{
			ocLabels.LabelKeyProjectName:   testProjectName,
			ocLabels.LabelKeyComponentName: testComponentName,
			ocLabels.LabelKeyAgentName:     testAgentName,
		})
		assert.Equal(t, authz.ResourceHierarchy{
			Namespace: testNamespace, Project: testProjectName, Component: testComponentName,
		}, h)
	})
}

// A role bound at the project of an Agent sees its builds, their status, logs and events.
func TestAgentBuild_ReadsAreAuthorizedAtProject(t *testing.T) {
	run := newAgentBuildRun(testRunName)
	atProject := func(action string) any {
		return mock.MatchedBy(func(req *authz.EvaluateRequest) bool {
			return req.Action == action && req.Resource.Hierarchy == agentBuildHierarchy
		})
	}

	t.Run("get", func(t *testing.T) {
		mockSvc := wfrmocks.NewMockService(t)
		mockPDP := authzmocks.NewMockPDP(t)
		mockSvc.EXPECT().GetWorkflowRun(mock.Anything, testNamespace, testRunName).Return(run, nil)
		mockPDP.EXPECT().Evaluate(mock.Anything, atProject(authz.ActionViewWorkflowRun)).Return(allowDecision(), nil).Once()

		_, err := newAuthzService(t, mockSvc, mockPDP).GetWorkflowRun(ctxWithSubject(), testNamespace, testRunName)
		require.NoError(t, err)
	})

	t.Run("status", func(t *testing.T) {
		mockSvc := wfrmocks.NewMockService(t)
		mockPDP := authzmocks.NewMockPDP(t)
		mockSvc.EXPECT().GetWorkflowRun(mock.Anything, testNamespace, testRunName).Return(run, nil)
		mockPDP.EXPECT().Evaluate(mock.Anything, atProject(authz.ActionViewWorkflowRun)).Return(allowDecision(), nil).Once()
		mockSvc.EXPECT().GetWorkflowRunStatus(mock.Anything, testNamespace, testRunName).
			Return(&models.WorkflowRunStatusResponse{Status: "Succeeded"}, nil)

		_, err := newAuthzService(t, mockSvc, mockPDP).GetWorkflowRunStatus(ctxWithSubject(), testNamespace, testRunName)
		require.NoError(t, err)
	})

	t.Run("logs", func(t *testing.T) {
		mockSvc := wfrmocks.NewMockService(t)
		mockPDP := authzmocks.NewMockPDP(t)
		mockSvc.EXPECT().GetWorkflowRun(mock.Anything, testNamespace, testRunName).Return(run, nil)
		mockPDP.EXPECT().Evaluate(mock.Anything, atProject(authz.ActionViewWorkflowRun)).Return(allowDecision(), nil).Once()
		mockPDP.EXPECT().Evaluate(mock.Anything, atProject(authz.ActionViewLogs)).Return(allowDecision(), nil).Once()
		mockSvc.EXPECT().GetWorkflowRunLogs(mock.Anything, testNamespace, testRunName, "", (*int64)(nil)).
			Return([]models.WorkflowRunLogEntry{}, nil)

		_, err := newAuthzService(t, mockSvc, mockPDP).GetWorkflowRunLogs(ctxWithSubject(), testNamespace, testRunName, "", nil)
		require.NoError(t, err)
	})

	t.Run("events", func(t *testing.T) {
		mockSvc := wfrmocks.NewMockService(t)
		mockPDP := authzmocks.NewMockPDP(t)
		mockSvc.EXPECT().GetWorkflowRun(mock.Anything, testNamespace, testRunName).Return(run, nil)
		mockPDP.EXPECT().Evaluate(mock.Anything, atProject(authz.ActionViewWorkflowRun)).Return(allowDecision(), nil).Once()
		mockPDP.EXPECT().Evaluate(mock.Anything, atProject(authz.ActionViewEvents)).Return(allowDecision(), nil).Once()
		mockSvc.EXPECT().GetWorkflowRunEvents(mock.Anything, testNamespace, testRunName, "").
			Return([]models.WorkflowRunEventEntry{}, nil)

		_, err := newAuthzService(t, mockSvc, mockPDP).GetWorkflowRunEvents(ctxWithSubject(), testNamespace, testRunName, "")
		require.NoError(t, err)
	})

	t.Run("list", func(t *testing.T) {
		pdp := testutil.AllowPDP()
		mockSvc := wfrmocks.NewMockService(t)
		mockSvc.EXPECT().ListWorkflowRuns(mock.Anything, testNamespace, "", "", "", mock.Anything).
			Return(&services.ListResult[openchoreov1alpha1.WorkflowRun]{
				Items: []openchoreov1alpha1.WorkflowRun{*run},
			}, nil)

		svc := workflowrun.NewTestServiceWithAuthz(mockSvc, testutil.NewFakeClient(), pdp, testutil.TestLogger())
		result, err := svc.ListWorkflowRuns(ctxWithSubject(), testNamespace, "", "", "", services.ListOptions{Limit: 10})
		require.NoError(t, err)
		require.Len(t, result.Items, 1)
		require.NotEmpty(t, pdp.Captured)
		testutil.RequireEvalRequest(t, pdp.Captured[0],
			authz.ActionViewWorkflowRun, workflowrun.ExportResourceType, testRunName, agentBuildHierarchy)
	})
}

func TestTriggerAgentWorkflow_Authz(t *testing.T) {
	agent := testutil.NewAgent(testNamespace, testProjectName, testAgentName)
	agent.Spec.Workflow = &openchoreov1alpha1.ComponentWorkflowConfig{
		Kind: openchoreov1alpha1.WorkflowRefKindClusterWorkflow,
		Name: "dockerfile-builder",
	}

	t.Run("checks workflowrun:create at the agent's project with its workflow", func(t *testing.T) {
		mockSvc := wfrmocks.NewMockService(t)
		mockPDP := authzmocks.NewMockPDP(t)
		mockPDP.EXPECT().Evaluate(mock.Anything, mock.MatchedBy(func(req *authz.EvaluateRequest) bool {
			return req.Action == authz.ActionCreateWorkflowRun &&
				req.Resource.Type == workflowrun.ExportResourceType &&
				req.Resource.ID == testAgentName &&
				req.Resource.Hierarchy == agentBuildHierarchy &&
				req.Context.Resource.Workflow == "dockerfile-builder"
		})).Return(allowDecision(), nil).Once()
		created := newAgentBuildRun("triage-run-0123abcd")
		mockSvc.EXPECT().TriggerAgentWorkflow(mock.Anything, testNamespace, testAgentName).Return(created, nil)

		svc := workflowrun.NewTestServiceWithAuthz(mockSvc, testutil.NewFakeClient(agent), mockPDP, testutil.TestLogger())
		result, err := svc.TriggerAgentWorkflow(ctxWithSubject(), testNamespace, testAgentName)
		require.NoError(t, err)
		assert.Equal(t, created, result)
	})

	t.Run("denied returns forbidden without delegating", func(t *testing.T) {
		mockSvc := wfrmocks.NewMockService(t)
		mockPDP := authzmocks.NewMockPDP(t)
		mockPDP.EXPECT().Evaluate(mock.Anything, mock.Anything).Return(denyDecision(), nil)

		svc := workflowrun.NewTestServiceWithAuthz(mockSvc, testutil.NewFakeClient(agent), mockPDP, testutil.TestLogger())
		_, err := svc.TriggerAgentWorkflow(ctxWithSubject(), testNamespace, testAgentName)
		require.ErrorIs(t, err, services.ErrForbidden)
	})

	t.Run("missing agent returns ErrAgentNotFound without calling PDP", func(t *testing.T) {
		mockSvc := wfrmocks.NewMockService(t)
		mockPDP := authzmocks.NewMockPDP(t)

		svc := workflowrun.NewTestServiceWithAuthz(mockSvc, testutil.NewFakeClient(), mockPDP, testutil.TestLogger())
		_, err := svc.TriggerAgentWorkflow(ctxWithSubject(), testNamespace, testAgentName)
		require.ErrorIs(t, err, agentsvc.ErrAgentNotFound)
	})
}
