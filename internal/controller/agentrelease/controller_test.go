// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agentrelease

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

var _ = Describe("AgentRelease Controller", func() {
	Context("When reconciling an AgentRelease resource", func() {
		const name = "test-agentrelease"
		key := types.NamespacedName{Name: name, Namespace: "default"}

		It("should successfully reconcile the resource and keep it immutable", func() {
			By("Creating the AgentRelease resource")
			release := &openchoreov1alpha1.AgentRelease{}
			err := k8sClient.Get(ctx, key, release)
			if err != nil && errors.IsNotFound(err) {
				release = &openchoreov1alpha1.AgentRelease{
					ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
					Spec: openchoreov1alpha1.AgentReleaseSpec{
						Owner: openchoreov1alpha1.AgentReleaseOwner{ProjectName: "customer-support", AgentName: "support-triage"},
						AgentType: openchoreov1alpha1.AgentReleaseAgentType{
							Kind: openchoreov1alpha1.AgentTypeRefKindClusterAgentType,
							Name: "agent-service",
							Spec: openchoreov1alpha1.AgentTypeSpec{
								WorkloadType: openchoreov1alpha1.AgentWorkloadTypeDeployment,
								Resources: []openchoreov1alpha1.AgentResourceTemplate{{
									ID: "deployment",
									Template: &runtime.RawExtension{
										Raw: []byte(`{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"${metadata.name}"}}`),
									},
								}},
							},
						},
						Workload: openchoreov1alpha1.WorkloadTemplateSpec{
							Container: openchoreov1alpha1.Container{Image: "registry.example/agent@sha256:0123"},
						},
						Agent: openchoreov1alpha1.AgentReleaseEntries{SystemPrompt: "Triage tickets."},
						Workspace: openchoreov1alpha1.AgentWorkspace{Volumes: []openchoreov1alpha1.AgentWorkspaceVolume{{
							Name: "triage-rubric", Type: "skill",
							Parameters: &runtime.RawExtension{Raw: []byte(`{"image":"registry.example/skills/triage-rubric@sha256:1111"}`)},
						}}},
					},
				}
				Expect(k8sClient.Create(ctx, release)).To(Succeed())
			}

			By("Reconciling the AgentRelease resource")
			r := &Reconciler{Client: k8sClient, Scheme: k8sClient.Scheme()}
			_, err = r.Reconcile(ctx, reconcile.Request{NamespacedName: key})
			Expect(err).NotTo(HaveOccurred())

			By("Checking the AgentRelease resource exists")
			Eventually(func() error {
				return k8sClient.Get(ctx, key, release)
			}, time.Second*10, time.Millisecond*500).Should(Succeed())

			By("Refusing a change to the frozen system prompt")
			release.Spec.Agent.SystemPrompt = "Something else."
			err = k8sClient.Update(ctx, release)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("spec.agent is immutable"))

			By("Cleaning up the AgentRelease resource")
			Expect(k8sClient.Get(ctx, key, release)).To(Succeed())
			Expect(k8sClient.Delete(ctx, release)).To(Succeed())
		})
	})
})
