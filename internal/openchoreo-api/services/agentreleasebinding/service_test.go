// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agentreleasebinding

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/controller-runtime/pkg/client"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/labels"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/testutil"
)

const (
	testNamespace = "test-ns"
	testProject   = "test-project"
	testAgent     = "triage"
	testEnv       = "development"
)

// newService creates a binding service with the agent that the bindings name.
func newService(t *testing.T, extra ...client.Object) Service {
	t.Helper()
	objs := make([]client.Object, 0, 1+len(extra))
	objs = append(objs, testutil.NewAgent(testNamespace, testProject, testAgent))
	objs = append(objs, extra...)
	return NewService(testutil.NewFakeClient(objs...), testutil.TestLogger())
}

func newBinding(name, env string) *openchoreov1alpha1.AgentReleaseBinding {
	return testutil.NewAgentReleaseBinding(testNamespace, testProject, testAgent, env, name)
}

func TestCreateAgentReleaseBinding(t *testing.T) {
	ctx := context.Background()

	t.Run("success", func(t *testing.T) {
		svc := newService(t)
		rb := newBinding("triage-development", testEnv)
		rb.Spec.ReleaseName = "triage-r1"

		result, err := svc.CreateAgentReleaseBinding(ctx, testNamespace, rb)
		require.NoError(t, err)
		assert.Equal(t, agentReleaseBindingTypeMeta, result.TypeMeta)
		assert.Equal(t, testNamespace, result.Namespace)
		assert.Equal(t, "triage-r1", result.Spec.ReleaseName)
		assert.Equal(t, testProject, result.Labels[labels.LabelKeyProjectName])
		assert.Equal(t, testAgent, result.Labels[labels.LabelKeyAgentName])
	})

	t.Run("nil input", func(t *testing.T) {
		svc := newService(t)

		_, err := svc.CreateAgentReleaseBinding(ctx, testNamespace, nil)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "cannot be nil")
	})

	t.Run("required fields", func(t *testing.T) {
		svc := newService(t)
		cases := map[string]func(rb *openchoreov1alpha1.AgentReleaseBinding){
			"metadata.name":          func(rb *openchoreov1alpha1.AgentReleaseBinding) { rb.Name = "" },
			"spec.owner.projectName": func(rb *openchoreov1alpha1.AgentReleaseBinding) { rb.Spec.Owner.ProjectName = "" },
			"spec.owner.agentName":   func(rb *openchoreov1alpha1.AgentReleaseBinding) { rb.Spec.Owner.AgentName = "" },
			"spec.environment":       func(rb *openchoreov1alpha1.AgentReleaseBinding) { rb.Spec.Environment = "" },
		}
		for field, unset := range cases {
			rb := newBinding("triage-development", testEnv)
			unset(rb)

			_, err := svc.CreateAgentReleaseBinding(ctx, testNamespace, rb)
			var validationErr *services.ValidationError
			require.ErrorAs(t, err, &validationErr, field)
			assert.Contains(t, validationErr.Msg, field)
		}
	})

	t.Run("agent not found", func(t *testing.T) {
		svc := NewService(testutil.NewFakeClient(), testutil.TestLogger())

		_, err := svc.CreateAgentReleaseBinding(ctx, testNamespace, newBinding("triage-development", testEnv))
		require.ErrorIs(t, err, ErrAgentNotFound)
	})

	t.Run("agent of another project", func(t *testing.T) {
		svc := NewService(testutil.NewFakeClient(
			testutil.NewAgent(testNamespace, "other-project", testAgent),
		), testutil.TestLogger())

		_, err := svc.CreateAgentReleaseBinding(ctx, testNamespace, newBinding("triage-development", testEnv))
		var validationErr *services.ValidationError
		require.ErrorAs(t, err, &validationErr)
		assert.Contains(t, validationErr.Msg, `belongs to project "other-project"`)
	})

	t.Run("already exists", func(t *testing.T) {
		svc := newService(t, newBinding("triage-development", testEnv))

		_, err := svc.CreateAgentReleaseBinding(ctx, testNamespace, newBinding("triage-development", testEnv))
		require.ErrorIs(t, err, ErrAgentReleaseBindingAlreadyExists)
	})

	t.Run("the agent already has a binding in the environment", func(t *testing.T) {
		svc := newService(t, newBinding("triage-dev", testEnv))

		_, err := svc.CreateAgentReleaseBinding(ctx, testNamespace, newBinding("triage-development", testEnv))
		require.ErrorIs(t, err, ErrEnvironmentAlreadyBound)
	})

	t.Run("a binding of another agent in the environment does not block", func(t *testing.T) {
		other := testutil.NewAgentReleaseBinding(testNamespace, testProject, "billing", testEnv, "billing-development")
		svc := newService(t, other)

		_, err := svc.CreateAgentReleaseBinding(ctx, testNamespace, newBinding("triage-development", testEnv))
		require.NoError(t, err)
	})

	t.Run("namespace overrides body namespace", func(t *testing.T) {
		svc := newService(t)
		rb := newBinding("triage-development", testEnv)
		rb.Namespace = "ignored"

		result, err := svc.CreateAgentReleaseBinding(ctx, testNamespace, rb)
		require.NoError(t, err)
		assert.Equal(t, testNamespace, result.Namespace)
	})
}

func TestUpdateAgentReleaseBinding(t *testing.T) {
	ctx := context.Background()

	t.Run("moves the binding to another release", func(t *testing.T) {
		existing := newBinding("triage-development", testEnv)
		existing.Spec.ReleaseName = "triage-r1"
		existing.Status.ObservedGeneration = 3
		svc := newService(t, existing)

		update := newBinding("triage-development", testEnv)
		update.Spec.ReleaseName = "triage-r2"

		result, err := svc.UpdateAgentReleaseBinding(ctx, testNamespace, update)
		require.NoError(t, err)
		assert.Equal(t, agentReleaseBindingTypeMeta, result.TypeMeta)
		assert.Equal(t, "triage-r2", result.Spec.ReleaseName)
		assert.Equal(t, testProject, result.Labels[labels.LabelKeyProjectName])
		assert.Equal(t, testAgent, result.Labels[labels.LabelKeyAgentName])
		assert.Equal(t, int64(3), result.Status.ObservedGeneration, "the stored status is kept")
	})

	t.Run("nil input", func(t *testing.T) {
		svc := newService(t)

		_, err := svc.UpdateAgentReleaseBinding(ctx, testNamespace, nil)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "cannot be nil")
	})

	t.Run("not found", func(t *testing.T) {
		svc := newService(t)

		_, err := svc.UpdateAgentReleaseBinding(ctx, testNamespace, newBinding("nonexistent", testEnv))
		require.ErrorIs(t, err, ErrAgentReleaseBindingNotFound)
	})

	t.Run("owner change rejected", func(t *testing.T) {
		svc := newService(t, newBinding("triage-development", testEnv))

		update := newBinding("triage-development", testEnv)
		update.Spec.Owner.AgentName = "billing"

		_, err := svc.UpdateAgentReleaseBinding(ctx, testNamespace, update)
		var validationErr *services.ValidationError
		require.ErrorAs(t, err, &validationErr)
		assert.Contains(t, validationErr.Msg, "spec.owner is immutable")
	})

	t.Run("environment change rejected", func(t *testing.T) {
		svc := newService(t, newBinding("triage-development", testEnv))

		_, err := svc.UpdateAgentReleaseBinding(ctx, testNamespace, newBinding("triage-development", "production"))
		var validationErr *services.ValidationError
		require.ErrorAs(t, err, &validationErr)
		assert.Contains(t, validationErr.Msg, "spec.environment is immutable")
	})
}

func TestListAgentReleaseBindings(t *testing.T) {
	ctx := context.Background()
	svc := newService(t,
		newBinding("triage-development", testEnv),
		newBinding("triage-production", "production"),
		testutil.NewAgentReleaseBinding(testNamespace, testProject, "billing", testEnv, "billing-development"),
	)

	t.Run("all bindings", func(t *testing.T) {
		result, err := svc.ListAgentReleaseBindings(ctx, testNamespace, "", services.ListOptions{})
		require.NoError(t, err)
		require.Len(t, result.Items, 3)
		for _, item := range result.Items {
			assert.Equal(t, agentReleaseBindingTypeMeta, item.TypeMeta)
		}
	})

	t.Run("filters by agent", func(t *testing.T) {
		result, err := svc.ListAgentReleaseBindings(ctx, testNamespace, testAgent, services.ListOptions{})
		require.NoError(t, err)
		require.Len(t, result.Items, 2)
		for _, item := range result.Items {
			assert.Equal(t, testAgent, item.Spec.Owner.AgentName)
		}
	})

	t.Run("invalid label selector", func(t *testing.T) {
		_, err := svc.ListAgentReleaseBindings(ctx, testNamespace, "", services.ListOptions{LabelSelector: "===invalid"})
		var validationErr *services.ValidationError
		require.ErrorAs(t, err, &validationErr)
	})
}

func TestGetAgentReleaseBinding(t *testing.T) {
	ctx := context.Background()
	svc := newService(t, newBinding("triage-development", testEnv))

	t.Run("found", func(t *testing.T) {
		result, err := svc.GetAgentReleaseBinding(ctx, testNamespace, "triage-development")
		require.NoError(t, err)
		assert.Equal(t, agentReleaseBindingTypeMeta, result.TypeMeta)
		assert.Equal(t, testEnv, result.Spec.Environment)
	})

	t.Run("not found", func(t *testing.T) {
		_, err := svc.GetAgentReleaseBinding(ctx, testNamespace, "nonexistent")
		require.ErrorIs(t, err, ErrAgentReleaseBindingNotFound)
	})
}

func TestDeleteAgentReleaseBinding(t *testing.T) {
	ctx := context.Background()

	t.Run("success", func(t *testing.T) {
		svc := newService(t, newBinding("triage-development", testEnv))

		require.NoError(t, svc.DeleteAgentReleaseBinding(ctx, testNamespace, "triage-development"))

		_, err := svc.GetAgentReleaseBinding(ctx, testNamespace, "triage-development")
		require.ErrorIs(t, err, ErrAgentReleaseBindingNotFound)
	})

	t.Run("not found", func(t *testing.T) {
		svc := newService(t)

		err := svc.DeleteAgentReleaseBinding(ctx, testNamespace, "nonexistent")
		require.ErrorIs(t, err, ErrAgentReleaseBindingNotFound)
	})
}
