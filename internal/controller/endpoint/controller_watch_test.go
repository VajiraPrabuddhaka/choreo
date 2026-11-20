// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package endpoint

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
)

var _ = Describe("Watch mappers", func() {
	watchCtx := context.Background()

	inNamespace := func(ep *openchoreov1alpha1.Endpoint, ns string) *openchoreov1alpha1.Endpoint {
		ep.Namespace = ns
		return ep
	}

	buildReconciler := func(objs ...client.Object) *Reconciler {
		cli := fake.NewClientBuilder().
			WithScheme(scheme.Scheme).
			WithObjects(objs...).
			WithIndex(&openchoreov1alpha1.Endpoint{}, endpointTypeRefIndex, indexEndpointTypeRef).
			WithIndex(&openchoreov1alpha1.Endpoint{}, backendComponentIndex, indexBackendComponents).
			WithIndex(&openchoreov1alpha1.Endpoint{}, backendAgentIndex, indexBackendAgents).
			Build()
		return &Reconciler{Client: cli, Scheme: scheme.Scheme}
	}

	request := func(ns, name string) reconcile.Request {
		return reconcile.Request{NamespacedName: types.NamespacedName{Namespace: ns, Name: name}}
	}

	It("indexes each distinct backend component once, scoped to the Endpoint's project", func() {
		ep := newEndpoint("ep", "p", clusterTypeRef("t"),
			componentBackend("stable", "greeter", "http", 9),
			componentBackend("admin", "greeter", "admin", 1),
			componentBackend("canary", "greeter-v2", "http", 1))
		Expect(indexBackendComponents(ep)).To(Equal([]string{"p/greeter", "p/greeter-v2"}))
	})

	It("indexes an omitted type kind as a namespaced EndpointType", func() {
		ep := newEndpoint("ep", "p", openchoreov1alpha1.EndpointTypeRef{Name: "http"})
		Expect(indexEndpointTypeRef(ep)).To(Equal([]string{"EndpointType:http"}))
	})

	It("maps a namespaced EndpointType to referencing Endpoints in its namespace only", func() {
		r := buildReconciler(
			inNamespace(newEndpoint("a", "p", openchoreov1alpha1.EndpointTypeRef{Name: "http"}), "ns1"),
			inNamespace(newEndpoint("b", "p", openchoreov1alpha1.EndpointTypeRef{Name: "http"}), "ns2"),
			inNamespace(newEndpoint("c", "p", clusterTypeRef("http")), "ns1"),
		)
		et := &openchoreov1alpha1.EndpointType{ObjectMeta: metav1.ObjectMeta{Name: "http", Namespace: "ns1"}}
		Expect(r.listEndpointsForEndpointType(watchCtx, et)).To(ConsistOf(request("ns1", "a")))
	})

	It("maps a ClusterEndpointType to referencing Endpoints in every namespace", func() {
		r := buildReconciler(
			inNamespace(newEndpoint("a", "p", clusterTypeRef("http")), "ns1"),
			inNamespace(newEndpoint("b", "p", clusterTypeRef("http")), "ns2"),
			inNamespace(newEndpoint("c", "p", openchoreov1alpha1.EndpointTypeRef{Name: "http"}), "ns1"),
		)
		cet := &openchoreov1alpha1.ClusterEndpointType{ObjectMeta: metav1.ObjectMeta{Name: "http"}}
		Expect(r.listEndpointsForClusterEndpointType(watchCtx, cet)).
			To(ConsistOf(request("ns1", "a"), request("ns2", "b")))
	})

	It("maps a Workload to the Endpoints routing to its component in the same project", func() {
		r := buildReconciler(
			inNamespace(newEndpoint("routes", "p", clusterTypeRef("t"), componentBackend("s", "greeter", "http", 1)), "ns1"),
			inNamespace(newEndpoint("other-project", "q", clusterTypeRef("t"), componentBackend("s", "greeter", "http", 1)), "ns1"),
			inNamespace(newEndpoint("other-component", "p", clusterTypeRef("t"), componentBackend("s", "billing", "http", 1)), "ns1"),
		)
		w := newWorkload("p", "greeter", "http")
		w.Namespace = "ns1"
		Expect(r.listEndpointsForWorkload(watchCtx, w)).To(ConsistOf(request("ns1", "routes")))
	})

	It("maps a Component to the Endpoints routing to it, which include the ones it owns", func() {
		r := buildReconciler(
			inNamespace(ownedByComponent(newEndpoint("owned", "p", clusterTypeRef("t"),
				componentBackend("s", "greeter", "http", 1)), "greeter"), "ns1"),
			inNamespace(newEndpoint("other-project", "q", clusterTypeRef("t"), componentBackend("s", "greeter", "http", 1)), "ns1"),
			inNamespace(newEndpoint("other-namespace", "p", clusterTypeRef("t"), componentBackend("s", "greeter", "http", 1)), "ns2"),
		)
		comp := newComponent("p", "greeter")
		comp.Namespace = "ns1"
		Expect(r.listEndpointsForComponent(watchCtx, comp)).To(ConsistOf(request("ns1", "owned")))
	})

	It("maps a ReleaseLine to the Endpoints routing to its component, which include the ones it owns", func() {
		const ns = "lines"
		r := buildReconciler(
			inNamespace(ownedByLine(newEndpoint("owned", "p", clusterTypeRef("t"),
				lineBackend("s", "greeter", testLineNext)), "greeter", testLineNext), ns),
			inNamespace(newEndpoint("other-component", "p", clusterTypeRef("t"), componentBackend("s", "billing", "http", 1)), ns),
		)
		rl := newReleaseLine("p", "greeter", testLineNext)
		rl.Namespace = ns
		Expect(r.listEndpointsForReleaseLine(watchCtx, rl)).To(ConsistOf(request(ns, "owned")))
	})

	It("indexes each distinct backend agent once, apart from the components", func() {
		ep := newEndpoint("ep", "p", clusterTypeRef("t"),
			agentBackend("a2a", "billing-agent", "a2a", 9),
			agentBackend("admin", "billing-agent", "admin", 1),
			agentBackend("other", "support-triage", "a2a", 1),
			componentBackend("legacy", "greeter", "http", 1))
		Expect(indexBackendAgents(ep)).To(Equal([]string{"p/billing-agent", "p/support-triage"}))
		Expect(indexBackendComponents(ep)).To(Equal([]string{"p/greeter"}))
	})

	It("maps an agent's Workload to the Endpoints routing to the agent, not to a component of its name", func() {
		const ns = "agents"
		r := buildReconciler(
			inNamespace(newEndpoint("routes", "p", clusterTypeRef("t"), agentBackend("s", "billing-agent", "a2a", 1)), ns),
			inNamespace(newEndpoint("other-project", "q", clusterTypeRef("t"), agentBackend("s", "billing-agent", "a2a", 1)), ns),
			inNamespace(newEndpoint("other-agent", "p", clusterTypeRef("t"), agentBackend("s", "support-triage", "a2a", 1)), ns),
			inNamespace(newEndpoint("component", "p", clusterTypeRef("t"), componentBackend("s", "billing-agent", "http", 1)), ns),
		)
		w := newAgentWorkload("p", "billing-agent", "a2a")
		w.Namespace = ns
		Expect(r.listEndpointsForWorkload(watchCtx, w)).To(ConsistOf(request(ns, "routes")))

		// And the other way: the component's Workload does not wake the agent's Endpoint.
		cw := newWorkload("p", "billing-agent", "http")
		cw.Namespace = ns
		Expect(r.listEndpointsForWorkload(watchCtx, cw)).To(ConsistOf(request(ns, "component")))
	})

	It("maps an Agent to the Endpoints routing to it, which include the ones it owns", func() {
		const ns = "agents"
		r := buildReconciler(
			inNamespace(ownedByAgent(newEndpoint("owned", "p", clusterTypeRef("t"),
				agentBackend("s", "billing-agent", "a2a", 1)), "billing-agent"), ns),
			inNamespace(newEndpoint("other-project", "q", clusterTypeRef("t"), agentBackend("s", "billing-agent", "a2a", 1)), ns),
			inNamespace(newEndpoint("other-namespace", "p", clusterTypeRef("t"), agentBackend("s", "billing-agent", "a2a", 1)), "ns2"),
		)
		agent := newAgent("p", "billing-agent")
		agent.Namespace = ns
		Expect(r.listEndpointsForAgent(watchCtx, agent)).To(ConsistOf(request(ns, "owned")))
	})

	It("passes an Agent's creation and a change to the endpoints of its inline workload", func() {
		p := createdOrInlineEndpointsChanged()
		withEndpoints := func(names ...string) *openchoreov1alpha1.Agent {
			agent := newAgent("p", "billing-agent")
			agent.Spec.Workload = &newAgentWorkload("p", "billing-agent", names...).Spec.WorkloadTemplateSpec
			return agent
		}
		built := newAgent("p", "billing-agent")

		Expect(p.Create(event.CreateEvent{Object: built})).To(BeTrue())
		Expect(p.Delete(event.DeleteEvent{Object: built})).To(BeFalse())
		Expect(p.Generic(event.GenericEvent{Object: built})).To(BeFalse())

		Expect(p.Update(event.UpdateEvent{ObjectOld: withEndpoints("a2a"), ObjectNew: withEndpoints("a2a", "admin")})).
			To(BeTrue(), "an endpoint was added")
		Expect(p.Update(event.UpdateEvent{ObjectOld: withEndpoints("a2a"), ObjectNew: built})).
			To(BeTrue(), "the inline workload was dropped")

		samePorts := withEndpoints("a2a")
		samePorts.Spec.AutoDeploy = true
		Expect(p.Update(event.UpdateEvent{ObjectOld: withEndpoints("a2a"), ObjectNew: samePorts})).
			To(BeFalse(), "a change that keeps the endpoints does not re-validate an Endpoint")
		Expect(p.Update(event.UpdateEvent{ObjectOld: built, ObjectNew: built})).
			To(BeFalse(), "a built agent's endpoints change with its Workload")
	})

	It("passes only creation to the Component and ReleaseLine watches", func() {
		p := createOnly()
		comp := newComponent("p", "greeter")
		Expect(p.Create(event.CreateEvent{Object: comp})).To(BeTrue())
		Expect(p.Update(event.UpdateEvent{ObjectOld: comp, ObjectNew: comp})).To(BeFalse())
		Expect(p.Delete(event.DeleteEvent{Object: comp})).To(BeFalse())
		Expect(p.Generic(event.GenericEvent{Object: comp})).To(BeFalse())
	})
})
