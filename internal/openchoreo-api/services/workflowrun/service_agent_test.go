// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package workflowrun

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	ocLabels "github.com/openchoreo/openchoreo/internal/labels"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
	agentsvc "github.com/openchoreo/openchoreo/internal/openchoreo-api/services/agent"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/testutil"
)

// newBuiltAgent is an Agent that its build workflow, a ClusterWorkflow, writes the workload of.
func newBuiltAgent() *openchoreov1alpha1.Agent {
	agent := testutil.NewAgent(testNamespace, "support-desk", "triage")
	agent.Spec.Workload = nil
	agent.Spec.Workflow = &openchoreov1alpha1.ComponentWorkflowConfig{
		Kind:       openchoreov1alpha1.WorkflowRefKindClusterWorkflow,
		Name:       "dockerfile-builder",
		Parameters: &runtime.RawExtension{Raw: []byte(`{"repository":{"url":"https://example.com/repo"}}`)},
	}
	return agent
}

func TestTriggerAgentWorkflow(t *testing.T) {
	ctx := context.Background()

	t.Run("creates a run of the agent's workflow labeled with its project and the agent", func(t *testing.T) {
		svc := newService(t, newBuiltAgent(), testutil.NewClusterWorkflow("dockerfile-builder"))

		run, err := svc.TriggerAgentWorkflow(ctx, testNamespace, "triage")
		require.NoError(t, err)
		assert.Equal(t, workflowRunTypeMeta, run.TypeMeta)
		assert.Regexp(t, `^triage-run-[0-9a-f]{8}$`, run.Name)
		assert.Equal(t, map[string]string{
			ocLabels.LabelKeyProjectName: "support-desk",
			ocLabels.LabelKeyAgentName:   "triage",
		}, run.Labels)
		assert.Equal(t, openchoreov1alpha1.WorkflowRefKindClusterWorkflow, run.Spec.Workflow.Kind)
		assert.Equal(t, "dockerfile-builder", run.Spec.Workflow.Name)
		assert.JSONEq(t, `{"repository":{"url":"https://example.com/repo"}}`, string(run.Spec.Workflow.Parameters.Raw))

		stored := &openchoreov1alpha1.WorkflowRun{}
		require.NoError(t, svc.(*workflowRunService).k8sClient.Get(ctx, client.ObjectKey{Name: run.Name, Namespace: testNamespace}, stored))
		assert.NotContains(t, stored.Labels, ocLabels.LabelKeyComponentName)
	})

	t.Run("an omitted workflow kind is a ClusterWorkflow", func(t *testing.T) {
		agent := newBuiltAgent()
		agent.Spec.Workflow.Kind = ""
		svc := newService(t, agent, testutil.NewClusterWorkflow("dockerfile-builder"))

		run, err := svc.TriggerAgentWorkflow(ctx, testNamespace, "triage")
		require.NoError(t, err)
		assert.Equal(t, openchoreov1alpha1.WorkflowRefKindClusterWorkflow, run.Spec.Workflow.Kind)
	})

	t.Run("agent not found", func(t *testing.T) {
		svc := newService(t)

		_, err := svc.TriggerAgentWorkflow(ctx, testNamespace, "triage")
		require.ErrorIs(t, err, agentsvc.ErrAgentNotFound)
	})

	t.Run("an agent without spec.workflow is a validation error", func(t *testing.T) {
		agent := newBuiltAgent()
		agent.Spec.Workflow = nil
		svc := newService(t, agent)

		_, err := svc.TriggerAgentWorkflow(ctx, testNamespace, "triage")
		var vErr *services.ValidationError
		require.ErrorAs(t, err, &vErr)
		assert.Contains(t, vErr.Msg, "spec.workflow")
	})

	t.Run("workflow not found", func(t *testing.T) {
		svc := newService(t, newBuiltAgent())

		_, err := svc.TriggerAgentWorkflow(ctx, testNamespace, "triage")
		require.ErrorIs(t, err, ErrWorkflowNotFound)
	})
}

func TestUpdateWorkflowRun_AgentLabelIsImmutable(t *testing.T) {
	ctx := context.Background()
	existing := testutil.NewWorkflowRun(testNamespace, testWorkflowName, testRunName)
	existing.Labels = map[string]string{
		ocLabels.LabelKeyProjectName: "support-desk",
		ocLabels.LabelKeyAgentName:   "triage",
	}

	t.Run("rejects moving a build to another agent", func(t *testing.T) {
		svc := newService(t, existing.DeepCopy())

		update := testutil.NewWorkflowRun(testNamespace, testWorkflowName, testRunName)
		update.Labels = map[string]string{
			ocLabels.LabelKeyProjectName: "support-desk",
			ocLabels.LabelKeyAgentName:   "billing",
		}

		_, err := svc.UpdateWorkflowRun(ctx, testNamespace, update)
		var vErr *services.ValidationError
		require.ErrorAs(t, err, &vErr)
		assert.Contains(t, vErr.Msg, ocLabels.LabelKeyAgentName)
	})

	t.Run("an omitted agent label is carried over", func(t *testing.T) {
		svc := newService(t, existing.DeepCopy())

		update := testutil.NewWorkflowRun(testNamespace, testWorkflowName, testRunName)
		update.Annotations = map[string]string{"note": "updated"}

		result, err := svc.UpdateWorkflowRun(ctx, testNamespace, update)
		require.NoError(t, err)
		assert.Equal(t, "triage", result.Labels[ocLabels.LabelKeyAgentName])
		assert.Equal(t, "support-desk", result.Labels[ocLabels.LabelKeyProjectName])
	})
}
