// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package endpoint

import (
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
)

const routeTemplate = `{"apiVersion":"gateway.networking.k8s.io/v1","kind":"HTTPRoute","metadata":{"name":"x"}}`

// pathPrefixSchema declares a required pathPrefix with a default, so an
// Endpoint that omits it is valid once defaults are applied.
const pathPrefixSchema = `{"type":"object","required":["pathPrefix"],"properties":{"pathPrefix":{"type":"string","default":"/"}}}`

func newClusterEndpointType(name, paramsSchema string) *openchoreov1alpha1.ClusterEndpointType {
	cet := &openchoreov1alpha1.ClusterEndpointType{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec: openchoreov1alpha1.ClusterEndpointTypeSpec{
			Resources: []openchoreov1alpha1.ResourceTemplate{{
				ID:       "route",
				Template: &runtime.RawExtension{Raw: []byte(routeTemplate)},
			}},
		},
	}
	if paramsSchema != "" {
		cet.Spec.Parameters = &openchoreov1alpha1.SchemaSection{
			OpenAPIV3Schema: &runtime.RawExtension{Raw: []byte(paramsSchema)},
		}
	}
	return cet
}

// newWorkload returns a Workload with the given HTTP endpoints. They declare no
// visibility: an Endpoint backend needs only the endpoint to exist.
func newWorkload(project, component string, endpoints ...string) *openchoreov1alpha1.Workload {
	eps := map[string]openchoreov1alpha1.WorkloadEndpoint{}
	for _, name := range endpoints {
		eps[name] = openchoreov1alpha1.WorkloadEndpoint{
			Protocol: openchoreov1alpha1.EndpointProtocolHTTP,
			Port:     8080,
		}
	}
	return &openchoreov1alpha1.Workload{
		ObjectMeta: metav1.ObjectMeta{Name: project + "-" + component, Namespace: "default"},
		Spec: openchoreov1alpha1.WorkloadSpec{
			Owner: openchoreov1alpha1.WorkloadOwner{ProjectName: project, ComponentName: component},
			WorkloadTemplateSpec: openchoreov1alpha1.WorkloadTemplateSpec{
				Container: openchoreov1alpha1.Container{Image: "nginx"},
				Endpoints: eps,
			},
		},
	}
}

func componentBackend(name, component, endpoint string, weight int32) openchoreov1alpha1.EndpointBackendRef {
	return openchoreov1alpha1.EndpointBackendRef{
		Name:      name,
		Kind:      openchoreov1alpha1.EndpointBackendKindComponent,
		Component: &openchoreov1alpha1.EndpointComponentBackend{Name: component, Endpoint: endpoint},
		Weight:    ptr.To(weight),
	}
}

// newAgentWorkload returns the Workload of an agent with the given A2A
// endpoints, as the agent's build writes it.
func newAgentWorkload(project, agent string, endpoints ...string) *openchoreov1alpha1.Workload {
	eps := map[string]openchoreov1alpha1.WorkloadEndpoint{}
	for _, name := range endpoints {
		eps[name] = openchoreov1alpha1.WorkloadEndpoint{
			Protocol: openchoreov1alpha1.EndpointProtocolA2A,
			Port:     8002,
		}
	}
	return &openchoreov1alpha1.Workload{
		ObjectMeta: metav1.ObjectMeta{Name: project + "-" + agent + "-workload", Namespace: "default"},
		Spec: openchoreov1alpha1.WorkloadSpec{
			Owner: openchoreov1alpha1.WorkloadOwner{ProjectName: project, AgentName: agent},
			WorkloadTemplateSpec: openchoreov1alpha1.WorkloadTemplateSpec{
				Container: openchoreov1alpha1.Container{Image: "agent"},
				Endpoints: eps,
			},
		},
	}
}

func agentBackend(name, agent, endpoint string, weight int32) openchoreov1alpha1.EndpointBackendRef {
	return openchoreov1alpha1.EndpointBackendRef{
		Name:   name,
		Kind:   openchoreov1alpha1.EndpointBackendKindAgent,
		Agent:  &openchoreov1alpha1.EndpointAgentBackend{Name: agent, Endpoint: endpoint},
		Weight: ptr.To(weight),
	}
}

func newEndpoint(
	name, project string, typeRef openchoreov1alpha1.EndpointTypeRef, backends ...openchoreov1alpha1.EndpointBackendRef,
) *openchoreov1alpha1.Endpoint {
	return &openchoreov1alpha1.Endpoint{
		ObjectMeta: metav1.ObjectMeta{
			Name:       name,
			Namespace:  "default",
			Finalizers: []string{EndpointFinalizer},
		},
		Spec: openchoreov1alpha1.EndpointSpec{
			Owner:       openchoreov1alpha1.EndpointOwner{ProjectName: project},
			Type:        typeRef,
			Visibility:  []openchoreov1alpha1.EndpointVisibility{openchoreov1alpha1.EndpointVisibilityExternal},
			BackendRefs: backends,
		},
	}
}

func clusterTypeRef(name string) openchoreov1alpha1.EndpointTypeRef {
	return openchoreov1alpha1.EndpointTypeRef{Kind: openchoreov1alpha1.EndpointTypeRefKindClusterEndpointType, Name: name}
}

// create persists objects and registers their cleanup.
func create(objs ...client.Object) {
	for _, obj := range objs {
		Expect(k8sClient.Create(ctx, obj)).To(Succeed())
		DeferCleanup(func() { _ = k8sClient.Delete(ctx, obj) })
	}
}

var _ = Describe("Endpoint Controller", func() {
	var reconciler *Reconciler

	BeforeEach(func() {
		reconciler = &Reconciler{Client: k8sClient, Scheme: k8sClient.Scheme()}
	})

	// reconcileAndGet reconciles ep once and returns its persisted state.
	reconcileAndGet := func(ep *openchoreov1alpha1.Endpoint) *openchoreov1alpha1.Endpoint {
		_, err := reconciler.Reconcile(ctx, reconcile.Request{NamespacedName: client.ObjectKeyFromObject(ep)})
		Expect(err).NotTo(HaveOccurred())
		updated := &openchoreov1alpha1.Endpoint{}
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(ep), updated)).To(Succeed())
		return updated
	}

	expectReady := func(ep *openchoreov1alpha1.Endpoint, status metav1.ConditionStatus, reason string) *metav1.Condition {
		cond := meta.FindStatusCondition(ep.Status.Conditions, string(ConditionReady))
		Expect(cond).NotTo(BeNil(), "expected Ready condition to be set")
		Expect(cond.Status).To(Equal(status))
		Expect(cond.Reason).To(Equal(reason))
		return cond
	}

	It("rejects an Endpoint name longer than 63 characters", func() {
		// The name is carried as a label value on what the Endpoint renders.
		name := strings.Repeat("a", 64)
		ep := newEndpoint(name, "shop", clusterTypeRef("any"), componentBackend("stable", "greeter", "http", 1))
		err := k8sClient.Create(ctx, ep)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("metadata.name must be at most 63 characters"))

		ep = newEndpoint(name[:63], "shop", clusterTypeRef("any"), componentBackend("stable", "greeter", "http", 1))
		ep.Finalizers = nil
		Expect(k8sClient.Create(ctx, ep)).To(Succeed())
		Expect(k8sClient.Delete(ctx, ep)).To(Succeed())
	})

	It("admits project visibility on its own and releases it", func() {
		cet := newClusterEndpointType("cet-project", "")
		ep := newEndpoint("ep-project", "p-project", clusterTypeRef(cet.Name),
			componentBackend("stable", "greeter", "http", 1))
		ep.Spec.Visibility = []openchoreov1alpha1.EndpointVisibility{openchoreov1alpha1.EndpointVisibilityProject}
		create(cet, newWorkload("p-project", "greeter", "http"), ep)

		updated := reconcileAndGet(ep)
		expectReady(updated, metav1.ConditionTrue, string(ReasonReconciled))
		Expect(updated.Status.LatestRelease).NotTo(BeNil())
		release := &openchoreov1alpha1.EndpointRelease{}
		Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: "default", Name: updated.Status.LatestRelease.Name},
			release)).To(Succeed())
		DeferCleanup(func() { _ = k8sClient.Delete(ctx, release) })
		Expect(release.Spec.Visibility).To(ConsistOf(openchoreov1alpha1.EndpointVisibilityProject))
	})

	It("admits project visibility beside the other scopes", func() {
		ep := newEndpoint("ep-project-all", "shop", clusterTypeRef("any"), componentBackend("stable", "greeter", "http", 1))
		ep.Finalizers = nil
		ep.Spec.Visibility = []openchoreov1alpha1.EndpointVisibility{
			openchoreov1alpha1.EndpointVisibilityProject, openchoreov1alpha1.EndpointVisibilityNamespace,
			openchoreov1alpha1.EndpointVisibilityInternal, openchoreov1alpha1.EndpointVisibilityExternal,
		}
		Expect(k8sClient.Create(ctx, ep)).To(Succeed())
		Expect(k8sClient.Delete(ctx, ep)).To(Succeed())
	})

	It("sets Ready=False, Reason=EndpointTypeNotFound when the referenced type does not exist", func() {
		ep := newEndpoint("ep-missing-type", "p-missing-type", clusterTypeRef("does-not-exist"),
			componentBackend("stable", "greeter", "http", 1))
		create(ep)

		updated := reconcileAndGet(ep)
		cond := expectReady(updated, metav1.ConditionFalse, string(ReasonEndpointTypeNotFound))
		Expect(cond.Message).To(ContainSubstring(`ClusterEndpointType "does-not-exist" not found`))
		Expect(updated.Status.LatestRelease).To(BeNil())
	})

	It("cuts an EndpointRelease snapshotting the Endpoint and its ClusterEndpointType", func() {
		cet := newClusterEndpointType("cet-release", pathPrefixSchema)
		ep := newEndpoint("ep-release", "p-release", clusterTypeRef(cet.Name),
			componentBackend("stable", "greeter", "http", 90),
			componentBackend("canary", "greeter-v2", "http", 10))
		ep.Spec.Parameters = &runtime.RawExtension{Raw: []byte(`{"pathPrefix":"/greeter"}`)}
		create(cet,
			newWorkload("p-release", "greeter", "http"),
			newWorkload("p-release", "greeter-v2", "http"),
			ep)

		updated := reconcileAndGet(ep)
		expectReady(updated, metav1.ConditionTrue, string(ReasonReconciled))
		Expect(updated.Status.LatestRelease).NotTo(BeNil())
		Expect(updated.Status.LatestRelease.Name).To(Equal(ep.Name + "-" + updated.Status.LatestRelease.Hash))

		release := &openchoreov1alpha1.EndpointRelease{}
		Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: "default", Name: updated.Status.LatestRelease.Name},
			release)).To(Succeed())
		DeferCleanup(func() { _ = k8sClient.Delete(ctx, release) })

		Expect(release.Spec.Owner).To(Equal(openchoreov1alpha1.EndpointReleaseOwner{
			ProjectName: "p-release", EndpointName: ep.Name,
		}))
		Expect(release.Spec.EndpointType.Kind).To(Equal(openchoreov1alpha1.EndpointTypeRefKindClusterEndpointType))
		Expect(release.Spec.EndpointType.Name).To(Equal(cet.Name))
		Expect(release.Spec.EndpointType.Spec.Resources).To(HaveLen(1))
		Expect(release.Spec.Visibility).To(Equal(ep.Spec.Visibility))
		Expect(release.Spec.BackendRefs).To(Equal(updated.Spec.BackendRefs))
		Expect(string(release.Spec.Parameters.Raw)).To(MatchJSON(`{"pathPrefix":"/greeter"}`))
	})

	It("keeps the same release when nothing changed and cuts a new one when the spec changes", func() {
		cet := newClusterEndpointType("cet-rehash", pathPrefixSchema)
		ep := newEndpoint("ep-rehash", "p-rehash", clusterTypeRef(cet.Name),
			componentBackend("stable", "greeter", "http", 1))
		create(cet, newWorkload("p-rehash", "greeter", "http"), ep)

		first := reconcileAndGet(ep).Status.LatestRelease
		Expect(first).NotTo(BeNil())
		DeferCleanup(func() {
			_ = k8sClient.Delete(ctx, &openchoreov1alpha1.EndpointRelease{
				ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: first.Name},
			})
		})

		Expect(reconcileAndGet(ep).Status.LatestRelease).To(Equal(first), "an unchanged spec must not cut a new release")

		current := &openchoreov1alpha1.Endpoint{}
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(ep), current)).To(Succeed())
		current.Spec.BackendRefs[0].Weight = ptr.To[int32](5)
		Expect(k8sClient.Update(ctx, current)).To(Succeed())

		second := reconcileAndGet(ep).Status.LatestRelease
		Expect(second).NotTo(BeNil())
		DeferCleanup(func() {
			_ = k8sClient.Delete(ctx, &openchoreov1alpha1.EndpointRelease{
				ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: second.Name},
			})
		})
		Expect(second.Name).NotTo(Equal(first.Name))

		// The earlier release is left in place for bindings still pinned to it.
		Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: "default", Name: first.Name},
			&openchoreov1alpha1.EndpointRelease{})).To(Succeed())
	})

	It("resolves a namespaced EndpointType when kind is omitted", func() {
		et := &openchoreov1alpha1.EndpointType{
			ObjectMeta: metav1.ObjectMeta{Name: "et-namespaced", Namespace: "default"},
			Spec: openchoreov1alpha1.EndpointTypeSpec{
				Resources: []openchoreov1alpha1.ResourceTemplate{{
					ID:       "route",
					Template: &runtime.RawExtension{Raw: []byte(routeTemplate)},
				}},
			},
		}
		ep := newEndpoint("ep-namespaced", "p-namespaced", openchoreov1alpha1.EndpointTypeRef{Name: et.Name},
			componentBackend("stable", "greeter", "http", 1))
		create(et, newWorkload("p-namespaced", "greeter", "http"), ep)

		updated := reconcileAndGet(ep)
		expectReady(updated, metav1.ConditionTrue, string(ReasonReconciled))
		DeferCleanup(func() {
			_ = k8sClient.Delete(ctx, &openchoreov1alpha1.EndpointRelease{
				ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: updated.Status.LatestRelease.Name},
			})
		})

		release := &openchoreov1alpha1.EndpointRelease{}
		Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: "default", Name: updated.Status.LatestRelease.Name},
			release)).To(Succeed())
		Expect(release.Spec.EndpointType.Kind).To(Equal(openchoreov1alpha1.EndpointTypeRefKindEndpointType))
	})

	It("accepts omitted parameters that the schema defaults", func() {
		cet := newClusterEndpointType("cet-defaults", pathPrefixSchema)
		ep := newEndpoint("ep-defaults", "p-defaults", clusterTypeRef(cet.Name),
			componentBackend("stable", "greeter", "http", 1))
		create(cet, newWorkload("p-defaults", "greeter", "http"), ep)

		updated := reconcileAndGet(ep)
		expectReady(updated, metav1.ConditionTrue, string(ReasonReconciled))
		DeferCleanup(func() {
			_ = k8sClient.Delete(ctx, &openchoreov1alpha1.EndpointRelease{
				ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: updated.Status.LatestRelease.Name},
			})
		})
	})

	It("sets Ready=False, Reason=InvalidParameters and cuts no release when parameters violate the schema", func() {
		cet := newClusterEndpointType("cet-invalid-params", pathPrefixSchema)
		ep := newEndpoint("ep-invalid-params", "p-invalid-params", clusterTypeRef(cet.Name),
			componentBackend("stable", "greeter", "http", 1))
		ep.Spec.Parameters = &runtime.RawExtension{Raw: []byte(`{"pathPrefix":42}`)}
		create(cet, newWorkload("p-invalid-params", "greeter", "http"), ep)

		updated := reconcileAndGet(ep)
		cond := expectReady(updated, metav1.ConditionFalse, string(ReasonInvalidParameters))
		Expect(cond.Message).To(ContainSubstring("pathPrefix"))
		Expect(updated.Status.LatestRelease).To(BeNil())
	})

	It("sets Ready=False, Reason=BackendNotFound when a backend component has no Workload", func() {
		cet := newClusterEndpointType("cet-no-workload", "")
		ep := newEndpoint("ep-no-workload", "p-no-workload", clusterTypeRef(cet.Name),
			componentBackend("stable", "greeter", "http", 1),
			componentBackend("canary", "missing", "http", 1))
		create(cet, newWorkload("p-no-workload", "greeter", "http"), ep)

		updated := reconcileAndGet(ep)
		cond := expectReady(updated, metav1.ConditionFalse, string(ReasonBackendNotFound))
		Expect(cond.Message).To(Equal(`backend "canary": component "missing" in project "p-no-workload" has no Workload`))
		Expect(updated.Status.LatestRelease).To(BeNil())
	})

	It("sets Ready=False, Reason=InvalidMatch when a backend's match lists a header twice", func() {
		cet := newClusterEndpointType("cet-invalid-match", "")
		canary := componentBackend("canary", "greeter", "http", 0)
		canary.Match = &openchoreov1alpha1.EndpointMatch{Headers: []openchoreov1alpha1.EndpointHeaderMatch{
			{Name: "X-Canary", Value: "true"},
			{Name: "x-canary", Value: "yes"},
		}}
		ep := newEndpoint("ep-invalid-match", "p-invalid-match", clusterTypeRef(cet.Name),
			componentBackend("stable", "greeter", "http", 1), canary)
		create(cet, newWorkload("p-invalid-match", "greeter", "http"), ep)

		updated := reconcileAndGet(ep)
		cond := expectReady(updated, metav1.ConditionFalse, string(ReasonInvalidMatch))
		Expect(cond.Message).To(Equal(`backend "canary": match: header "x-canary" appears more than once`))
		Expect(updated.Status.LatestRelease).To(BeNil())
	})

	It("does not match a Workload of the same component name in another project", func() {
		cet := newClusterEndpointType("cet-other-project", "")
		ep := newEndpoint("ep-other-project", "p-mine", clusterTypeRef(cet.Name),
			componentBackend("stable", "greeter", "http", 1))
		create(cet, newWorkload("p-theirs", "greeter", "http"), ep)

		updated := reconcileAndGet(ep)
		expectReady(updated, metav1.ConditionFalse, string(ReasonBackendNotFound))
	})

	It("accepts a backend whose workload endpoint declares no visibility", func() {
		cet := newClusterEndpointType("cet-no-visibility", "")
		ep := newEndpoint("ep-no-visibility", "p-no-visibility", clusterTypeRef(cet.Name),
			componentBackend("stable", "greeter", "http", 1))
		w := newWorkload("p-no-visibility", "greeter", "http")
		w.Spec.Endpoints["http"] = openchoreov1alpha1.WorkloadEndpoint{
			Protocol: openchoreov1alpha1.EndpointProtocolHTTP,
			Port:     8080,
		}
		create(cet, w, ep)

		updated := reconcileAndGet(ep)
		expectReady(updated, metav1.ConditionTrue, string(ReasonReconciled))
		DeferCleanup(func() {
			_ = k8sClient.Delete(ctx, &openchoreov1alpha1.EndpointRelease{
				ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: updated.Status.LatestRelease.Name},
			})
		})
	})

	It("reports every offending backend, taking the reason from the first", func() {
		cet := newClusterEndpointType("cet-mixed", "")
		ep := newEndpoint("ep-mixed", "p-mixed", clusterTypeRef(cet.Name),
			componentBackend("stable", "greeter", "grpc", 1),
			componentBackend("canary", "missing", "http", 1))
		create(cet, newWorkload("p-mixed", "greeter", "http"), ep)

		updated := reconcileAndGet(ep)
		cond := expectReady(updated, metav1.ConditionFalse, string(ReasonBackendNotFound))
		Expect(cond.Message).To(ContainSubstring(`backend "stable": component "greeter" has no workload endpoint "grpc"`))
		Expect(cond.Message).To(ContainSubstring(`backend "canary": component "missing" in project "p-mixed" has no Workload`))
	})

	It("sets Ready=False, Reason=BackendNotFound naming the available endpoints when the workload endpoint is missing", func() {
		cet := newClusterEndpointType("cet-no-endpoint", "")
		ep := newEndpoint("ep-no-endpoint", "p-no-endpoint", clusterTypeRef(cet.Name),
			componentBackend("stable", "greeter", "grpc", 1))
		create(cet, newWorkload("p-no-endpoint", "greeter", "http", "admin"), ep)

		updated := reconcileAndGet(ep)
		cond := expectReady(updated, metav1.ConditionFalse, string(ReasonBackendNotFound))
		Expect(cond.Message).To(Equal(
			`backend "stable": component "greeter" has no workload endpoint "grpc" (available: admin, http)`))
		Expect(updated.Status.LatestRelease).To(BeNil())
	})

	It("checks a backend on a release line against that line's Workload, not the main line's", func() {
		cet := newClusterEndpointType("cet-line", "")
		mainLine := newWorkload("p-line", "greeter", "http")
		nextLine := newWorkload("p-line", "greeter", "grpc")
		nextLine.Name = "p-line-greeter-next"
		nextLine.Spec.Owner.ReleaseLine = "next"
		lineRef := componentBackend("next", "greeter", "http", 1)
		lineRef.Component.ReleaseLine = "next"
		otherLineRef := componentBackend("other", "greeter", "http", 1)
		otherLineRef.Component.ReleaseLine = "other"
		ep := newEndpoint("ep-line", "p-line", clusterTypeRef(cet.Name),
			componentBackend("stable", "greeter", "http", 1), lineRef, otherLineRef)
		create(cet, mainLine, nextLine, ep)

		updated := reconcileAndGet(ep)
		cond := expectReady(updated, metav1.ConditionFalse, string(ReasonBackendNotFound))
		Expect(cond.Message).NotTo(ContainSubstring(`backend "stable"`))
		Expect(cond.Message).To(ContainSubstring(
			`backend "next": release line "next" of component "greeter" has no workload endpoint "http" (available: grpc)`))
		Expect(cond.Message).To(ContainSubstring(
			`backend "other": release line "other" of component "greeter" in project "p-line" has no Workload`))
	})

	Describe("agent backends", func() {
		It("releases an Endpoint routing to an agent's workload endpoint", func() {
			cet := newClusterEndpointType("cet-agent", "")
			ep := newEndpoint("ep-agent", "p-agent", clusterTypeRef(cet.Name),
				agentBackend("agent", "billing-agent", "a2a", 1))
			create(cet, newAgentWorkload("p-agent", "billing-agent", "a2a"), ep)

			updated := reconcileAndGet(ep)
			expectReady(updated, metav1.ConditionTrue, string(ReasonReconciled))

			release := &openchoreov1alpha1.EndpointRelease{}
			Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: "default", Name: updated.Status.LatestRelease.Name}, release)).To(Succeed())
			DeferCleanup(func() { _ = k8sClient.Delete(ctx, release) })
			Expect(release.Spec.BackendRefs).To(HaveLen(1))
			Expect(release.Spec.BackendRefs[0].Kind).To(Equal(openchoreov1alpha1.EndpointBackendKindAgent))
			Expect(release.Spec.BackendRefs[0].Agent).To(Equal(
				&openchoreov1alpha1.EndpointAgentBackend{Name: "billing-agent", Endpoint: "a2a"}))
			Expect(release.Spec.BackendRefs[0].Component).To(BeNil())
		})

		It("sets Ready=False, Reason=BackendNotFound when a backend agent has no Workload", func() {
			cet := newClusterEndpointType("cet-agent-no-workload", "")
			ep := newEndpoint("ep-agent-no-workload", "p-agent-no-workload", clusterTypeRef(cet.Name),
				agentBackend("agent", "billing-agent", "a2a", 1))
			// A component of the agent's name is not the agent, and neither is the
			// agent of another project.
			create(cet, ep,
				newWorkload("p-agent-no-workload", "billing-agent", "a2a"),
				newAgentWorkload("p-other", "billing-agent", "a2a"))

			updated := reconcileAndGet(ep)
			cond := expectReady(updated, metav1.ConditionFalse, string(ReasonBackendNotFound))
			Expect(cond.Message).To(Equal(
				`backend "agent": agent "billing-agent" in project "p-agent-no-workload" has no Workload`))
			Expect(updated.Status.LatestRelease).To(BeNil())
		})

		It("does not take an agent's Workload for a component backend of the same name", func() {
			cet := newClusterEndpointType("cet-agent-as-component", "")
			ep := newEndpoint("ep-agent-as-component", "p-agent-as-component", clusterTypeRef(cet.Name),
				componentBackend("stable", "billing-agent", "a2a", 1))
			create(cet, ep, newAgentWorkload("p-agent-as-component", "billing-agent", "a2a"))

			updated := reconcileAndGet(ep)
			cond := expectReady(updated, metav1.ConditionFalse, string(ReasonBackendNotFound))
			Expect(cond.Message).To(Equal(
				`backend "stable": component "billing-agent" in project "p-agent-as-component" has no Workload`))
		})

		It("names the available endpoints when the agent's workload endpoint is missing", func() {
			cet := newClusterEndpointType("cet-agent-no-endpoint", "")
			ep := newEndpoint("ep-agent-no-endpoint", "p-agent-no-endpoint", clusterTypeRef(cet.Name),
				agentBackend("agent", "support-triage", "mcp", 1))
			create(cet, newAgentWorkload("p-agent-no-endpoint", "support-triage", "a2a"), ep)

			updated := reconcileAndGet(ep)
			cond := expectReady(updated, metav1.ConditionFalse, string(ReasonBackendNotFound))
			Expect(cond.Message).To(Equal(
				`backend "agent": agent "support-triage" has no workload endpoint "mcp" (available: a2a)`))
		})

		// inlineAgent returns an Agent that carries its workload inline, as one
		// that is not built by OpenChoreo does.
		inlineAgent := func(project, name string, endpoints ...string) *openchoreov1alpha1.Agent {
			agent := newAgent(project, name)
			agent.Spec.Workload = &newAgentWorkload(project, name, endpoints...).Spec.WorkloadTemplateSpec
			return agent
		}

		It("accepts an endpoint of the workload an Agent carries inline", func() {
			cet := newClusterEndpointType("cet-agent-inline", "")
			ep := newEndpoint("ep-agent-inline", "p-agent-inline", clusterTypeRef(cet.Name),
				agentBackend("agent", "inline-agent", "a2a", 1))
			create(cet, inlineAgent("p-agent-inline", "inline-agent", "a2a"), ep)

			updated := reconcileAndGet(ep)
			expectReady(updated, metav1.ConditionTrue, string(ReasonReconciled))
			DeferCleanup(func() {
				_ = k8sClient.Delete(ctx, &openchoreov1alpha1.EndpointRelease{
					ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: updated.Status.LatestRelease.Name},
				})
			})
		})

		It("names the endpoints of the inline workload when the one a backend routes to is missing", func() {
			cet := newClusterEndpointType("cet-agent-inline-missing", "")
			ep := newEndpoint("ep-agent-inline-missing", "p-agent-inline-missing", clusterTypeRef(cet.Name),
				agentBackend("agent", "inline-agent-missing", "mcp", 1))
			// The Agent's own workload counts, not a Workload left behind by an earlier build.
			create(cet, ep,
				inlineAgent("p-agent-inline-missing", "inline-agent-missing", "a2a", "admin"),
				newAgentWorkload("p-agent-inline-missing", "inline-agent-missing", "mcp"))

			updated := reconcileAndGet(ep)
			cond := expectReady(updated, metav1.ConditionFalse, string(ReasonBackendNotFound))
			Expect(cond.Message).To(Equal(
				`backend "agent": agent "inline-agent-missing" has no workload endpoint "mcp" (available: a2a, admin)`))
		})

		It("does not take the inline workload of an agent of another project", func() {
			cet := newClusterEndpointType("cet-agent-inline-foreign", "")
			ep := newEndpoint("ep-agent-inline-foreign", "p-agent-inline-mine", clusterTypeRef(cet.Name),
				agentBackend("agent", "inline-agent-foreign", "a2a", 1))
			create(cet, ep, inlineAgent("p-agent-inline-theirs", "inline-agent-foreign", "a2a"))

			updated := reconcileAndGet(ep)
			cond := expectReady(updated, metav1.ConditionFalse, string(ReasonBackendNotFound))
			Expect(cond.Message).To(Equal(
				`backend "agent": agent "inline-agent-foreign" in project "p-agent-inline-mine" has no Workload`))
		})

		DescribeTable("admits only the payload that matches the backend's kind",
			func(edit func(*openchoreov1alpha1.EndpointBackendRef), message string) {
				ref := agentBackend("agent", "billing-agent", "a2a", 1)
				edit(&ref)
				ep := newEndpoint("ep-agent-union", "p-agent-union", clusterTypeRef("cet-agent-union"), ref)
				err := k8sClient.Create(ctx, ep)
				Expect(err).To(HaveOccurred())
				Expect(err.Error()).To(ContainSubstring(message))
			},
			Entry("kind Agent without an agent", func(ref *openchoreov1alpha1.EndpointBackendRef) {
				ref.Agent = nil
			}, "agent must be set when kind is Agent"),
			Entry("an agent under the default kind", func(ref *openchoreov1alpha1.EndpointBackendRef) {
				ref.Kind = ""
			}, "agent may be set only when kind is Agent"),
			Entry("kind Agent with a component beside the agent", func(ref *openchoreov1alpha1.EndpointBackendRef) {
				ref.Component = &openchoreov1alpha1.EndpointComponentBackend{Name: "greeter", Endpoint: "http"}
			}, "component may be set only when kind is Component"),
			Entry("kind Component with only an agent", func(ref *openchoreov1alpha1.EndpointBackendRef) {
				ref.Kind = openchoreov1alpha1.EndpointBackendKindComponent
			}, "component must be set when kind is Component"),
			Entry("an unknown kind", func(ref *openchoreov1alpha1.EndpointBackendRef) {
				ref.Kind = "Service"
			}, `Unsupported value: "Service"`),
		)
	})
})
