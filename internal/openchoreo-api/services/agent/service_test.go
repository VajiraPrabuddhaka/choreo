// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/controller-runtime/pkg/client"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/labels"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
	projectsvc "github.com/openchoreo/openchoreo/internal/openchoreo-api/services/project"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/testutil"
)

const (
	testNamespace = "test-ns"
	testProject   = "test-project"
)

// newService creates an Agent service plus the project fixture it depends on
// for the project-existence check on Create / List.
func newService(t *testing.T, extra ...client.Object) Service {
	t.Helper()
	objs := make([]client.Object, 0, 1+len(extra))
	objs = append(objs, testutil.NewProject(testNamespace, testProject))
	objs = append(objs, extra...)
	return NewService(testutil.NewFakeClient(objs...), testutil.TestLogger())
}

func TestCreateAgent(t *testing.T) {
	ctx := context.Background()

	t.Run("success", func(t *testing.T) {
		svc := newService(t)
		agent := testutil.NewAgent(testNamespace, testProject, "triage")

		result, err := svc.CreateAgent(ctx, testNamespace, agent)
		require.NoError(t, err)
		assert.Equal(t, agentTypeMeta, result.TypeMeta)
		assert.Equal(t, "triage", result.Name)
		assert.Equal(t, testNamespace, result.Namespace)
		assert.Equal(t, testProject, result.Labels[labels.LabelKeyProjectName])
	})

	t.Run("status from the request is dropped", func(t *testing.T) {
		svc := newService(t)
		agent := testutil.NewAgent(testNamespace, testProject, "triage")
		agent.Status.LatestRelease = &openchoreov1alpha1.LatestRelease{Name: "made-up"}

		result, err := svc.CreateAgent(ctx, testNamespace, agent)
		require.NoError(t, err)
		assert.Nil(t, result.Status.LatestRelease)
	})

	t.Run("nil input", func(t *testing.T) {
		svc := newService(t)

		_, err := svc.CreateAgent(ctx, testNamespace, nil)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "cannot be nil")
	})

	t.Run("missing name", func(t *testing.T) {
		svc := newService(t)
		agent := testutil.NewAgent(testNamespace, testProject, "")

		_, err := svc.CreateAgent(ctx, testNamespace, agent)
		var validationErr *services.ValidationError
		require.ErrorAs(t, err, &validationErr)
		assert.Contains(t, validationErr.Msg, "metadata.name")
	})

	t.Run("missing project", func(t *testing.T) {
		svc := newService(t)
		agent := testutil.NewAgent(testNamespace, "", "triage")

		_, err := svc.CreateAgent(ctx, testNamespace, agent)
		var validationErr *services.ValidationError
		require.ErrorAs(t, err, &validationErr)
		assert.Contains(t, validationErr.Msg, "spec.owner.projectName")
	})

	t.Run("project not found", func(t *testing.T) {
		svc := newService(t)
		agent := testutil.NewAgent(testNamespace, "missing-project", "triage")

		_, err := svc.CreateAgent(ctx, testNamespace, agent)
		require.ErrorIs(t, err, projectsvc.ErrProjectNotFound)
	})

	t.Run("already exists", func(t *testing.T) {
		svc := newService(t, testutil.NewAgent(testNamespace, testProject, "dup"))

		_, err := svc.CreateAgent(ctx, testNamespace, testutil.NewAgent(testNamespace, testProject, "dup"))
		require.ErrorIs(t, err, ErrAgentAlreadyExists)
	})

	t.Run("namespace overrides body namespace", func(t *testing.T) {
		svc := newService(t)
		agent := testutil.NewAgent("ignored", testProject, "triage")

		result, err := svc.CreateAgent(ctx, testNamespace, agent)
		require.NoError(t, err)
		assert.Equal(t, testNamespace, result.Namespace)
	})
}

func TestUpdateAgent(t *testing.T) {
	ctx := context.Background()

	t.Run("success", func(t *testing.T) {
		existing := testutil.NewAgent(testNamespace, testProject, "triage")
		existing.Status.LatestRelease = &openchoreov1alpha1.LatestRelease{Name: "triage-abc"}
		svc := newService(t, existing)

		update := testutil.NewAgent(testNamespace, testProject, "triage")
		update.Labels = map[string]string{"team": "support"}
		update.Spec.SystemPrompt = &openchoreov1alpha1.AgentSystemPrompt{Value: "You triage tickets."}

		result, err := svc.UpdateAgent(ctx, testNamespace, update)
		require.NoError(t, err)
		assert.Equal(t, agentTypeMeta, result.TypeMeta)
		assert.Equal(t, "support", result.Labels["team"])
		assert.Equal(t, testProject, result.Labels[labels.LabelKeyProjectName])
		require.NotNil(t, result.Spec.SystemPrompt)
		assert.Equal(t, "You triage tickets.", result.Spec.SystemPrompt.Value)
		require.NotNil(t, result.Status.LatestRelease, "the stored status is kept")
		assert.Equal(t, "triage-abc", result.Status.LatestRelease.Name)
	})

	t.Run("nil input", func(t *testing.T) {
		svc := newService(t)

		_, err := svc.UpdateAgent(ctx, testNamespace, nil)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "cannot be nil")
	})

	t.Run("not found", func(t *testing.T) {
		svc := newService(t)

		_, err := svc.UpdateAgent(ctx, testNamespace, testutil.NewAgent(testNamespace, testProject, "nonexistent"))
		require.ErrorIs(t, err, ErrAgentNotFound)
	})

	t.Run("project reassignment rejected", func(t *testing.T) {
		svc := newService(t, testutil.NewAgent(testNamespace, testProject, "triage"))

		_, err := svc.UpdateAgent(ctx, testNamespace, testutil.NewAgent(testNamespace, "different-project", "triage"))
		var validationErr *services.ValidationError
		require.ErrorAs(t, err, &validationErr)
		assert.Contains(t, validationErr.Msg, "immutable")
	})
}

func TestListAgents(t *testing.T) {
	ctx := context.Background()

	t.Run("success with items", func(t *testing.T) {
		svc := newService(t,
			testutil.NewAgent(testNamespace, testProject, "a-1"),
			testutil.NewAgent(testNamespace, testProject, "a-2"))

		result, err := svc.ListAgents(ctx, testNamespace, "", services.ListOptions{})
		require.NoError(t, err)
		assert.Len(t, result.Items, 2)
		for _, item := range result.Items {
			assert.Equal(t, agentTypeMeta, item.TypeMeta)
		}
	})

	t.Run("filters by project", func(t *testing.T) {
		svc := newService(t,
			testutil.NewProject(testNamespace, "other-project"),
			testutil.NewAgent(testNamespace, testProject, "a-mine"),
			testutil.NewAgent(testNamespace, "other-project", "a-other"))

		result, err := svc.ListAgents(ctx, testNamespace, testProject, services.ListOptions{})
		require.NoError(t, err)
		require.Len(t, result.Items, 1)
		assert.Equal(t, "a-mine", result.Items[0].Name)
	})

	t.Run("project filter rejects missing project", func(t *testing.T) {
		svc := newService(t)

		_, err := svc.ListAgents(ctx, testNamespace, "missing", services.ListOptions{})
		require.ErrorIs(t, err, projectsvc.ErrProjectNotFound)
	})

	t.Run("empty list", func(t *testing.T) {
		svc := newService(t)

		result, err := svc.ListAgents(ctx, testNamespace, "", services.ListOptions{})
		require.NoError(t, err)
		assert.Empty(t, result.Items)
	})

	t.Run("invalid label selector", func(t *testing.T) {
		svc := newService(t)

		_, err := svc.ListAgents(ctx, testNamespace, "", services.ListOptions{LabelSelector: "===invalid"})
		var validationErr *services.ValidationError
		require.ErrorAs(t, err, &validationErr)
	})
}

func TestGetAgent(t *testing.T) {
	ctx := context.Background()

	t.Run("found", func(t *testing.T) {
		svc := newService(t, testutil.NewAgent(testNamespace, testProject, "triage"))

		result, err := svc.GetAgent(ctx, testNamespace, "triage")
		require.NoError(t, err)
		assert.Equal(t, agentTypeMeta, result.TypeMeta)
		assert.Equal(t, "triage", result.Name)
	})

	t.Run("not found", func(t *testing.T) {
		svc := newService(t)

		_, err := svc.GetAgent(ctx, testNamespace, "nonexistent")
		require.ErrorIs(t, err, ErrAgentNotFound)
	})
}

func TestDeleteAgent(t *testing.T) {
	ctx := context.Background()

	t.Run("success", func(t *testing.T) {
		svc := newService(t, testutil.NewAgent(testNamespace, testProject, "triage"))

		require.NoError(t, svc.DeleteAgent(ctx, testNamespace, "triage"))

		_, err := svc.GetAgent(ctx, testNamespace, "triage")
		require.ErrorIs(t, err, ErrAgentNotFound)
	})

	t.Run("not found", func(t *testing.T) {
		svc := newService(t)

		err := svc.DeleteAgent(ctx, testNamespace, "nonexistent")
		require.ErrorIs(t, err, ErrAgentNotFound)
	})
}
