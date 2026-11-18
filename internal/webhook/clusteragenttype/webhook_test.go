// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package clusteragenttype

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
)

func newClusterAgentType(readyWhen string) *openchoreov1alpha1.ClusterAgentType {
	return &openchoreov1alpha1.ClusterAgentType{
		ObjectMeta: metav1.ObjectMeta{Name: "agent-sandbox"},
		Spec: openchoreov1alpha1.ClusterAgentTypeSpec{
			WorkloadType: openchoreov1alpha1.AgentWorkloadTypeAgentSandbox,
			Traits: []openchoreov1alpha1.ClusterComponentTypeTrait{{
				Kind: openchoreov1alpha1.ClusterTraitRefKindClusterTrait, Name: "caller-grants", InstanceName: "callers",
			}},
			Resources: []openchoreov1alpha1.AgentResourceTemplate{{
				ID:        "pool",
				ReadyWhen: readyWhen,
				Template: &runtime.RawExtension{Raw: []byte(
					`{"apiVersion":"extensions.agents.x-k8s.io/v1beta1","kind":"SandboxWarmPool","metadata":{"name":"${metadata.name}"}}`)},
			}},
		},
	}
}

func TestValidator(t *testing.T) {
	v := &Validator{}

	_, err := v.ValidateCreate(t.Context(), newClusterAgentType(
		`${has(applied.pool.status) && applied.pool.status.?readyReplicas.orValue(0) >= 1}`))
	require.NoError(t, err)

	_, err = v.ValidateCreate(t.Context(), newClusterAgentType(`${agent.systemPrompt != ""}`))
	require.Error(t, err, "readyWhen cannot read the agent's entries")
	assert.Contains(t, err.Error(), "spec.resources[0].readyWhen")

	_, err = v.ValidateUpdate(t.Context(), newClusterAgentType("${true}"), newClusterAgentType(""))
	require.Error(t, err, "an agent-sandbox type needs a readyWhen")
	assert.Contains(t, err.Error(), "needs at least one resource with readyWhen")
}
