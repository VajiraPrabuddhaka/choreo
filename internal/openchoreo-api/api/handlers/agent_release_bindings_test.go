// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package handlers

import (
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	authzcore "github.com/openchoreo/openchoreo/internal/authz/core"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/api/gen"
	agentreleasebindingsvc "github.com/openchoreo/openchoreo/internal/openchoreo-api/services/agentreleasebinding"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/handlerservices"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/testutil"
)

const (
	testARBNs      = "test-ns"
	testARBProject = "test-project"
	testARBAgent   = "triage"
	testARBEnv     = "development"
)

func newAgentReleaseBindingHandler(t *testing.T, objects []client.Object, pdp authzcore.PDP) *Handler {
	t.Helper()
	// Bootstrap with the Agent so create-time validation passes.
	bootstrap := make([]client.Object, 0, 1+len(objects))
	bootstrap = append(bootstrap, testutil.NewAgent(testARBNs, testARBProject, testARBAgent))
	bootstrap = append(bootstrap, objects...)

	fakeClient := fake.NewClientBuilder().WithScheme(newTestScheme(t)).WithObjects(bootstrap...).Build()
	return &Handler{
		services: &handlerservices.Services{
			AgentReleaseBindingService: agentreleasebindingsvc.NewServiceWithAuthz(fakeClient, pdp, slog.Default()),
		},
		logger: slog.Default(),
	}
}

func testAgentReleaseBindingObj(name string) client.Object {
	return testutil.NewAgentReleaseBinding(testARBNs, testARBProject, testARBAgent, testARBEnv, name)
}

func testAgentReleaseBindingBody(name, agent, env string) *gen.AgentReleaseBinding {
	return &gen.AgentReleaseBinding{
		Metadata: gen.ObjectMeta{Name: name},
		Spec: &gen.AgentReleaseBindingSpec{
			Owner:       gen.AgentReleaseBindingOwner{ProjectName: testARBProject, AgentName: agent},
			Environment: env,
			ReleaseName: ptr.To("triage-r1"),
		},
	}
}

func TestListAgentReleaseBindingsHandler(t *testing.T) {
	ctx := testContext()
	objects := []client.Object{
		testAgentReleaseBindingObj("triage-development"),
		testutil.NewAgentReleaseBinding(testARBNs, testARBProject, "billing", testARBEnv, "billing-development"),
	}

	t.Run("success - returns items", func(t *testing.T) {
		h := newAgentReleaseBindingHandler(t, objects, &allowAllPDP{})

		resp, err := h.ListAgentReleaseBindings(ctx, gen.ListAgentReleaseBindingsRequestObject{NamespaceName: testARBNs})
		require.NoError(t, err)
		typed, ok := resp.(gen.ListAgentReleaseBindings200JSONResponse)
		require.True(t, ok, "expected 200 response, got %T", resp)
		require.Len(t, typed.Items, 2)
	})

	t.Run("filtered by agent", func(t *testing.T) {
		h := newAgentReleaseBindingHandler(t, objects, &allowAllPDP{})

		resp, err := h.ListAgentReleaseBindings(ctx, gen.ListAgentReleaseBindingsRequestObject{
			NamespaceName: testARBNs,
			Params:        gen.ListAgentReleaseBindingsParams{Agent: ptr.To(testARBAgent)},
		})
		require.NoError(t, err)
		typed, ok := resp.(gen.ListAgentReleaseBindings200JSONResponse)
		require.True(t, ok, "expected 200 response, got %T", resp)
		require.Len(t, typed.Items, 1)
		assert.Equal(t, "triage-development", typed.Items[0].Metadata.Name)
	})

	t.Run("validation error returns 400", func(t *testing.T) {
		h := newAgentReleaseBindingHandler(t, nil, &allowAllPDP{})

		resp, err := h.ListAgentReleaseBindings(ctx, gen.ListAgentReleaseBindingsRequestObject{
			NamespaceName: testARBNs,
			Params:        gen.ListAgentReleaseBindingsParams{LabelSelector: ptr.To("===invalid")},
		})
		require.NoError(t, err)
		assert.IsType(t, gen.ListAgentReleaseBindings400JSONResponse{}, resp)
	})

	t.Run("unauthorized items filtered out", func(t *testing.T) {
		h := newAgentReleaseBindingHandler(t, objects, &denyAllPDP{})

		resp, err := h.ListAgentReleaseBindings(ctx, gen.ListAgentReleaseBindingsRequestObject{NamespaceName: testARBNs})
		require.NoError(t, err)
		typed, ok := resp.(gen.ListAgentReleaseBindings200JSONResponse)
		require.True(t, ok, "expected 200 response, got %T", resp)
		assert.Empty(t, typed.Items)
	})
}

func TestCreateAgentReleaseBindingHandler(t *testing.T) {
	ctx := testContext()

	t.Run("success", func(t *testing.T) {
		h := newAgentReleaseBindingHandler(t, nil, &allowAllPDP{})

		resp, err := h.CreateAgentReleaseBinding(ctx, gen.CreateAgentReleaseBindingRequestObject{
			NamespaceName: testARBNs,
			Body:          testAgentReleaseBindingBody("triage-development", testARBAgent, testARBEnv),
		})
		require.NoError(t, err)
		typed, ok := resp.(gen.CreateAgentReleaseBinding201JSONResponse)
		require.True(t, ok, "expected 201 response, got %T", resp)
		assert.Equal(t, "triage-development", typed.Metadata.Name)
		require.NotNil(t, typed.Spec.ReleaseName)
		assert.Equal(t, "triage-r1", *typed.Spec.ReleaseName)
	})

	t.Run("nil body returns 400", func(t *testing.T) {
		h := newAgentReleaseBindingHandler(t, nil, &allowAllPDP{})

		resp, err := h.CreateAgentReleaseBinding(ctx, gen.CreateAgentReleaseBindingRequestObject{NamespaceName: testARBNs})
		require.NoError(t, err)
		assert.IsType(t, gen.CreateAgentReleaseBinding400JSONResponse{}, resp)
	})

	t.Run("missing agent returns 400", func(t *testing.T) {
		h := newAgentReleaseBindingHandler(t, nil, &allowAllPDP{})

		resp, err := h.CreateAgentReleaseBinding(ctx, gen.CreateAgentReleaseBindingRequestObject{
			NamespaceName: testARBNs,
			Body:          testAgentReleaseBindingBody("ghost-development", "ghost", testARBEnv),
		})
		require.NoError(t, err)
		assert.IsType(t, gen.CreateAgentReleaseBinding400JSONResponse{}, resp)
	})

	t.Run("already exists returns 409", func(t *testing.T) {
		h := newAgentReleaseBindingHandler(t, []client.Object{testAgentReleaseBindingObj("triage-development")}, &allowAllPDP{})

		resp, err := h.CreateAgentReleaseBinding(ctx, gen.CreateAgentReleaseBindingRequestObject{
			NamespaceName: testARBNs,
			Body:          testAgentReleaseBindingBody("triage-development", testARBAgent, testARBEnv),
		})
		require.NoError(t, err)
		assert.IsType(t, gen.CreateAgentReleaseBinding409JSONResponse{}, resp)
	})

	t.Run("second binding in the environment returns 409", func(t *testing.T) {
		h := newAgentReleaseBindingHandler(t, []client.Object{testAgentReleaseBindingObj("triage-dev")}, &allowAllPDP{})

		resp, err := h.CreateAgentReleaseBinding(ctx, gen.CreateAgentReleaseBindingRequestObject{
			NamespaceName: testARBNs,
			Body:          testAgentReleaseBindingBody("triage-development", testARBAgent, testARBEnv),
		})
		require.NoError(t, err)
		assert.IsType(t, gen.CreateAgentReleaseBinding409JSONResponse{}, resp)
	})

	t.Run("forbidden returns 403", func(t *testing.T) {
		h := newAgentReleaseBindingHandler(t, nil, &denyAllPDP{})

		resp, err := h.CreateAgentReleaseBinding(ctx, gen.CreateAgentReleaseBindingRequestObject{
			NamespaceName: testARBNs,
			Body:          testAgentReleaseBindingBody("triage-development", testARBAgent, testARBEnv),
		})
		require.NoError(t, err)
		assert.IsType(t, gen.CreateAgentReleaseBinding403JSONResponse{}, resp)
	})
}

func TestGetAgentReleaseBindingHandler(t *testing.T) {
	ctx := testContext()
	objects := []client.Object{testAgentReleaseBindingObj("triage-development")}

	t.Run("success", func(t *testing.T) {
		h := newAgentReleaseBindingHandler(t, objects, &allowAllPDP{})

		resp, err := h.GetAgentReleaseBinding(ctx, gen.GetAgentReleaseBindingRequestObject{NamespaceName: testARBNs, AgentReleaseBindingName: "triage-development"})
		require.NoError(t, err)
		typed, ok := resp.(gen.GetAgentReleaseBinding200JSONResponse)
		require.True(t, ok, "expected 200 response, got %T", resp)
		assert.Equal(t, testARBEnv, typed.Spec.Environment)
	})

	t.Run("not found returns 404", func(t *testing.T) {
		h := newAgentReleaseBindingHandler(t, nil, &allowAllPDP{})

		resp, err := h.GetAgentReleaseBinding(ctx, gen.GetAgentReleaseBindingRequestObject{NamespaceName: testARBNs, AgentReleaseBindingName: "nonexistent"})
		require.NoError(t, err)
		assert.IsType(t, gen.GetAgentReleaseBinding404JSONResponse{}, resp)
	})

	t.Run("forbidden returns 403", func(t *testing.T) {
		h := newAgentReleaseBindingHandler(t, objects, &denyAllPDP{})

		resp, err := h.GetAgentReleaseBinding(ctx, gen.GetAgentReleaseBindingRequestObject{NamespaceName: testARBNs, AgentReleaseBindingName: "triage-development"})
		require.NoError(t, err)
		assert.IsType(t, gen.GetAgentReleaseBinding403JSONResponse{}, resp)
	})
}

func TestUpdateAgentReleaseBindingHandler(t *testing.T) {
	ctx := testContext()
	objects := []client.Object{testAgentReleaseBindingObj("triage-development")}

	t.Run("moves the binding to another release", func(t *testing.T) {
		h := newAgentReleaseBindingHandler(t, objects, &allowAllPDP{})

		body := testAgentReleaseBindingBody("triage-development", testARBAgent, testARBEnv)
		body.Spec.ReleaseName = ptr.To("triage-r2")
		resp, err := h.UpdateAgentReleaseBinding(ctx, gen.UpdateAgentReleaseBindingRequestObject{
			NamespaceName:           testARBNs,
			AgentReleaseBindingName: "triage-development",
			Body:                    body,
		})
		require.NoError(t, err)
		typed, ok := resp.(gen.UpdateAgentReleaseBinding200JSONResponse)
		require.True(t, ok, "expected 200 response, got %T", resp)
		require.NotNil(t, typed.Spec.ReleaseName)
		assert.Equal(t, "triage-r2", *typed.Spec.ReleaseName)
	})

	t.Run("nil body returns 400", func(t *testing.T) {
		h := newAgentReleaseBindingHandler(t, objects, &allowAllPDP{})

		resp, err := h.UpdateAgentReleaseBinding(ctx, gen.UpdateAgentReleaseBindingRequestObject{
			NamespaceName:           testARBNs,
			AgentReleaseBindingName: "triage-development",
		})
		require.NoError(t, err)
		assert.IsType(t, gen.UpdateAgentReleaseBinding400JSONResponse{}, resp)
	})

	t.Run("environment change returns 400", func(t *testing.T) {
		h := newAgentReleaseBindingHandler(t, objects, &allowAllPDP{})

		resp, err := h.UpdateAgentReleaseBinding(ctx, gen.UpdateAgentReleaseBindingRequestObject{
			NamespaceName:           testARBNs,
			AgentReleaseBindingName: "triage-development",
			Body:                    testAgentReleaseBindingBody("triage-development", testARBAgent, "production"),
		})
		require.NoError(t, err)
		assert.IsType(t, gen.UpdateAgentReleaseBinding400JSONResponse{}, resp)
	})

	t.Run("not found returns 404", func(t *testing.T) {
		h := newAgentReleaseBindingHandler(t, nil, &allowAllPDP{})

		resp, err := h.UpdateAgentReleaseBinding(ctx, gen.UpdateAgentReleaseBindingRequestObject{
			NamespaceName:           testARBNs,
			AgentReleaseBindingName: "nonexistent",
			Body:                    testAgentReleaseBindingBody("nonexistent", testARBAgent, testARBEnv),
		})
		require.NoError(t, err)
		assert.IsType(t, gen.UpdateAgentReleaseBinding404JSONResponse{}, resp)
	})

	t.Run("forbidden returns 403", func(t *testing.T) {
		h := newAgentReleaseBindingHandler(t, objects, &denyAllPDP{})

		resp, err := h.UpdateAgentReleaseBinding(ctx, gen.UpdateAgentReleaseBindingRequestObject{
			NamespaceName:           testARBNs,
			AgentReleaseBindingName: "triage-development",
			Body:                    testAgentReleaseBindingBody("triage-development", testARBAgent, testARBEnv),
		})
		require.NoError(t, err)
		assert.IsType(t, gen.UpdateAgentReleaseBinding403JSONResponse{}, resp)
	})
}

func TestDeleteAgentReleaseBindingHandler(t *testing.T) {
	ctx := testContext()
	objects := []client.Object{testAgentReleaseBindingObj("triage-development")}

	t.Run("success", func(t *testing.T) {
		h := newAgentReleaseBindingHandler(t, objects, &allowAllPDP{})

		resp, err := h.DeleteAgentReleaseBinding(ctx, gen.DeleteAgentReleaseBindingRequestObject{NamespaceName: testARBNs, AgentReleaseBindingName: "triage-development"})
		require.NoError(t, err)
		assert.IsType(t, gen.DeleteAgentReleaseBinding204Response{}, resp)
	})

	t.Run("not found returns 404", func(t *testing.T) {
		h := newAgentReleaseBindingHandler(t, nil, &allowAllPDP{})

		resp, err := h.DeleteAgentReleaseBinding(ctx, gen.DeleteAgentReleaseBindingRequestObject{NamespaceName: testARBNs, AgentReleaseBindingName: "nonexistent"})
		require.NoError(t, err)
		assert.IsType(t, gen.DeleteAgentReleaseBinding404JSONResponse{}, resp)
	})

	t.Run("forbidden returns 403", func(t *testing.T) {
		h := newAgentReleaseBindingHandler(t, objects, &denyAllPDP{})

		resp, err := h.DeleteAgentReleaseBinding(ctx, gen.DeleteAgentReleaseBindingRequestObject{NamespaceName: testARBNs, AgentReleaseBindingName: "triage-development"})
		require.NoError(t, err)
		assert.IsType(t, gen.DeleteAgentReleaseBinding403JSONResponse{}, resp)
	})
}
