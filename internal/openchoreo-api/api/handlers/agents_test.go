// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package handlers

import (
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
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/api/gen"
	agentsvc "github.com/openchoreo/openchoreo/internal/openchoreo-api/services/agent"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/handlerservices"
)

const (
	testAgentNs      = "test-ns"
	testAgentProject = "test-project"
)

func newAgentService(t *testing.T, objects []client.Object, pdp authzcore.PDP) agentsvc.Service {
	t.Helper()
	// Always include the test project so create/list project-existence checks succeed.
	bootstrap := make([]client.Object, 0, 1+len(objects))
	bootstrap = append(bootstrap,
		&openchoreov1alpha1.Project{
			ObjectMeta: metav1.ObjectMeta{Name: testAgentProject, Namespace: testAgentNs},
			Spec: openchoreov1alpha1.ProjectSpec{
				DeploymentPipelineRef: openchoreov1alpha1.DeploymentPipelineRef{Name: "default"},
			},
		},
	)
	bootstrap = append(bootstrap, objects...)

	fakeClient := fake.NewClientBuilder().
		WithScheme(newTestScheme(t)).
		WithObjects(bootstrap...).
		Build()
	return agentsvc.NewServiceWithAuthz(fakeClient, pdp, slog.Default())
}

func newHandlerWithAgentService(svc agentsvc.Service) *Handler {
	return &Handler{
		services: &handlerservices.Services{AgentService: svc},
		logger:   slog.Default(),
	}
}

func testAgentObj(name string) *openchoreov1alpha1.Agent {
	return &openchoreov1alpha1.Agent{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: testAgentNs},
		Spec: openchoreov1alpha1.AgentSpec{
			Owner: openchoreov1alpha1.AgentOwner{ProjectName: testAgentProject},
			AgentType: openchoreov1alpha1.AgentTypeRef{
				Kind: openchoreov1alpha1.AgentTypeRefKindAgentType,
				Name: "agent-service",
			},
		},
	}
}

func testAgentBody(name, project string) *gen.Agent {
	return &gen.Agent{
		Metadata: gen.ObjectMeta{Name: name},
		Spec: &gen.AgentSpec{
			Owner:     gen.AgentOwner{ProjectName: project},
			AgentType: gen.AgentTypeRef{Name: "agent-service"},
		},
	}
}

func TestListAgentsHandler(t *testing.T) {
	ctx := testContext()

	t.Run("success - returns items", func(t *testing.T) {
		h := newHandlerWithAgentService(newAgentService(t, []client.Object{testAgentObj("a-1")}, &allowAllPDP{}))

		resp, err := h.ListAgents(ctx, gen.ListAgentsRequestObject{NamespaceName: testAgentNs})
		require.NoError(t, err)
		typed, ok := resp.(gen.ListAgents200JSONResponse)
		require.True(t, ok, "expected 200 response, got %T", resp)
		require.Len(t, typed.Items, 1)
		assert.Equal(t, "a-1", typed.Items[0].Metadata.Name)
		require.NotNil(t, typed.Items[0].Kind)
		assert.Equal(t, "Agent", *typed.Items[0].Kind)
	})

	t.Run("filtered by project", func(t *testing.T) {
		h := newHandlerWithAgentService(newAgentService(t, []client.Object{testAgentObj("a-1")}, &allowAllPDP{}))

		resp, err := h.ListAgents(ctx, gen.ListAgentsRequestObject{
			NamespaceName: testAgentNs,
			Params:        gen.ListAgentsParams{Project: ptr.To(testAgentProject)},
		})
		require.NoError(t, err)
		typed, ok := resp.(gen.ListAgents200JSONResponse)
		require.True(t, ok, "expected 200 response, got %T", resp)
		require.Len(t, typed.Items, 1)
	})

	t.Run("project not found returns 404", func(t *testing.T) {
		h := newHandlerWithAgentService(newAgentService(t, nil, &allowAllPDP{}))

		resp, err := h.ListAgents(ctx, gen.ListAgentsRequestObject{
			NamespaceName: testAgentNs,
			Params:        gen.ListAgentsParams{Project: ptr.To("missing-project")},
		})
		require.NoError(t, err)
		assert.IsType(t, gen.ListAgents404JSONResponse{}, resp)
	})

	t.Run("validation error returns 400", func(t *testing.T) {
		h := newHandlerWithAgentService(newAgentService(t, nil, &allowAllPDP{}))

		resp, err := h.ListAgents(ctx, gen.ListAgentsRequestObject{
			NamespaceName: testAgentNs,
			Params:        gen.ListAgentsParams{LabelSelector: ptr.To("===invalid")},
		})
		require.NoError(t, err)
		assert.IsType(t, gen.ListAgents400JSONResponse{}, resp)
	})

	t.Run("unauthorized items filtered out", func(t *testing.T) {
		h := newHandlerWithAgentService(newAgentService(t, []client.Object{testAgentObj("a-1")}, &denyAllPDP{}))

		resp, err := h.ListAgents(ctx, gen.ListAgentsRequestObject{NamespaceName: testAgentNs})
		require.NoError(t, err)
		typed, ok := resp.(gen.ListAgents200JSONResponse)
		require.True(t, ok, "expected 200 response, got %T", resp)
		assert.Empty(t, typed.Items)
	})
}

func TestGetAgentHandler(t *testing.T) {
	ctx := testContext()

	t.Run("success", func(t *testing.T) {
		h := newHandlerWithAgentService(newAgentService(t, []client.Object{testAgentObj("a-1")}, &allowAllPDP{}))

		resp, err := h.GetAgent(ctx, gen.GetAgentRequestObject{NamespaceName: testAgentNs, AgentName: "a-1"})
		require.NoError(t, err)
		typed, ok := resp.(gen.GetAgent200JSONResponse)
		require.True(t, ok, "expected 200 response, got %T", resp)
		assert.Equal(t, "a-1", typed.Metadata.Name)
		assert.Equal(t, testAgentProject, typed.Spec.Owner.ProjectName)
	})

	t.Run("not found returns 404", func(t *testing.T) {
		h := newHandlerWithAgentService(newAgentService(t, nil, &allowAllPDP{}))

		resp, err := h.GetAgent(ctx, gen.GetAgentRequestObject{NamespaceName: testAgentNs, AgentName: "nonexistent"})
		require.NoError(t, err)
		assert.IsType(t, gen.GetAgent404JSONResponse{}, resp)
	})

	t.Run("forbidden returns 403", func(t *testing.T) {
		h := newHandlerWithAgentService(newAgentService(t, []client.Object{testAgentObj("a-1")}, &denyAllPDP{}))

		resp, err := h.GetAgent(ctx, gen.GetAgentRequestObject{NamespaceName: testAgentNs, AgentName: "a-1"})
		require.NoError(t, err)
		assert.IsType(t, gen.GetAgent403JSONResponse{}, resp)
	})
}

func TestCreateAgentHandler(t *testing.T) {
	ctx := testContext()

	t.Run("success", func(t *testing.T) {
		h := newHandlerWithAgentService(newAgentService(t, nil, &allowAllPDP{}))

		resp, err := h.CreateAgent(ctx, gen.CreateAgentRequestObject{
			NamespaceName: testAgentNs,
			Body:          testAgentBody("new-agent", testAgentProject),
		})
		require.NoError(t, err)
		typed, ok := resp.(gen.CreateAgent201JSONResponse)
		require.True(t, ok, "expected 201 response, got %T", resp)
		assert.Equal(t, "new-agent", typed.Metadata.Name)
	})

	t.Run("nil body returns 400", func(t *testing.T) {
		h := newHandlerWithAgentService(newAgentService(t, nil, &allowAllPDP{}))

		resp, err := h.CreateAgent(ctx, gen.CreateAgentRequestObject{NamespaceName: testAgentNs})
		require.NoError(t, err)
		assert.IsType(t, gen.CreateAgent400JSONResponse{}, resp)
	})

	t.Run("missing project returns 400", func(t *testing.T) {
		h := newHandlerWithAgentService(newAgentService(t, nil, &allowAllPDP{}))

		resp, err := h.CreateAgent(ctx, gen.CreateAgentRequestObject{
			NamespaceName: testAgentNs,
			Body:          testAgentBody("new-agent", "missing-project"),
		})
		require.NoError(t, err)
		assert.IsType(t, gen.CreateAgent400JSONResponse{}, resp)
	})

	t.Run("already exists returns 409", func(t *testing.T) {
		h := newHandlerWithAgentService(newAgentService(t, []client.Object{testAgentObj("new-agent")}, &allowAllPDP{}))

		resp, err := h.CreateAgent(ctx, gen.CreateAgentRequestObject{
			NamespaceName: testAgentNs,
			Body:          testAgentBody("new-agent", testAgentProject),
		})
		require.NoError(t, err)
		assert.IsType(t, gen.CreateAgent409JSONResponse{}, resp)
	})

	t.Run("forbidden returns 403", func(t *testing.T) {
		h := newHandlerWithAgentService(newAgentService(t, nil, &denyAllPDP{}))

		resp, err := h.CreateAgent(ctx, gen.CreateAgentRequestObject{
			NamespaceName: testAgentNs,
			Body:          testAgentBody("new-agent", testAgentProject),
		})
		require.NoError(t, err)
		assert.IsType(t, gen.CreateAgent403JSONResponse{}, resp)
	})
}

func TestUpdateAgentHandler(t *testing.T) {
	ctx := testContext()

	t.Run("success", func(t *testing.T) {
		h := newHandlerWithAgentService(newAgentService(t, []client.Object{testAgentObj("a-1")}, &allowAllPDP{}))

		body := testAgentBody("a-1", testAgentProject)
		body.Spec.AutoDeploy = ptr.To(true)
		resp, err := h.UpdateAgent(ctx, gen.UpdateAgentRequestObject{
			NamespaceName: testAgentNs,
			AgentName:     "a-1",
			Body:          body,
		})
		require.NoError(t, err)
		typed, ok := resp.(gen.UpdateAgent200JSONResponse)
		require.True(t, ok, "expected 200 response, got %T", resp)
		require.NotNil(t, typed.Spec.AutoDeploy)
		assert.True(t, *typed.Spec.AutoDeploy)
	})

	t.Run("nil body returns 400", func(t *testing.T) {
		h := newHandlerWithAgentService(newAgentService(t, nil, &allowAllPDP{}))

		resp, err := h.UpdateAgent(ctx, gen.UpdateAgentRequestObject{NamespaceName: testAgentNs, AgentName: "a-1"})
		require.NoError(t, err)
		assert.IsType(t, gen.UpdateAgent400JSONResponse{}, resp)
	})

	t.Run("not found returns 404", func(t *testing.T) {
		h := newHandlerWithAgentService(newAgentService(t, nil, &allowAllPDP{}))

		resp, err := h.UpdateAgent(ctx, gen.UpdateAgentRequestObject{
			NamespaceName: testAgentNs,
			AgentName:     "nonexistent",
			Body:          testAgentBody("nonexistent", testAgentProject),
		})
		require.NoError(t, err)
		assert.IsType(t, gen.UpdateAgent404JSONResponse{}, resp)
	})

	t.Run("project change returns 400", func(t *testing.T) {
		h := newHandlerWithAgentService(newAgentService(t, []client.Object{testAgentObj("a-1")}, &allowAllPDP{}))

		resp, err := h.UpdateAgent(ctx, gen.UpdateAgentRequestObject{
			NamespaceName: testAgentNs,
			AgentName:     "a-1",
			Body:          testAgentBody("a-1", "other-project"),
		})
		require.NoError(t, err)
		assert.IsType(t, gen.UpdateAgent400JSONResponse{}, resp)
	})

	t.Run("URL path name overrides body name", func(t *testing.T) {
		h := newHandlerWithAgentService(newAgentService(t, []client.Object{testAgentObj("a-1")}, &allowAllPDP{}))

		resp, err := h.UpdateAgent(ctx, gen.UpdateAgentRequestObject{
			NamespaceName: testAgentNs,
			AgentName:     "a-1",
			Body:          testAgentBody("different-name", testAgentProject),
		})
		require.NoError(t, err)
		typed, ok := resp.(gen.UpdateAgent200JSONResponse)
		require.True(t, ok, "expected 200 response (URL path name used), got %T", resp)
		assert.Equal(t, "a-1", typed.Metadata.Name)
	})

	t.Run("forbidden returns 403", func(t *testing.T) {
		h := newHandlerWithAgentService(newAgentService(t, []client.Object{testAgentObj("a-1")}, &denyAllPDP{}))

		resp, err := h.UpdateAgent(ctx, gen.UpdateAgentRequestObject{
			NamespaceName: testAgentNs,
			AgentName:     "a-1",
			Body:          testAgentBody("a-1", testAgentProject),
		})
		require.NoError(t, err)
		assert.IsType(t, gen.UpdateAgent403JSONResponse{}, resp)
	})
}

func TestDeleteAgentHandler(t *testing.T) {
	ctx := testContext()

	t.Run("success", func(t *testing.T) {
		h := newHandlerWithAgentService(newAgentService(t, []client.Object{testAgentObj("a-1")}, &allowAllPDP{}))

		resp, err := h.DeleteAgent(ctx, gen.DeleteAgentRequestObject{NamespaceName: testAgentNs, AgentName: "a-1"})
		require.NoError(t, err)
		assert.IsType(t, gen.DeleteAgent204Response{}, resp)
	})

	t.Run("not found returns 404", func(t *testing.T) {
		h := newHandlerWithAgentService(newAgentService(t, nil, &allowAllPDP{}))

		resp, err := h.DeleteAgent(ctx, gen.DeleteAgentRequestObject{NamespaceName: testAgentNs, AgentName: "nonexistent"})
		require.NoError(t, err)
		assert.IsType(t, gen.DeleteAgent404JSONResponse{}, resp)
	})

	t.Run("forbidden returns 403", func(t *testing.T) {
		h := newHandlerWithAgentService(newAgentService(t, []client.Object{testAgentObj("a-1")}, &denyAllPDP{}))

		resp, err := h.DeleteAgent(ctx, gen.DeleteAgentRequestObject{NamespaceName: testAgentNs, AgentName: "a-1"})
		require.NoError(t, err)
		assert.IsType(t, gen.DeleteAgent403JSONResponse{}, resp)
	})
}
