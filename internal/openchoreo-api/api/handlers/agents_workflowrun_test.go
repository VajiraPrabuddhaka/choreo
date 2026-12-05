// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package handlers

import (
	"context"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	authzcore "github.com/openchoreo/openchoreo/internal/authz/core"
	ocLabels "github.com/openchoreo/openchoreo/internal/labels"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/api/gen"
	agentsvc "github.com/openchoreo/openchoreo/internal/openchoreo-api/services/agent"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/handlerservices"
	workflowrunsvc "github.com/openchoreo/openchoreo/internal/openchoreo-api/services/workflowrun"
)

// actionDenyPDP allows every action but the one it denies.
type actionDenyPDP struct {
	allowAllPDP
	denied string
}

func (p *actionDenyPDP) Evaluate(_ context.Context, req *authzcore.EvaluateRequest) (*authzcore.Decision, error) {
	return &authzcore.Decision{Decision: req.Action != p.denied, Context: &authzcore.DecisionContext{}}, nil
}

// newAgentBuildHandler wires the agent and workflow run services on one fake client.
func newAgentBuildHandler(t *testing.T, pdp authzcore.PDP, objects ...client.Object) *Handler {
	t.Helper()
	fakeClient := fake.NewClientBuilder().WithScheme(newTestScheme(t)).WithObjects(objects...).Build()
	return &Handler{
		services: &handlerservices.Services{
			AgentService:       agentsvc.NewServiceWithAuthz(fakeClient, pdp, slog.Default()),
			WorkflowRunService: workflowrunsvc.NewServiceWithAuthz(fakeClient, nil, nil, pdp, slog.Default()),
		},
		logger: slog.Default(),
	}
}

// builtAgent is the agent "triage", which a ClusterWorkflow builds.
func builtAgent() *openchoreov1alpha1.Agent {
	agent := testAgentObj("triage")
	agent.Spec.Workflow = &openchoreov1alpha1.ComponentWorkflowConfig{
		Kind: openchoreov1alpha1.WorkflowRefKindClusterWorkflow,
		Name: "dockerfile-builder",
	}
	return agent
}

func agentBuildRun(name, project, agent string) *openchoreov1alpha1.WorkflowRun {
	return &openchoreov1alpha1.WorkflowRun{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: testAgentNs,
			Labels: map[string]string{
				ocLabels.LabelKeyProjectName: project,
				ocLabels.LabelKeyAgentName:   agent,
			},
		},
		Spec: openchoreov1alpha1.WorkflowRunSpec{
			Workflow: openchoreov1alpha1.WorkflowRunConfig{
				Kind: openchoreov1alpha1.WorkflowRefKindClusterWorkflow,
				Name: "dockerfile-builder",
			},
		},
	}
}

func TestListAgentWorkflowRunsHandler(t *testing.T) {
	ctx := testContext()
	objects := []client.Object{
		builtAgent(),
		agentBuildRun("triage-build-01", testAgentProject, "triage"),
		agentBuildRun("billing-build-01", testAgentProject, "billing"),
		// Labeled with the agent but not its project, so it is not a build of it.
		agentBuildRun("triage-elsewhere", "other-project", "triage"),
		&openchoreov1alpha1.WorkflowRun{
			ObjectMeta: metav1.ObjectMeta{Name: "standalone", Namespace: testAgentNs},
			Spec:       openchoreov1alpha1.WorkflowRunSpec{Workflow: openchoreov1alpha1.WorkflowRunConfig{Name: "dockerfile-builder"}},
		},
	}

	t.Run("lists only the builds of the agent", func(t *testing.T) {
		h := newAgentBuildHandler(t, &allowAllPDP{}, objects...)

		resp, err := h.ListAgentWorkflowRuns(ctx, gen.ListAgentWorkflowRunsRequestObject{
			NamespaceName: testAgentNs, AgentName: "triage",
		})
		require.NoError(t, err)
		typed, ok := resp.(gen.ListAgentWorkflowRuns200JSONResponse)
		require.True(t, ok, "expected 200 response, got %T", resp)
		require.Len(t, typed.Items, 1)
		assert.Equal(t, "triage-build-01", typed.Items[0].Metadata.Name)
	})

	t.Run("a label selector narrows the builds further", func(t *testing.T) {
		h := newAgentBuildHandler(t, &allowAllPDP{}, objects...)

		resp, err := h.ListAgentWorkflowRuns(ctx, gen.ListAgentWorkflowRunsRequestObject{
			NamespaceName: testAgentNs, AgentName: "triage",
			Params: gen.ListAgentWorkflowRunsParams{LabelSelector: ptr.To("team=payments")},
		})
		require.NoError(t, err)
		typed, ok := resp.(gen.ListAgentWorkflowRuns200JSONResponse)
		require.True(t, ok, "expected 200 response, got %T", resp)
		assert.Empty(t, typed.Items)
	})

	t.Run("invalid label selector returns 400", func(t *testing.T) {
		h := newAgentBuildHandler(t, &allowAllPDP{}, objects...)

		resp, err := h.ListAgentWorkflowRuns(ctx, gen.ListAgentWorkflowRunsRequestObject{
			NamespaceName: testAgentNs, AgentName: "triage",
			Params: gen.ListAgentWorkflowRunsParams{LabelSelector: ptr.To("bad label!")},
		})
		require.NoError(t, err)
		assert.IsType(t, gen.ListAgentWorkflowRuns400JSONResponse{}, resp)
	})

	t.Run("agent not found returns 404", func(t *testing.T) {
		h := newAgentBuildHandler(t, &allowAllPDP{}, objects...)

		resp, err := h.ListAgentWorkflowRuns(ctx, gen.ListAgentWorkflowRunsRequestObject{
			NamespaceName: testAgentNs, AgentName: "missing",
		})
		require.NoError(t, err)
		assert.IsType(t, gen.ListAgentWorkflowRuns404JSONResponse{}, resp)
	})

	t.Run("without agent:view returns 403", func(t *testing.T) {
		h := newAgentBuildHandler(t, &actionDenyPDP{denied: authzcore.ActionViewAgent}, objects...)

		resp, err := h.ListAgentWorkflowRuns(ctx, gen.ListAgentWorkflowRunsRequestObject{
			NamespaceName: testAgentNs, AgentName: "triage",
		})
		require.NoError(t, err)
		assert.IsType(t, gen.ListAgentWorkflowRuns403JSONResponse{}, resp)
	})

	t.Run("without workflowrun:view lists nothing", func(t *testing.T) {
		h := newAgentBuildHandler(t, &actionDenyPDP{denied: authzcore.ActionViewWorkflowRun}, objects...)

		resp, err := h.ListAgentWorkflowRuns(ctx, gen.ListAgentWorkflowRunsRequestObject{
			NamespaceName: testAgentNs, AgentName: "triage",
		})
		require.NoError(t, err)
		typed, ok := resp.(gen.ListAgentWorkflowRuns200JSONResponse)
		require.True(t, ok, "expected 200 response, got %T", resp)
		assert.Empty(t, typed.Items)
	})
}

func TestCreateAgentWorkflowRunHandler(t *testing.T) {
	ctx := testContext()
	workflow := &openchoreov1alpha1.ClusterWorkflow{ObjectMeta: metav1.ObjectMeta{Name: "dockerfile-builder"}}

	t.Run("starts a build labeled with the project and the agent", func(t *testing.T) {
		h := newAgentBuildHandler(t, &allowAllPDP{}, builtAgent(), workflow)

		resp, err := h.CreateAgentWorkflowRun(ctx, gen.CreateAgentWorkflowRunRequestObject{
			NamespaceName: testAgentNs, AgentName: "triage",
		})
		require.NoError(t, err)
		typed, ok := resp.(gen.CreateAgentWorkflowRun201JSONResponse)
		require.True(t, ok, "expected 201 response, got %T", resp)
		require.NotNil(t, typed.Metadata.Labels)
		assert.Equal(t, map[string]string{
			ocLabels.LabelKeyProjectName: testAgentProject,
			ocLabels.LabelKeyAgentName:   "triage",
		}, *typed.Metadata.Labels)
		require.NotNil(t, typed.Spec)
		assert.Equal(t, "dockerfile-builder", typed.Spec.Workflow.Name)
	})

	t.Run("agent without spec.workflow returns 400", func(t *testing.T) {
		h := newAgentBuildHandler(t, &allowAllPDP{}, testAgentObj("triage"), workflow)

		resp, err := h.CreateAgentWorkflowRun(ctx, gen.CreateAgentWorkflowRunRequestObject{
			NamespaceName: testAgentNs, AgentName: "triage",
		})
		require.NoError(t, err)
		assert.IsType(t, gen.CreateAgentWorkflowRun400JSONResponse{}, resp)
	})

	t.Run("agent not found returns 404", func(t *testing.T) {
		h := newAgentBuildHandler(t, &allowAllPDP{}, workflow)

		resp, err := h.CreateAgentWorkflowRun(ctx, gen.CreateAgentWorkflowRunRequestObject{
			NamespaceName: testAgentNs, AgentName: "triage",
		})
		require.NoError(t, err)
		assert.IsType(t, gen.CreateAgentWorkflowRun404JSONResponse{}, resp)
	})

	t.Run("workflow not found returns 404", func(t *testing.T) {
		h := newAgentBuildHandler(t, &allowAllPDP{}, builtAgent())

		resp, err := h.CreateAgentWorkflowRun(ctx, gen.CreateAgentWorkflowRunRequestObject{
			NamespaceName: testAgentNs, AgentName: "triage",
		})
		require.NoError(t, err)
		assert.IsType(t, gen.CreateAgentWorkflowRun404JSONResponse{}, resp)
	})

	t.Run("without workflowrun:create returns 403", func(t *testing.T) {
		h := newAgentBuildHandler(t, &actionDenyPDP{denied: authzcore.ActionCreateWorkflowRun}, builtAgent(), workflow)

		resp, err := h.CreateAgentWorkflowRun(ctx, gen.CreateAgentWorkflowRunRequestObject{
			NamespaceName: testAgentNs, AgentName: "triage",
		})
		require.NoError(t, err)
		assert.IsType(t, gen.CreateAgentWorkflowRun403JSONResponse{}, resp)
	})
}
