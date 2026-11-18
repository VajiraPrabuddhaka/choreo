// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agentreleasebinding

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

var _ = Describe("AgentReleaseBinding Controller", func() {
	Context("When reconciling an AgentReleaseBinding resource", func() {
		const name = "support-triage-development"
		key := types.NamespacedName{Name: name, Namespace: "default"}

		It("should successfully reconcile the resource", func() {
			By("Creating the AgentReleaseBinding resource")
			binding := &openchoreov1alpha1.AgentReleaseBinding{}
			err := k8sClient.Get(ctx, key, binding)
			if err != nil && errors.IsNotFound(err) {
				binding = &openchoreov1alpha1.AgentReleaseBinding{
					ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
					Spec: openchoreov1alpha1.AgentReleaseBindingSpec{
						Owner:       openchoreov1alpha1.AgentReleaseBindingOwner{ProjectName: "customer-support", AgentName: "support-triage"},
						Environment: "development",
						ReleaseName: "support-triage-6f9c2d",
						AgentTypeEnvironmentConfigs: &runtime.RawExtension{
							Raw: []byte(`{"replicas":1,"callers":{"groups":["support-engineers"]}}`),
						},
					},
				}
				Expect(k8sClient.Create(ctx, binding)).To(Succeed())
			}

			By("Reconciling the AgentReleaseBinding resource")
			r := &Reconciler{Client: k8sClient, Scheme: k8sClient.Scheme()}
			_, err = r.Reconcile(ctx, reconcile.Request{NamespacedName: key})
			Expect(err).NotTo(HaveOccurred())

			By("Checking the AgentReleaseBinding resource exists with the default state")
			Eventually(func() error {
				return k8sClient.Get(ctx, key, binding)
			}, time.Second*10, time.Millisecond*500).Should(Succeed())
			Expect(binding.Spec.State).To(Equal(openchoreov1alpha1.ReleaseStateActive))

			By("Refusing a change of environment")
			binding.Spec.Environment = "production"
			err = k8sClient.Update(ctx, binding)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("spec.environment is immutable"))

			By("Cleaning up the AgentReleaseBinding resource")
			Expect(k8sClient.Get(ctx, key, binding)).To(Succeed())
			Expect(k8sClient.Delete(ctx, binding)).To(Succeed())
		})
	})
})
