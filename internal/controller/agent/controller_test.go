// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
)

var _ = Describe("Agent Controller", func() {
	Context("When reconciling an Agent resource", func() {
		const name = "test-agent"
		key := types.NamespacedName{Name: name, Namespace: "default"}

		It("should successfully reconcile the resource", func() {
			By("Creating the Agent resource")
			a := &openchoreov1alpha1.Agent{}
			err := k8sClient.Get(ctx, key, a)
			if err != nil && errors.IsNotFound(err) {
				a = newValidAgent(name)
				Expect(k8sClient.Create(ctx, a)).To(Succeed())
			}

			By("Reconciling the Agent resource")
			r := &Reconciler{Client: k8sClient, Scheme: k8sClient.Scheme()}
			_, err = r.Reconcile(ctx, reconcile.Request{NamespacedName: key})
			Expect(err).NotTo(HaveOccurred())

			By("Checking the Agent resource exists")
			Eventually(func() error {
				return k8sClient.Get(ctx, key, a)
			}, time.Second*10, time.Millisecond*500).Should(Succeed())

			By("Cleaning up the Agent resource")
			Expect(k8sClient.Delete(ctx, a)).To(Succeed())
		})
	})
})
