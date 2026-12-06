// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package releasebinding

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/event"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/controller"
)

const (
	testAgentName    = "support-triage"
	testAgentHost    = "support-triage.dp-ns.svc.cluster.local"
	testAgentAddress = "http://support-triage.dp-ns.svc.cluster.local:8001"
)

// agentBinding returns the AgentReleaseBinding of the support-triage agent in an
// environment, which publishes its endpoints.
func agentBinding(name, project, env string, endpoints ...openchoreov1alpha1.EndpointURLStatus) *openchoreov1alpha1.AgentReleaseBinding {
	return &openchoreov1alpha1.AgentReleaseBinding{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: testNamespace},
		Spec: openchoreov1alpha1.AgentReleaseBindingSpec{
			Owner:       openchoreov1alpha1.AgentReleaseBindingOwner{ProjectName: project, AgentName: testAgentName},
			Environment: env,
			ReleaseName: testAgentName + "-1",
		},
		Status: openchoreov1alpha1.AgentReleaseBindingStatus{Endpoints: endpoints},
	}
}

// a2aEndpoint is the A2A endpoint that an agent publishes, with its in-cluster address.
func a2aEndpoint(host string) openchoreov1alpha1.EndpointURLStatus {
	return openchoreov1alpha1.EndpointURLStatus{
		Name:       "a2a",
		Type:       openchoreov1alpha1.EndpointProtocolA2A,
		ServiceURL: &openchoreov1alpha1.EndpointURL{Scheme: "http", Host: host, Port: 8001},
	}
}

// newAgentResolverReconciler returns a Reconciler whose client finds AgentReleaseBindings
// and ReleaseBindings through the owner/env indexes that the manager registers.
func newAgentResolverReconciler(t *testing.T, objs ...client.Object) *Reconciler {
	t.Helper()
	c := fake.NewClientBuilder().
		WithScheme(watchTestScheme(t)).
		WithObjects(objs...).
		WithIndex(&openchoreov1alpha1.AgentReleaseBinding{}, controller.IndexKeyAgentReleaseBindingOwnerEnv,
			controller.IndexAgentReleaseBindingOwnerEnv).
		WithIndex(&openchoreov1alpha1.ReleaseBinding{}, controller.IndexKeyReleaseBindingOwnerEnv,
			controller.IndexReleaseBindingOwnerEnv).
		Build()
	return &Reconciler{Client: c}
}

func agentTarget(project, agent string, visibility openchoreov1alpha1.EndpointVisibility) openchoreov1alpha1.ConnectionTarget {
	return openchoreov1alpha1.ConnectionTarget{
		Namespace: testNamespace, Project: project, Agent: agent, Endpoint: "a2a",
		Visibility: visibility, Environment: testEnvStaging,
	}
}

func TestResolveConnection_Agent(t *testing.T) {
	ctx := context.Background()

	t.Run("resolves the agent's endpoint from its binding in the environment", func(t *testing.T) {
		r := newAgentResolverReconciler(t,
			agentBinding("triage-staging", testProjectName, testEnvStaging, a2aEndpoint(testAgentHost)),
			agentBinding("triage-dev", testProjectName, "development", a2aEndpoint("other.dp.svc.cluster.local")),
		)
		resolved, pending, err := r.resolveConnection(ctx,
			agentTarget(testProjectName, testAgentName, openchoreov1alpha1.EndpointVisibilityProject))
		require.NoError(t, err)
		require.Nil(t, pending)
		require.NotNil(t, resolved)
		assert.Equal(t, testAgentName, resolved.Agent)
		assert.Empty(t, resolved.Component)
		assert.Equal(t, "a2a", resolved.Endpoint)
		assert.Equal(t, openchoreov1alpha1.EndpointVisibilityProject, resolved.Visibility)
		assert.Equal(t, testAgentAddress, formatEndpointAddress(resolved.URL))
	})

	// An agent of another project is consumed at namespace visibility, which resolves to
	// the same in-cluster address, as it does for an agent that calls it over A2A.
	t.Run("resolves an agent of another project at namespace visibility", func(t *testing.T) {
		r := newAgentResolverReconciler(t,
			agentBinding("triage-staging", "support", testEnvStaging, a2aEndpoint(testAgentHost)))
		resolved, pending, err := r.resolveConnection(ctx,
			agentTarget("support", testAgentName, openchoreov1alpha1.EndpointVisibilityNamespace))
		require.NoError(t, err)
		require.Nil(t, pending)
		assert.Equal(t, "support", resolved.Project)
		assert.Equal(t, openchoreov1alpha1.EndpointVisibilityNamespace, resolved.Visibility)
		assert.Equal(t, testAgentHost, resolved.URL.Host)
	})

	undeployed := agentBinding("triage-staging", testProjectName, testEnvStaging, a2aEndpoint(testAgentHost))
	undeployed.Spec.State = openchoreov1alpha1.ReleaseStateUndeploy
	externalOnly := agentBinding("triage-staging", testProjectName, testEnvStaging,
		openchoreov1alpha1.EndpointURLStatus{Name: "a2a", ExternalURLs: &openchoreov1alpha1.EndpointGatewayURLs{
			HTTPS: &openchoreov1alpha1.EndpointURL{Scheme: "https", Host: "triage.example.com", Port: 443},
		}})
	sameNameComponent := &openchoreov1alpha1.ReleaseBinding{
		ObjectMeta: metav1.ObjectMeta{Name: "triage-component-staging", Namespace: testNamespace},
		Spec: openchoreov1alpha1.ReleaseBindingSpec{
			Owner:       openchoreov1alpha1.ReleaseBindingOwner{ProjectName: testProjectName, ComponentName: testAgentName},
			Environment: testEnvStaging,
		},
		Status: openchoreov1alpha1.ReleaseBindingStatus{Endpoints: []openchoreov1alpha1.EndpointURLStatus{a2aEndpoint(testAgentHost)}},
	}

	for name, tc := range map[string]struct {
		objs []client.Object
		want string
	}{
		"agent not deployed in the environment": {
			objs: []client.Object{agentBinding("triage-dev", testProjectName, "development", a2aEndpoint(testAgentHost))},
			want: "AgentReleaseBinding not found for agent my-project/support-triage in environment staging",
		},
		"agent does not exist": {
			want: "AgentReleaseBinding not found for agent my-project/support-triage in environment staging",
		},
		"a component of the same name": {
			objs: []client.Object{sameNameComponent},
			want: "AgentReleaseBinding not found for agent my-project/support-triage in environment staging",
		},
		"two bindings in the environment": {
			objs: []client.Object{
				agentBinding("triage-a", testProjectName, testEnvStaging, a2aEndpoint(testAgentHost)),
				agentBinding("triage-b", testProjectName, testEnvStaging, a2aEndpoint(testAgentHost)),
			},
			want: "multiple AgentReleaseBindings found for agent my-project/support-triage in environment staging",
		},
		"agent undeployed": {
			objs: []client.Object{undeployed},
			want: "agent is undeployed",
		},
		"endpoint not published yet": {
			objs: []client.Object{agentBinding("triage-staging", testProjectName, testEnvStaging)},
			want: `endpoint "a2a" not yet resolved`,
		},
		"endpoint without an in-cluster address": {
			objs: []client.Object{externalOnly},
			want: `endpoint "a2a" has no URL for visibility project`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newAgentResolverReconciler(t, tc.objs...)
			resolved, pending, err := r.resolveConnection(ctx,
				agentTarget(testProjectName, testAgentName, openchoreov1alpha1.EndpointVisibilityProject))
			require.NoError(t, err)
			assert.Nil(t, resolved)
			require.NotNil(t, pending)
			assert.Equal(t, tc.want, pending.Reason)
			assert.Equal(t, testAgentName, pending.Agent)
			assert.Empty(t, pending.Component)
			assert.Equal(t, "a2a", pending.Endpoint)
		})
	}
}

// A component and an agent of the same name are different targets: the resolution of
// one does not satisfy a dependency on the other.
func TestConnectionsOnAgents(t *testing.T) {
	rb := &openchoreov1alpha1.ReleaseBinding{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNamespace},
		Spec: openchoreov1alpha1.ReleaseBindingSpec{
			Owner:       openchoreov1alpha1.ReleaseBindingOwner{ProjectName: testProjectName, ComponentName: "desk-console"},
			Environment: testEnvStaging,
		},
	}
	conns := []openchoreov1alpha1.WorkloadConnection{{
		Agent: testAgentName, Name: "a2a", Visibility: string(openchoreov1alpha1.EndpointVisibilityProject),
		EnvBindings: openchoreov1alpha1.ConnectionEnvBindings{Address: "TRIAGE_AGENT_URL", Host: "TRIAGE_AGENT_HOST"},
	}}
	url := openchoreov1alpha1.EndpointURL{Scheme: "http", Host: testAgentHost, Port: 8001}

	targets := buildConnectionTargets(rb, conns)
	require.Len(t, targets, 1)
	assert.Equal(t, openchoreov1alpha1.ConnectionTarget{
		Namespace: testNamespace, Project: testProjectName, Agent: testAgentName, Endpoint: "a2a",
		Visibility: openchoreov1alpha1.EndpointVisibilityProject, Environment: testEnvStaging,
	}, targets[0], "a target without a project is in the consumer's own project")

	rb.Status.ResolvedConnections = []openchoreov1alpha1.ResolvedConnection{{
		Namespace: testNamespace, Project: testProjectName, Component: testAgentName, Endpoint: "a2a",
		Visibility: openchoreov1alpha1.EndpointVisibilityProject, URL: url,
	}}
	assert.False(t, allConnectionsResolved(rb, conns), "a component of the agent's name does not resolve it")
	assert.Empty(t, buildConnectionItems(rb, conns)[0].EnvVars)

	rb.Status.ResolvedConnections = []openchoreov1alpha1.ResolvedConnection{{
		Namespace: testNamespace, Project: testProjectName, Agent: testAgentName, Endpoint: "a2a",
		Visibility: openchoreov1alpha1.EndpointVisibilityProject, URL: url,
	}}
	assert.True(t, allConnectionsResolved(rb, conns))

	items := buildConnectionItems(rb, conns)
	require.Len(t, items, 1)
	assert.Equal(t, testAgentName, items[0].Component, "an agent target is named in component")
	assert.Equal(t, "a2a", items[0].Endpoint)
	got := map[string]string{}
	for _, ev := range items[0].EnvVars {
		got[ev.Name] = ev.Value
	}
	assert.Equal(t, map[string]string{"TRIAGE_AGENT_URL": testAgentAddress, "TRIAGE_AGENT_HOST": testAgentHost}, got)
}

func TestConnectionTargetIndexes(t *testing.T) {
	rb := &openchoreov1alpha1.ReleaseBinding{Status: openchoreov1alpha1.ReleaseBindingStatus{
		ConnectionTargets: []openchoreov1alpha1.ConnectionTarget{
			{Namespace: "ns", Project: "proj", Component: "gitea", Endpoint: "http", Environment: "dev"},
			{Namespace: "ns", Project: "proj", Agent: testAgentName, Endpoint: "a2a", Environment: "dev"},
			{Namespace: "ns", Project: "proj", Agent: testAgentName, Endpoint: "admin", Environment: "dev"},
		},
	}}
	assert.Equal(t, []string{"ns/proj/gitea/dev"}, indexConnectionTargets(rb), "the component index has no agents")
	assert.Equal(t, []string{"ns/proj/support-triage/dev"}, indexAgentConnectionTargets(rb),
		"the agent index has each agent once, and no components")
	assert.Nil(t, indexAgentConnectionTargets(&openchoreov1alpha1.ReleaseBinding{}))
}

func TestFindConsumerReleaseBindingsForAgent(t *testing.T) {
	consumerOf := func(name, ns, env string, workloadDeps ...openchoreov1alpha1.WorkloadConnection) *openchoreov1alpha1.ReleaseBinding {
		rb := &openchoreov1alpha1.ReleaseBinding{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns},
			Spec: openchoreov1alpha1.ReleaseBindingSpec{
				Owner:       openchoreov1alpha1.ReleaseBindingOwner{ProjectName: "proj", ComponentName: name},
				Environment: env,
			},
		}
		rb.Status.ConnectionTargets = buildConnectionTargets(rb, workloadDeps)
		return rb
	}
	onAgent := func(agent string) openchoreov1alpha1.WorkloadConnection {
		return openchoreov1alpha1.WorkloadConnection{Agent: agent, Name: "a2a", Visibility: "project"}
	}
	onComponent := func(component string) openchoreov1alpha1.WorkloadConnection {
		return openchoreov1alpha1.WorkloadConnection{Component: component, Name: "a2a", Visibility: "project"}
	}

	c := fake.NewClientBuilder().
		WithScheme(watchTestScheme(t)).
		WithObjects(
			consumerOf("console", "org", "dev", onAgent(testAgentName), onComponent("gitea")),
			consumerOf("console-staging", "org", "staging", onAgent(testAgentName)),
			consumerOf("same-name-component", "org", "dev", onComponent(testAgentName)),
			consumerOf("other-agent", "org", "dev", onAgent("billing-agent")),
			consumerOf("other-namespace", "other", "dev", onAgent(testAgentName)),
		).
		WithIndex(&openchoreov1alpha1.ReleaseBinding{}, agentConnectionTargetsIndex, func(obj client.Object) []string {
			return indexAgentConnectionTargets(obj.(*openchoreov1alpha1.ReleaseBinding))
		}).
		Build()
	r := &Reconciler{Client: c}

	binding := &openchoreov1alpha1.AgentReleaseBinding{
		ObjectMeta: metav1.ObjectMeta{Name: "support-triage-dev", Namespace: "org"},
		Spec: openchoreov1alpha1.AgentReleaseBindingSpec{
			Owner:       openchoreov1alpha1.AgentReleaseBindingOwner{ProjectName: "proj", AgentName: testAgentName},
			Environment: "dev",
		},
	}
	reqs := r.findConsumerReleaseBindingsForAgent(context.Background(), binding)
	assert.ElementsMatch(t, []string{"console"}, requestNames(reqs),
		"only the bindings that depend on the agent in its own namespace and environment")

	assert.Nil(t, r.findConsumerReleaseBindingsForAgent(context.Background(), &openchoreov1alpha1.AgentReleaseBinding{}),
		"a binding without an owner or an environment has no consumers")
	assert.Nil(t, r.findConsumerReleaseBindingsForAgent(context.Background(), &openchoreov1alpha1.ReleaseBinding{}))
}

func TestAgentEndpointsChangedPredicate(t *testing.T) {
	p := agentEndpointsChangedPredicate()
	base := agentBinding("triage", testProjectName, testEnvStaging, a2aEndpoint(testAgentHost))

	assert.True(t, p.Create(event.CreateEvent{Object: base}))
	assert.True(t, p.Delete(event.DeleteEvent{Object: base}))
	assert.False(t, p.Generic(event.GenericEvent{Object: base}))

	moved := base.DeepCopy()
	moved.Status.Endpoints = []openchoreov1alpha1.EndpointURLStatus{a2aEndpoint("moved.dp.svc.cluster.local")}
	assert.True(t, p.Update(event.UpdateEvent{ObjectOld: base, ObjectNew: moved}), "the address of an endpoint changed")

	undeployed := base.DeepCopy()
	undeployed.Spec.State = openchoreov1alpha1.ReleaseStateUndeploy
	assert.True(t, p.Update(event.UpdateEvent{ObjectOld: base, ObjectNew: undeployed}), "the agent is undeployed")

	conditionsOnly := base.DeepCopy()
	conditionsOnly.Status.Conditions = []metav1.Condition{{Type: "Ready", Status: metav1.ConditionTrue}}
	assert.False(t, p.Update(event.UpdateEvent{ObjectOld: base, ObjectNew: conditionsOnly}),
		"a change that its callers do not read")
}
