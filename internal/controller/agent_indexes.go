// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"context"
	"fmt"

	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
)

// Field indexes of the agent kinds, shared by the Agent and AgentReleaseBinding
// controllers.
const (
	// IndexKeyAgentReleaseOwner indexes AgentRelease by "projectName/agentName".
	IndexKeyAgentReleaseOwner = "agentrelease.spec.owner"

	// IndexKeyAgentReleaseBindingOwner indexes AgentReleaseBinding by "projectName/agentName".
	IndexKeyAgentReleaseBindingOwner = "agentreleasebinding.spec.owner"

	// IndexKeyAgentReleaseBindingOwnerEnv indexes AgentReleaseBinding by
	// "projectName/agentName/environment", the binding of one agent in one environment.
	IndexKeyAgentReleaseBindingOwnerEnv = "agentreleasebinding.spec.owner/environment"

	// IndexKeyWorkloadAgentOwner indexes Workload by "projectName/agentName", the
	// Workload that the build of an agent writes. A component's Workload has no key
	// here; the component controller indexes it by componentName.
	IndexKeyWorkloadAgentOwner = "workload.spec.owner.agentName"
)

// MakeAgentOwnerKey creates the index key of an agent's releases and bindings.
func MakeAgentOwnerKey(projectName, agentName string) string {
	return projectName + "/" + agentName
}

// MakeAgentReleaseBindingOwnerEnvKey creates the index key of an agent's binding in
// one environment.
func MakeAgentReleaseBindingOwnerEnvKey(projectName, agentName, environment string) string {
	return projectName + "/" + agentName + "/" + environment
}

// IndexAgentReleaseOwner extracts the owner key of an AgentRelease. Exported for
// fake-client tests so they can register the same indexer the production setup uses.
func IndexAgentReleaseOwner(obj client.Object) []string {
	ar := obj.(*openchoreov1alpha1.AgentRelease)
	if ar.Spec.Owner.ProjectName == "" || ar.Spec.Owner.AgentName == "" {
		return nil
	}
	return []string{MakeAgentOwnerKey(ar.Spec.Owner.ProjectName, ar.Spec.Owner.AgentName)}
}

// IndexAgentReleaseBindingOwner extracts the owner key of an AgentReleaseBinding.
func IndexAgentReleaseBindingOwner(obj client.Object) []string {
	b := obj.(*openchoreov1alpha1.AgentReleaseBinding)
	if b.Spec.Owner.ProjectName == "" || b.Spec.Owner.AgentName == "" {
		return nil
	}
	return []string{MakeAgentOwnerKey(b.Spec.Owner.ProjectName, b.Spec.Owner.AgentName)}
}

// IndexAgentReleaseBindingOwnerEnv extracts the owner and environment key of an
// AgentReleaseBinding.
func IndexAgentReleaseBindingOwnerEnv(obj client.Object) []string {
	b := obj.(*openchoreov1alpha1.AgentReleaseBinding)
	if b.Spec.Owner.ProjectName == "" || b.Spec.Owner.AgentName == "" || b.Spec.Environment == "" {
		return nil
	}
	return []string{MakeAgentReleaseBindingOwnerEnvKey(b.Spec.Owner.ProjectName, b.Spec.Owner.AgentName, b.Spec.Environment)}
}

// IndexWorkloadAgentOwner extracts the agent owner key of a Workload.
func IndexWorkloadAgentOwner(obj client.Object) []string {
	w := obj.(*openchoreov1alpha1.Workload)
	if w.Spec.Owner.ProjectName == "" || w.Spec.Owner.AgentName == "" {
		return nil
	}
	return []string{MakeAgentOwnerKey(w.Spec.Owner.ProjectName, w.Spec.Owner.AgentName)}
}

// setupAgentIndexes registers the field indexes of the agent kinds.
func setupAgentIndexes(ctx context.Context, mgr ctrl.Manager) error {
	indexer := mgr.GetFieldIndexer()
	if err := indexer.IndexField(ctx, &openchoreov1alpha1.AgentRelease{},
		IndexKeyAgentReleaseOwner, IndexAgentReleaseOwner); err != nil {
		return fmt.Errorf("failed to setup AgentRelease owner index: %w", err)
	}
	if err := indexer.IndexField(ctx, &openchoreov1alpha1.AgentReleaseBinding{},
		IndexKeyAgentReleaseBindingOwner, IndexAgentReleaseBindingOwner); err != nil {
		return fmt.Errorf("failed to setup AgentReleaseBinding owner index: %w", err)
	}
	if err := indexer.IndexField(ctx, &openchoreov1alpha1.AgentReleaseBinding{},
		IndexKeyAgentReleaseBindingOwnerEnv, IndexAgentReleaseBindingOwnerEnv); err != nil {
		return fmt.Errorf("failed to setup AgentReleaseBinding owner+env index: %w", err)
	}
	if err := indexer.IndexField(ctx, &openchoreov1alpha1.Workload{},
		IndexKeyWorkloadAgentOwner, IndexWorkloadAgentOwner); err != nil {
		return fmt.Errorf("failed to setup Workload agent owner index: %w", err)
	}
	return nil
}
