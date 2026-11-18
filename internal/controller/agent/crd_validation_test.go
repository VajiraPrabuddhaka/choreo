// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
)

// newValidAgent returns an Agent that the CRD accepts: the support-triage agent of
// the design, with its workload inline.
func newValidAgent(name string) *openchoreov1alpha1.Agent {
	return &openchoreov1alpha1.Agent{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec: openchoreov1alpha1.AgentSpec{
			Owner:     openchoreov1alpha1.AgentOwner{ProjectName: "customer-support"},
			AgentType: openchoreov1alpha1.AgentTypeRef{Kind: openchoreov1alpha1.AgentTypeRefKindClusterAgentType, Name: "agent-service"},
			Workload: &openchoreov1alpha1.WorkloadTemplateSpec{
				Container: openchoreov1alpha1.Container{Image: "registry.example/agents/support-triage@sha256:0123"},
				Endpoints: map[string]openchoreov1alpha1.WorkloadEndpoint{
					"a2a": {Protocol: openchoreov1alpha1.EndpointProtocolHTTP, Port: 8080},
				},
			},
			SystemPrompt: "Triage incoming support tickets.",
			Models: &openchoreov1alpha1.AgentModels{
				Resources: []openchoreov1alpha1.WorkloadResourceDependency{{
					Ref:         "llama-3-70b",
					EnvBindings: map[string]string{"baseUrl": "OPENAI_BASE_URL"},
				}},
			},
			Tools: &openchoreov1alpha1.AgentTools{
				MCP: []openchoreov1alpha1.AgentMCPTool{{
					WorkloadConnection: openchoreov1alpha1.WorkloadConnection{
						Project: "support-platform", Component: "zendesk-mcp", Name: "mcp", Visibility: "namespace",
						EnvBindings: openchoreov1alpha1.ConnectionEnvBindings{Address: "ZENDESK_MCP_URL"},
					},
					Tools:      []string{"search_tickets"},
					OnBehalfOf: openchoreov1alpha1.OnBehalfOfCaller,
				}},
				A2A: []openchoreov1alpha1.AgentA2ATool{{
					Project: "billing", Agent: "billing-agent", Name: "a2a", Visibility: "namespace",
					EnvBindings: openchoreov1alpha1.ConnectionEnvBindings{Address: "BILLING_AGENT_URL"},
				}},
			},
			Workspace: &openchoreov1alpha1.AgentWorkspace{
				Skills: []openchoreov1alpha1.AgentSkill{
					{Name: "triage-rubric", Source: openchoreov1alpha1.AgentSkillSource{
						Git: &openchoreov1alpha1.AgentSkillGitSource{URL: "https://github.com/acme/support-runbooks", Path: "skills/triage-rubric", Revision: "v1.0.0"},
					}},
					{Name: "refund-policy", Source: openchoreov1alpha1.AgentSkillSource{OCI: "registry.example/skills/refund-policy:2.0.1"}},
				},
			},
		},
	}
}

var _ = Describe("Agent CRD validation", func() {
	It("accepts the design's Agent and defaults onBehalfOf to self", func() {
		a := newValidAgent("crd-valid")
		Expect(k8sClient.Create(ctx, a)).To(Succeed())
		Expect(a.Spec.Tools.A2A[0].OnBehalfOf).To(Equal(openchoreov1alpha1.OnBehalfOfSelf))
		Expect(a.Spec.Tools.MCP[0].OnBehalfOf).To(Equal(openchoreov1alpha1.OnBehalfOfCaller))
		Expect(k8sClient.Delete(ctx, a)).To(Succeed())
	})

	It("refuses workload together with workflow", func() {
		a := newValidAgent("crd-workload-workflow")
		a.Spec.Workflow = &openchoreov1alpha1.ComponentWorkflowConfig{Name: "dockerfile-builder"}
		err := k8sClient.Create(ctx, a)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("spec.workload and spec.workflow cannot both be set"))
	})

	It("refuses autoBuild without workflow", func() {
		a := newValidAgent("crd-autobuild")
		a.Spec.AutoBuild = ptr.To(true)
		err := k8sClient.Create(ctx, a)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("spec.autoBuild needs spec.workflow"))
	})

	It("refuses a skill with two sources", func() {
		a := newValidAgent("crd-skill-sources")
		a.Spec.Workspace.Skills[1].Source.Git = &openchoreov1alpha1.AgentSkillGitSource{URL: "https://github.com/acme/skills"}
		err := k8sClient.Create(ctx, a)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("set exactly one of git and oci"))
	})

	It("refuses a skill without a source", func() {
		a := newValidAgent("crd-skill-nosource")
		a.Spec.Workspace.Skills[1].Source = openchoreov1alpha1.AgentSkillSource{}
		err := k8sClient.Create(ctx, a)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("set exactly one of git and oci"))
	})

	It("refuses two skills with the same name", func() {
		a := newValidAgent("crd-skill-dup")
		a.Spec.Workspace.Skills[1].Name = "triage-rubric"
		err := k8sClient.Create(ctx, a)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("Duplicate value"))
	})

	It("refuses an onBehalfOf value outside self and caller", func() {
		a := newValidAgent("crd-obo")
		a.Spec.Tools.MCP[0].OnBehalfOf = "anyone"
		err := k8sClient.Create(ctx, a)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("onBehalfOf"))
	})

	It("accepts systemPromptFrom in place of systemPrompt", func() {
		a := newValidAgent("crd-prompt-from")
		a.Spec.SystemPrompt = ""
		a.Spec.SystemPromptFrom = &openchoreov1alpha1.AgentSystemPromptSource{
			ConfigMapKeyRef: openchoreov1alpha1.ConfigMapKeyRef{Name: "support-triage-prompt", Key: "prompt.md"},
		}
		Expect(k8sClient.Create(ctx, a)).To(Succeed())
		stored := &openchoreov1alpha1.Agent{}
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(a), stored)).To(Succeed())
		Expect(stored.Spec.SystemPromptFrom).To(Equal(a.Spec.SystemPromptFrom), "the schema keeps the field")
		Expect(k8sClient.Delete(ctx, a)).To(Succeed())
	})

	It("refuses systemPrompt together with systemPromptFrom", func() {
		a := newValidAgent("crd-prompt-both")
		a.Spec.SystemPromptFrom = &openchoreov1alpha1.AgentSystemPromptSource{
			ConfigMapKeyRef: openchoreov1alpha1.ConfigMapKeyRef{Name: "support-triage-prompt", Key: "prompt.md"},
		}
		err := k8sClient.Create(ctx, a)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("spec.systemPrompt and spec.systemPromptFrom cannot both be set"))
	})

	It("refuses a change of agentType", func() {
		a := newValidAgent("crd-type-immutable")
		Expect(k8sClient.Create(ctx, a)).To(Succeed())
		// The controller may update the Agent in between, so retry on a fresh copy
		// until the update reaches validation.
		Eventually(func() string {
			current := &openchoreov1alpha1.Agent{}
			if err := k8sClient.Get(ctx, client.ObjectKeyFromObject(a), current); err != nil {
				return err.Error()
			}
			current.Spec.AgentType.Name = "agent-kagent"
			if err := k8sClient.Update(ctx, current); err != nil {
				return err.Error()
			}
			return "updated"
		}).Should(ContainSubstring("spec.agentType cannot be changed after creation"))
		Expect(k8sClient.Delete(ctx, a)).To(Succeed())
	})
})
