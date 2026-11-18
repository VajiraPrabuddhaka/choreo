// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agentreleasebinding

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/openchoreo/openchoreo/internal/controller"
)

const (
	// ConditionReleaseSynced indicates the RenderedRelease is written from the binding.
	ConditionReleaseSynced controller.ConditionType = "ReleaseSynced"

	// ConditionConnectionsResolved indicates the addresses of every endpoint
	// dependency are known.
	ConditionConnectionsResolved controller.ConditionType = "ConnectionsResolved"

	// ConditionResourceDependenciesReady indicates every Resource dependency is ready.
	ConditionResourceDependenciesReady controller.ConditionType = "ResourceDependenciesReady"

	// ConditionResourcesReady indicates the agent's objects are ready: every readyWhen
	// is true, and the other objects are healthy.
	ConditionResourcesReady controller.ConditionType = "ResourcesReady"

	// ConditionReady aggregates the conditions above.
	ConditionReady controller.ConditionType = "Ready"

	// ConditionFinalizing indicates the binding is being deleted.
	ConditionFinalizing controller.ConditionType = "Finalizing"
)

const (
	ReasonReleaseCreated controller.ConditionReason = "ReleaseCreated"
	ReasonReleaseSynced  controller.ConditionReason = "ReleaseSynced"
	ReasonResourcesReady controller.ConditionReason = "ResourcesReady"
	ReasonReady          controller.ConditionReason = "Ready"

	ReasonAgentReleaseNotFound        controller.ConditionReason = "AgentReleaseNotFound"
	ReasonInvalidReleaseConfiguration controller.ConditionReason = "InvalidReleaseConfiguration"
	ReasonEnvironmentNotFound         controller.ConditionReason = "EnvironmentNotFound"
	ReasonDataPlaneNotFound           controller.ConditionReason = "DataPlaneNotFound"
	ReasonAgentNotFound               controller.ConditionReason = "AgentNotFound"
	ReasonProjectNotFound             controller.ConditionReason = "ProjectNotFound"
	ReasonRenderingFailed             controller.ConditionReason = "RenderingFailed"

	ReasonReleaseOwnershipConflict controller.ConditionReason = "ReleaseOwnershipConflict"
	ReasonReleaseUpdateFailed      controller.ConditionReason = "ReleaseUpdateFailed"
	ReasonReleaseDeletionFailed    controller.ConditionReason = "ReleaseDeletionFailed"
	ReasonResourcesUndeployed      controller.ConditionReason = "ResourcesUndeployed"

	ReasonResourceApplyFailed  controller.ConditionReason = "ResourceApplyFailed"
	ReasonResourcesProgressing controller.ConditionReason = "ResourcesProgressing"
	ReasonReadyWhenNotMet      controller.ConditionReason = "ReadyWhenNotMet"

	ReasonAllConnectionsResolved controller.ConditionReason = "AllConnectionsResolved"
	ReasonConnectionsPending     controller.ConditionReason = "ConnectionsPending"
	ReasonNoConnections          controller.ConditionReason = "NoConnections"

	ReasonAllResourceDependenciesReady controller.ConditionReason = "AllResourceDependenciesReady"
	ReasonResourceDependenciesPending  controller.ConditionReason = "ResourceDependenciesPending"
	ReasonNoResourceDependencies       controller.ConditionReason = "NoResourceDependencies"

	ReasonFinalizing controller.ConditionReason = "Finalizing"
)

// NewFinalizingCondition returns the condition of a binding that is being deleted.
func NewFinalizingCondition(generation int64) metav1.Condition {
	return controller.NewCondition(ConditionFinalizing, metav1.ConditionTrue, ReasonFinalizing,
		"AgentReleaseBinding is finalizing", generation)
}
