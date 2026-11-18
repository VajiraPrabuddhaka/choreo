// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agenttype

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

func resource(id, kind, readyWhen string) openchoreov1alpha1.AgentResourceTemplate {
	return openchoreov1alpha1.AgentResourceTemplate{
		ID:        id,
		ReadyWhen: readyWhen,
		Template: &runtime.RawExtension{
			Raw: []byte(`{"apiVersion":"v1","kind":"` + kind + `","metadata":{"name":"${metadata.name}"}}`),
		},
	}
}

func agentType(name, workloadType string, resources ...openchoreov1alpha1.AgentResourceTemplate) *openchoreov1alpha1.AgentType {
	return &openchoreov1alpha1.AgentType{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec: openchoreov1alpha1.AgentTypeSpec{
			WorkloadType: workloadType,
			Resources:    resources,
		},
	}
}

var _ = Describe("AgentType Controller", func() {
	Context("When reconciling an AgentType resource", func() {
		const name = "test-agenttype"
		key := types.NamespacedName{Name: name, Namespace: "default"}

		It("should successfully reconcile the resource", func() {
			By("Creating the AgentType resource")
			at := &openchoreov1alpha1.AgentType{}
			err := k8sClient.Get(ctx, key, at)
			if err != nil && errors.IsNotFound(err) {
				at = agentType(name, openchoreov1alpha1.AgentWorkloadTypeDeployment, resource("deployment", "Deployment", ""))
				Expect(k8sClient.Create(ctx, at)).To(Succeed())
			}

			By("Reconciling the AgentType resource")
			r := &Reconciler{Client: k8sClient, Scheme: k8sClient.Scheme()}
			_, err = r.Reconcile(ctx, reconcile.Request{NamespacedName: key})
			Expect(err).NotTo(HaveOccurred())

			By("Checking the AgentType resource exists")
			Eventually(func() error {
				return k8sClient.Get(ctx, key, at)
			}, time.Second*10, time.Millisecond*500).Should(Succeed())

			By("Refusing a change of workloadType")
			at.Spec.WorkloadType = openchoreov1alpha1.AgentWorkloadTypeAgentSandbox
			at.Spec.Resources[0].ReadyWhen = "${true}"
			err = k8sClient.Update(ctx, at)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("spec.workloadType cannot be changed after creation"))

			By("Cleaning up the AgentType resource")
			Expect(k8sClient.Get(ctx, key, at)).To(Succeed())
			Expect(k8sClient.Delete(ctx, at)).To(Succeed())
		})
	})

	Context("When validating an AgentType at admission", func() {
		It("refuses a deployment type without a resource with the id deployment", func() {
			at := agentType("no-deployment-id", openchoreov1alpha1.AgentWorkloadTypeDeployment, resource("main", "Deployment", ""))
			err := k8sClient.Create(ctx, at)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("a deployment type needs a resource with the id deployment"))
		})

		It("refuses an agent-sandbox type without readyWhen", func() {
			at := agentType("sandbox-no-ready", openchoreov1alpha1.AgentWorkloadTypeAgentSandbox, resource("pool", "SandboxWarmPool", ""))
			err := k8sClient.Create(ctx, at)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("needs at least one resource with readyWhen"))
		})

		It("accepts an agent-substrate type with readyWhen", func() {
			at := agentType("substrate-ok", openchoreov1alpha1.AgentWorkloadTypeAgentSubstrate,
				resource("agent", "Agent", "${has(applied.agent.status)}"))
			Expect(k8sClient.Create(ctx, at)).To(Succeed())
			Expect(k8sClient.Delete(ctx, at)).To(Succeed())
		})

		It("refuses readyWhen together with forEach", func() {
			r := resource("pool", "SandboxWarmPool", "${true}")
			r.ForEach = "${[1, 2]}"
			r.Var = "item"
			at := agentType("foreach-ready", openchoreov1alpha1.AgentWorkloadTypeAgentSandbox, r)
			err := k8sClient.Create(ctx, at)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("readyWhen cannot be set on a resource with forEach"))
		})

		It("refuses a workloadType of a ComponentType", func() {
			at := agentType("proxy-type", "proxy", resource("deployment", "Deployment", ""))
			err := k8sClient.Create(ctx, at)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("spec.workloadType"))
		})
	})
})
