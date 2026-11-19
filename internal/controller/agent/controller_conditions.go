// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/openchoreo/openchoreo/internal/controller"
)

const (
	// ConditionReady indicates that the Agent has been reconciled. With autoDeploy, its
	// latest AgentRelease is bound in the first environment. Without it, the Agent is
	// valid against its type.
	ConditionReady controller.ConditionType = "Ready"

	// ConditionFinalizing indicates that the Agent is being deleted.
	ConditionFinalizing controller.ConditionType = "Finalizing"
)

const (
	// ReasonReconciled indicates the Agent is valid. Used when autoDeploy is off.
	ReasonReconciled controller.ConditionReason = "Reconciled"

	// ReasonAgentReleaseReady indicates the latest AgentRelease is cut and bound in
	// the first environment. Used when autoDeploy is on.
	ReasonAgentReleaseReady controller.ConditionReason = "AgentReleaseReady"

	// ReasonAgentTypeNotFound indicates the AgentType or ClusterAgentType does not exist.
	ReasonAgentTypeNotFound controller.ConditionReason = "AgentTypeNotFound"

	// ReasonWorkflowNotAllowed indicates the workflow is not in the type's allowedWorkflows.
	ReasonWorkflowNotAllowed controller.ConditionReason = "WorkflowNotAllowed"

	// ReasonWorkflowNotFound indicates the workflow does not exist.
	ReasonWorkflowNotFound controller.ConditionReason = "WorkflowNotFound"

	// ReasonTraitNotFound indicates an embedded or attached trait does not exist.
	ReasonTraitNotFound controller.ConditionReason = "TraitNotFound"

	// ReasonWorkloadNotFound indicates the Agent has no workload: neither spec.workload
	// nor spec.workflow.
	ReasonWorkloadNotFound controller.ConditionReason = "WorkloadNotFound"

	// ReasonAwaitingBuild indicates the Agent builds through spec.workflow, and no build
	// has written its Workload yet.
	ReasonAwaitingBuild controller.ConditionReason = "AwaitingBuild"

	// ReasonSystemPromptNotResolved indicates the system prompt cannot be read from the
	// workload file that it names.
	ReasonSystemPromptNotResolved controller.ConditionReason = "SystemPromptNotResolved"

	// ReasonResourceNotFound indicates a model Resource does not exist.
	ReasonResourceNotFound controller.ConditionReason = "ResourceNotFound"

	// ReasonSkillNotPinned indicates a skill could not be pinned as an image with a
	// digest.
	ReasonSkillNotPinned controller.ConditionReason = "SkillNotPinned"

	// ReasonProjectNotFound indicates the Project does not exist.
	ReasonProjectNotFound controller.ConditionReason = "ProjectNotFound"

	// ReasonDeploymentPipelineNotFound indicates the Project's deployment pipeline does
	// not exist.
	ReasonDeploymentPipelineNotFound controller.ConditionReason = "DeploymentPipelineNotFound"

	// ReasonInvalidConfiguration indicates the Agent does not fit its type or project.
	ReasonInvalidConfiguration controller.ConditionReason = "InvalidConfiguration"

	// ReasonAutoDeployFailed indicates the AgentRelease or AgentReleaseBinding could not
	// be written.
	ReasonAutoDeployFailed controller.ConditionReason = "AutoDeployFailed"

	// ReasonFinalizing indicates the Agent is being deleted.
	ReasonFinalizing controller.ConditionReason = "Finalizing"
)

// NewAgentFinalizingCondition returns the condition of an Agent that is being deleted.
func NewAgentFinalizingCondition(generation int64) metav1.Condition {
	return controller.NewCondition(ConditionFinalizing, metav1.ConditionTrue, ReasonFinalizing,
		"Agent is finalizing", generation)
}
