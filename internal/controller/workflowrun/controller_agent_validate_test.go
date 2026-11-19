// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package workflowrun

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	openchoreodevv1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
)

const (
	agentRunType     = "int-agent-type"
	agentRunAgent    = "int-agent"
	agentRunWorkflow = "agent-builder"
)

// agentRun returns a WorkflowRun of the given ClusterWorkflow with the given labels.
func agentRun(name, workflow string, runLabels map[string]string) *openchoreodevv1alpha1.WorkflowRun {
	return &openchoreodevv1alpha1.WorkflowRun{
		ObjectMeta: metav1.ObjectMeta{
			Name:       name,
			Namespace:  "default",
			Finalizers: []string{WorkflowRunCleanupFinalizer},
			Labels:     runLabels,
		},
		Spec: openchoreodevv1alpha1.WorkflowRunSpec{
			Workflow: openchoreodevv1alpha1.WorkflowRunConfig{
				Kind: openchoreodevv1alpha1.WorkflowRefKindClusterWorkflow, Name: workflow,
			},
		},
	}
}

// validateRun runs the reconcile that sets the pending condition and the one that
// validates the run, and returns the run's WorkflowCompleted condition.
func validateRun(ctx context.Context, nn types.NamespacedName) *metav1.Condition {
	r := &Reconciler{Client: k8sClient, Scheme: k8sClient.Scheme()}
	for range 2 {
		_, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: nn})
		Expect(err).NotTo(HaveOccurred())
	}
	run := &openchoreodevv1alpha1.WorkflowRun{}
	Expect(k8sClient.Get(ctx, nn, run)).To(Succeed())
	cond := meta.FindStatusCondition(run.Status.Conditions, string(ConditionWorkflowCompleted))
	Expect(cond).NotTo(BeNil())
	return cond
}

var _ = Describe("WorkflowRun validation of an agent build", Ordered, func() {
	ctx := context.Background()

	BeforeAll(func() {
		By("Creating a ClusterAgentType that allows two workflows, and an Agent that builds with one")
		Expect(k8sClient.Create(ctx, &openchoreodevv1alpha1.ClusterAgentType{
			ObjectMeta: metav1.ObjectMeta{Name: agentRunType},
			Spec: openchoreodevv1alpha1.ClusterAgentTypeSpec{
				WorkloadType: openchoreodevv1alpha1.AgentWorkloadTypeDeployment,
				AllowedWorkflows: []openchoreodevv1alpha1.ClusterWorkflowRef{
					{Kind: openchoreodevv1alpha1.ClusterWorkflowRefKindClusterWorkflow, Name: agentRunWorkflow},
					{Kind: openchoreodevv1alpha1.ClusterWorkflowRefKindClusterWorkflow, Name: "other-builder"},
				},
				Resources: []openchoreodevv1alpha1.AgentResourceTemplate{{
					ID: "deployment",
					Template: &runtime.RawExtension{Raw: []byte(
						`{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"${metadata.name}"}}`)},
				}},
			},
		})).To(Succeed())
		Expect(k8sClient.Create(ctx, &openchoreodevv1alpha1.Agent{
			ObjectMeta: metav1.ObjectMeta{Name: agentRunAgent, Namespace: "default"},
			Spec: openchoreodevv1alpha1.AgentSpec{
				Owner: openchoreodevv1alpha1.AgentOwner{ProjectName: "my-proj"},
				AgentType: openchoreodevv1alpha1.AgentTypeRef{
					Kind: openchoreodevv1alpha1.AgentTypeRefKindClusterAgentType, Name: agentRunType,
				},
				Workflow: &openchoreodevv1alpha1.ComponentWorkflowConfig{
					Kind: openchoreodevv1alpha1.WorkflowRefKindClusterWorkflow, Name: agentRunWorkflow,
				},
			},
		})).To(Succeed())
	})

	AfterAll(func() {
		_ = k8sClient.Delete(ctx, &openchoreodevv1alpha1.Agent{ObjectMeta: metav1.ObjectMeta{Name: agentRunAgent, Namespace: "default"}})
		_ = k8sClient.Delete(ctx, &openchoreodevv1alpha1.ClusterAgentType{ObjectMeta: metav1.ObjectMeta{Name: agentRunType}})
	})

	DescribeTable("refuses a run that cannot build the Agent",
		func(name, workflow string, runLabels map[string]string, message string) {
			nn := types.NamespacedName{Name: name, Namespace: "default"}
			Expect(k8sClient.Create(ctx, agentRun(name, workflow, runLabels))).To(Succeed())
			DeferCleanup(forceDelete, ctx, nn)

			cond := validateRun(ctx, nn)
			Expect(cond.Status).To(Equal(metav1.ConditionTrue))
			Expect(cond.Reason).To(Equal(string(ReasonAgentValidationFailed)))
			Expect(cond.Message).To(ContainSubstring(message))
		},
		Entry("with both the component and the agent label", "agent-run-both", agentRunWorkflow,
			map[string]string{"openchoreo.dev/project": "my-proj", "openchoreo.dev/component": agentRunAgent, "openchoreo.dev/agent": agentRunAgent},
			"cannot have both openchoreo.dev/component and openchoreo.dev/agent labels"),
		Entry("without the project label", "agent-run-no-project", agentRunWorkflow,
			map[string]string{"openchoreo.dev/agent": agentRunAgent},
			"must have both openchoreo.dev/project and openchoreo.dev/agent labels"),
		Entry("of an Agent that does not exist", "agent-run-missing", agentRunWorkflow,
			map[string]string{"openchoreo.dev/project": "my-proj", "openchoreo.dev/agent": "missing-agent"},
			`agent "missing-agent" not found`),
		Entry("of an Agent in another project", "agent-run-project", agentRunWorkflow,
			map[string]string{"openchoreo.dev/project": "other-proj", "openchoreo.dev/agent": agentRunAgent},
			`does not match agent "int-agent" owner project "my-proj"`),
		Entry("of a workflow that the type does not allow", "agent-run-not-allowed", "unknown-builder",
			map[string]string{"openchoreo.dev/project": "my-proj", "openchoreo.dev/agent": agentRunAgent},
			`workflow ClusterWorkflow/unknown-builder is not allowed for agent type "int-agent-type"`),
		Entry("of a workflow that is not the Agent's", "agent-run-other-workflow", "other-builder",
			map[string]string{"openchoreo.dev/project": "my-proj", "openchoreo.dev/agent": agentRunAgent},
			`agent "int-agent" is configured with workflow ClusterWorkflow/agent-builder`),
	)

	It("passes a run that builds the Agent with its workflow", func() {
		nn := types.NamespacedName{Name: "agent-run-valid", Namespace: "default"}
		Expect(k8sClient.Create(ctx, agentRun(nn.Name, agentRunWorkflow,
			map[string]string{"openchoreo.dev/project": "my-proj", "openchoreo.dev/agent": agentRunAgent}))).To(Succeed())
		DeferCleanup(forceDelete, ctx, nn)

		// Validation passes, so the run goes on to resolve its workflow, which does
		// not exist in this test.
		Expect(validateRun(ctx, nn).Reason).To(Equal(string(ReasonWorkflowFailed)))
	})
})
