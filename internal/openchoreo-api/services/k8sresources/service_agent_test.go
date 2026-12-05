// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package k8sresources

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
)

// testAgentReleaseBinding creates an AgentReleaseBinding fixture with a UID for
// owner matching.
func testAgentReleaseBinding() *openchoreov1alpha1.AgentReleaseBinding {
	return &openchoreov1alpha1.AgentReleaseBinding{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "triage-dev",
			Namespace: testNamespace,
			UID:       "arb-uid",
		},
		Spec: openchoreov1alpha1.AgentReleaseBindingSpec{
			Owner: openchoreov1alpha1.AgentReleaseBindingOwner{
				ProjectName: "proj-1",
				AgentName:   "triage",
			},
			Environment: "dev",
		},
	}
}

// testAgentRenderedRelease is the RenderedRelease that the AgentReleaseBinding
// controller writes for a binding: a data-plane release it controls.
func testAgentRenderedRelease(arb *openchoreov1alpha1.AgentReleaseBinding, name string,
	resources []openchoreov1alpha1.RenderedManifestStatus) *openchoreov1alpha1.RenderedRelease {
	return &openchoreov1alpha1.RenderedRelease{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: testNamespace,
			OwnerReferences: []metav1.OwnerReference{{
				APIVersion: "openchoreo.dev/v1alpha1",
				Kind:       "AgentReleaseBinding",
				Name:       arb.Name,
				UID:        arb.UID,
				Controller: boolPtr(true),
			}},
		},
		Spec: openchoreov1alpha1.RenderedReleaseSpec{
			Owner: openchoreov1alpha1.RenderedReleaseOwner{
				ProjectName: arb.Spec.Owner.ProjectName,
				AgentName:   arb.Spec.Owner.AgentName,
			},
			EnvironmentName: arb.Spec.Environment,
			TargetPlane:     planeTypeDataPlane,
		},
		Status: openchoreov1alpha1.RenderedReleaseStatus{Resources: resources},
	}
}

// serviceByPathGateway answers a proxied GET of a Service with that Service,
// and every other request with 404.
func serviceByPathGateway(t *testing.T) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		_, name, found := strings.Cut(r.URL.Path, "/services/")
		if !found {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(jsonMarshal(t, k8sObject("v1", "Service", "dp-ns", name, name+"-uid")))
	}
}

func TestGetAgentResourceTree(t *testing.T) {
	t.Run("agent release binding not found", func(t *testing.T) {
		gc := testGatewayServer(t, func(w http.ResponseWriter, r *http.Request) {})
		svc := newTestService(newFakeClient(), gc)

		_, err := svc.GetAgentResourceTree(context.Background(), testNamespace, "triage-dev")
		require.ErrorIs(t, err, ErrAgentReleaseBindingNotFound)
	})

	t.Run("nil gateway client returns error", func(t *testing.T) {
		svc := newTestService(newFakeClient(), nil)

		_, err := svc.GetAgentResourceTree(context.Background(), testNamespace, "triage-dev")
		require.ErrorContains(t, err, "gateway client is not configured")
	})

	// A ReleaseBinding and an AgentReleaseBinding of the same name each see only
	// the release they control.
	t.Run("releases are matched by controller, not by binding name", func(t *testing.T) {
		arb := testAgentReleaseBinding()
		rb := testReleaseBinding()
		rb.Name = arb.Name
		componentRelease := namedDataPlaneRelease(rb, "component-release", []openchoreov1alpha1.RenderedManifestStatus{
			{ID: "svc", Version: "v1", Kind: "Service", Name: "component-svc", Namespace: "dp-ns"},
		})
		agentRelease := testAgentRenderedRelease(arb, "agent-release", []openchoreov1alpha1.RenderedManifestStatus{
			{ID: "svc", Version: "v1", Kind: "Service", Name: "triage", Namespace: "dp-ns"},
		})
		fc := newFakeClient(arb, rb, testEnvironment(), testDataPlane("default"), componentRelease, agentRelease)
		svc := newTestService(fc, testGatewayServer(t, serviceByPathGateway(t)))

		result, err := svc.GetAgentResourceTree(context.Background(), testNamespace, arb.Name)
		require.NoError(t, err)
		require.Len(t, result.RenderedReleases, 1)
		assert.Equal(t, "agent-release", result.RenderedReleases[0].Name)
		assert.Equal(t, planeTypeDataPlane, result.RenderedReleases[0].TargetPlane)
		require.Len(t, result.RenderedReleases[0].Nodes, 1)
		assert.Equal(t, "triage", result.RenderedReleases[0].Nodes[0].Name)

		result, err = svc.GetResourceTree(context.Background(), testNamespace, rb.Name)
		require.NoError(t, err)
		require.Len(t, result.RenderedReleases, 1)
		assert.Equal(t, "component-release", result.RenderedReleases[0].Name)
	})

	t.Run("empty tree before the release is rendered", func(t *testing.T) {
		arb := testAgentReleaseBinding()
		fc := newFakeClient(arb, testEnvironment(), testDataPlane("default"))
		svc := newTestService(fc, testGatewayServer(t, serviceByPathGateway(t)))

		result, err := svc.GetAgentResourceTree(context.Background(), testNamespace, arb.Name)
		require.NoError(t, err)
		assert.Empty(t, result.RenderedReleases)
	})

	t.Run("environment not found", func(t *testing.T) {
		arb := testAgentReleaseBinding()
		agentRelease := testAgentRenderedRelease(arb, "agent-release", []openchoreov1alpha1.RenderedManifestStatus{
			{ID: "svc", Version: "v1", Kind: "Service", Name: "triage", Namespace: "dp-ns"},
		})
		svc := newTestService(newFakeClient(arb, agentRelease), testGatewayServer(t, serviceByPathGateway(t)))

		_, err := svc.GetAgentResourceTree(context.Background(), testNamespace, arb.Name)
		require.ErrorIs(t, err, ErrEnvironmentNotFound)
	})
}

func TestGetAgentResourceEventsAndLogs(t *testing.T) {
	arb := testAgentReleaseBinding()
	agentRelease := testAgentRenderedRelease(arb, "agent-release", []openchoreov1alpha1.RenderedManifestStatus{
		{ID: "pod", Version: "v1", Kind: "Pod", Name: "pod-1", Namespace: "dp-ns"},
	})
	newSvc := func(t *testing.T, handler http.HandlerFunc) Service {
		fc := newFakeClient(arb, testEnvironment(), testDataPlane("default"), agentRelease)
		return newTestService(fc, testGatewayServer(t, handler))
	}

	t.Run("logs of a pod in the tree", func(t *testing.T) {
		svc := newSvc(t, podLogsHandler(t, []string{"main"}, map[string]string{
			"main": "2026-12-05T07:32:03Z serving A2A\n",
		}))

		result, err := svc.GetAgentResourceLogs(context.Background(), testNamespace, arb.Name, "pod-1", "", nil)
		require.NoError(t, err)
		require.Len(t, result.LogEntries, 1)
		assert.Equal(t, "serving A2A", result.LogEntries[0].Log)
		assert.Equal(t, "main", result.LogEntries[0].Container)
	})

	t.Run("events of a pod in the tree", func(t *testing.T) {
		var eventsPath string
		svc := newSvc(t, func(w http.ResponseWriter, r *http.Request) {
			eventsPath = r.URL.Path
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(jsonMarshal(t, k8sList(map[string]any{"type": "Normal", "reason": "Started"})))
		})

		result, err := svc.GetAgentResourceEvents(context.Background(), testNamespace, arb.Name, "", "v1", "Pod", "pod-1")
		require.NoError(t, err)
		require.Len(t, result.Events, 1)
		assert.Equal(t, "Started", result.Events[0].Reason)
		assert.Contains(t, eventsPath, "/namespaces/dp-ns/events")
	})

	t.Run("agent release binding not found", func(t *testing.T) {
		svc := newSvc(t, func(w http.ResponseWriter, r *http.Request) {})

		_, err := svc.GetAgentResourceEvents(context.Background(), testNamespace, "nonexistent", "", "v1", "Pod", "pod-1")
		require.ErrorIs(t, err, ErrAgentReleaseBindingNotFound)
		_, err = svc.GetAgentResourceLogs(context.Background(), testNamespace, "nonexistent", "pod-1", "", nil)
		require.ErrorIs(t, err, ErrAgentReleaseBindingNotFound)
	})
}
