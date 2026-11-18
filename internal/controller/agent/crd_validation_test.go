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
			SystemPrompt: &openchoreov1alpha1.AgentSystemPrompt{Value: "Triage incoming support tickets."},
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

// promptFile is a prompt.md file of an Agent's workload with an inline value.
func promptFile(value string) openchoreov1alpha1.FileVar {
	return openchoreov1alpha1.FileVar{Key: "prompt.md", MountPath: "/etc/agent", Value: value}
}

// fromWorkloadFile is a system prompt that is read from the workload file with the
// given key.
func fromWorkloadFile(key string) *openchoreov1alpha1.AgentSystemPrompt {
	return &openchoreov1alpha1.AgentSystemPrompt{
		ValueFrom: &openchoreov1alpha1.AgentSystemPromptValueFrom{WorkloadFile: key},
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

	It("accepts a system prompt from a workload file", func() {
		const file = "---\nname: support-triage\n---\nTriage incoming support tickets.\n"
		a := newValidAgent("crd-prompt-file")
		a.Spec.Workload.Container.Files = []openchoreov1alpha1.FileVar{promptFile(file)}
		a.Spec.SystemPrompt = fromWorkloadFile("prompt.md")
		Expect(k8sClient.Create(ctx, a)).To(Succeed())

		stored := &openchoreov1alpha1.Agent{}
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(a), stored)).To(Succeed())
		Expect(stored.Spec.SystemPrompt).To(Equal(fromWorkloadFile("prompt.md")))
		Expect(stored.Spec.Workload.Container.Files[0].Value).To(Equal(file))
		Expect(k8sClient.Delete(ctx, a)).To(Succeed())
	})

	It("refuses a system prompt with both value and valueFrom", func() {
		a := newValidAgent("crd-prompt-both")
		a.Spec.Workload.Container.Files = []openchoreov1alpha1.FileVar{promptFile("Triage incoming support tickets.")}
		a.Spec.SystemPrompt.ValueFrom = &openchoreov1alpha1.AgentSystemPromptValueFrom{WorkloadFile: "prompt.md"}
		err := k8sClient.Create(ctx, a)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("set exactly one of value and valueFrom"))
	})

	It("refuses a system prompt with neither value nor valueFrom", func() {
		a := newValidAgent("crd-prompt-neither")
		a.Spec.SystemPrompt = &openchoreov1alpha1.AgentSystemPrompt{}
		err := k8sClient.Create(ctx, a)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("set exactly one of value and valueFrom"))
	})

	It("refuses a workload file that the workload does not have", func() {
		a := newValidAgent("crd-prompt-unknown")
		a.Spec.Workload.Container.Files = []openchoreov1alpha1.FileVar{promptFile("Triage incoming support tickets.")}
		a.Spec.SystemPrompt = fromWorkloadFile("system-prompt.md")
		err := k8sClient.Create(ctx, a)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("needs a file with that key in spec.workload.container.files"))

		By("refusing it on an Agent without a workload too")
		a = newValidAgent("crd-prompt-no-workload")
		a.Spec.Workload = nil
		a.Spec.SystemPrompt = fromWorkloadFile("prompt.md")
		err = k8sClient.Create(ctx, a)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("needs a file with that key in spec.workload.container.files"))
	})

	It("refuses a workload file from secretKeyRef", func() {
		a := newValidAgent("crd-prompt-secret")
		a.Spec.Workload.Container.Files = []openchoreov1alpha1.FileVar{{
			Key: "prompt.md", MountPath: "/etc/agent",
			ValueFrom: &openchoreov1alpha1.EnvVarValueFrom{
				SecretKeyRef: &openchoreov1alpha1.SecretKeyRef{Name: "prompts", Key: "support-triage"},
			},
		}}
		a.Spec.SystemPrompt = fromWorkloadFile("prompt.md")
		err := k8sClient.Create(ctx, a)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("needs a file with an inline value"))
		Expect(err.Error()).NotTo(ContainSubstring("needs a file with that key"), "the file exists")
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
