// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agenttype

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
)

func newAgentType(rule string) *openchoreov1alpha1.AgentType {
	return &openchoreov1alpha1.AgentType{
		ObjectMeta: metav1.ObjectMeta{Name: "agent-service", Namespace: "default"},
		Spec: openchoreov1alpha1.AgentTypeSpec{
			WorkloadType:         openchoreov1alpha1.AgentWorkloadTypeDeployment,
			PreRenderValidations: []openchoreov1alpha1.ValidationRule{{Rule: rule, Message: "m"}},
			Resources: []openchoreov1alpha1.AgentResourceTemplate{{
				ID: "deployment",
				Template: &runtime.RawExtension{Raw: []byte(
					`{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"${metadata.agentName}"}}`)},
			}},
		},
	}
}

func TestValidator(t *testing.T) {
	v := &Validator{}

	_, err := v.ValidateCreate(t.Context(), newAgentType(`${size(workspace.volumes) <= 20 && agent.systemPrompt != ""}`))
	require.NoError(t, err, "an AgentType that reads the agent context is admitted")

	_, err = v.ValidateUpdate(t.Context(), newAgentType("${true}"), newAgentType(`${agent.unknown == ""}`))
	require.Error(t, err, "an expression that reads an unknown field is refused")
	assert.Contains(t, err.Error(), "spec.preRenderValidations[0].rule")

	_, err = v.ValidateCreate(t.Context(), &openchoreov1alpha1.ClusterAgentType{})
	assert.Error(t, err, "another kind is refused")
}
