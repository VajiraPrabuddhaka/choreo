// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package clusteragenttype

import (
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
)

var _ = Describe("ClusterAgentType Controller", func() {
	Context("When reconciling a ClusterAgentType resource", func() {
		const name = "test-clusteragenttype"
		key := types.NamespacedName{Name: name}

		It("should successfully reconcile the resource", func() {
			By("Creating the ClusterAgentType resource")
			cat := &openchoreov1alpha1.ClusterAgentType{}
			err := k8sClient.Get(ctx, key, cat)
			if err != nil && errors.IsNotFound(err) {
				cat = &openchoreov1alpha1.ClusterAgentType{
					ObjectMeta: metav1.ObjectMeta{Name: name},
					Spec: openchoreov1alpha1.ClusterAgentTypeSpec{
						WorkloadType: openchoreov1alpha1.AgentWorkloadTypeAgentSandbox,
						AllowedTraits: []openchoreov1alpha1.ClusterTraitRef{
							{Kind: openchoreov1alpha1.ClusterTraitRefKindClusterTrait, Name: "caller-grants"},
						},
						Resources: []openchoreov1alpha1.AgentResourceTemplate{{
							ID:        "pool",
							ReadyWhen: "${has(applied.pool.status)}",
							Template: &runtime.RawExtension{
								Raw: []byte(`{"apiVersion":"extensions.agents.x-k8s.io/v1beta1","kind":"SandboxWarmPool","metadata":{"name":"${metadata.name}"}}`),
							},
						}},
					},
				}
				Expect(k8sClient.Create(ctx, cat)).To(Succeed())
			}

			By("Reconciling the ClusterAgentType resource")
			r := &Reconciler{Client: k8sClient, Scheme: k8sClient.Scheme()}
			_, err = r.Reconcile(ctx, reconcile.Request{NamespacedName: key})
			Expect(err).NotTo(HaveOccurred())

			By("Checking the ClusterAgentType resource exists")
			Eventually(func() error {
				return k8sClient.Get(ctx, key, cat)
			}, time.Second*10, time.Millisecond*500).Should(Succeed())

			By("Converting it to its namespace-scoped form")
			spec := cat.Spec.ToAgentTypeSpec()
			Expect(spec.AllowedTraits).To(ConsistOf(openchoreov1alpha1.TraitRef{
				Kind: openchoreov1alpha1.TraitRefKindClusterTrait, Name: "caller-grants",
			}))
			Expect(spec.ReadyWhenByID()).To(HaveKeyWithValue("pool", "${has(applied.pool.status)}"))

			By("Cleaning up the ClusterAgentType resource")
			Expect(k8sClient.Delete(ctx, cat)).To(Succeed())
		})
	})
})
