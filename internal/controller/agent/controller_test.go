// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
)

const (
	testNamespace = "default"
	testProject   = "customer-support"
	testType      = "agent-service-test"
	timeout       = 20 * time.Second
	interval      = 200 * time.Millisecond
)

// readyCondition returns the Ready condition of the Agent, or nil.
func readyCondition(name string) func() *metav1.Condition {
	return func() *metav1.Condition {
		a := &openchoreov1alpha1.Agent{}
		if err := k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: testNamespace}, a); err != nil {
			return nil
		}
		c := meta.FindStatusCondition(a.Status.Conditions, string(ConditionReady))
		if c == nil || c.ObservedGeneration != a.Generation {
			return nil
		}
		return c
	}
}

func conditionWith(status metav1.ConditionStatus, reason string) func(*metav1.Condition) bool {
	return func(c *metav1.Condition) bool {
		return c != nil && c.Status == status && c.Reason == reason
	}
}

// agentFor returns an Agent of the test type with its workload inline.
func agentFor(name string) *openchoreov1alpha1.Agent {
	return &openchoreov1alpha1.Agent{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: testNamespace},
		Spec: openchoreov1alpha1.AgentSpec{
			Owner:      openchoreov1alpha1.AgentOwner{ProjectName: testProject},
			AgentType:  openchoreov1alpha1.AgentTypeRef{Kind: openchoreov1alpha1.AgentTypeRefKindClusterAgentType, Name: testType},
			AutoDeploy: true,
			Workload: &openchoreov1alpha1.WorkloadTemplateSpec{
				Container: openchoreov1alpha1.Container{Image: "registry.example/agents/" + name + "@sha256:0123"},
				Endpoints: map[string]openchoreov1alpha1.WorkloadEndpoint{
					"a2a": {Protocol: openchoreov1alpha1.EndpointProtocolHTTP, Port: 8080, AppProtocol: "a2a"},
				},
			},
			SystemPrompt: &openchoreov1alpha1.AgentSystemPrompt{Value: "Triage incoming support tickets."},
			Parameters:   &runtime.RawExtension{Raw: []byte(`{"maxTurns":15}`)},
			Models: &openchoreov1alpha1.AgentModels{
				Resources: []openchoreov1alpha1.WorkloadResourceDependency{{
					Ref: "llama-3-70b", EnvBindings: map[string]string{"baseUrl": "OPENAI_BASE_URL"},
				}},
			},
			Workspace: &openchoreov1alpha1.AgentWorkspace{Skills: []openchoreov1alpha1.AgentSkill{{
				Name: "refund-policy", Source: openchoreov1alpha1.AgentSkillSource{OCI: "registry.example/skills/refund-policy:2.0.1"},
			}}},
		},
	}
}

var _ = Describe("Agent Controller", Ordered, func() {
	BeforeAll(func() {
		By("creating the platform objects the agents use")
		objs := []client.Object{
			&openchoreov1alpha1.DeploymentPipeline{
				ObjectMeta: metav1.ObjectMeta{Name: "agents", Namespace: testNamespace},
				Spec: openchoreov1alpha1.DeploymentPipelineSpec{PromotionPaths: []openchoreov1alpha1.PromotionPath{{
					SourceEnvironmentRef:  openchoreov1alpha1.EnvironmentRef{Name: "development"},
					TargetEnvironmentRefs: []openchoreov1alpha1.TargetEnvironmentRef{{Name: "staging"}},
				}}},
			},
			&openchoreov1alpha1.Project{
				ObjectMeta: metav1.ObjectMeta{Name: testProject, Namespace: testNamespace},
				Spec: openchoreov1alpha1.ProjectSpec{
					DeploymentPipelineRef: openchoreov1alpha1.DeploymentPipelineRef{Name: "agents"},
					Type:                  openchoreov1alpha1.ProjectTypeRef{Kind: openchoreov1alpha1.ProjectTypeRefKindClusterProjectType, Name: "default"},
				},
			},
			&openchoreov1alpha1.ClusterTrait{ObjectMeta: metav1.ObjectMeta{Name: "caller-grants"}},
			&openchoreov1alpha1.Resource{
				ObjectMeta: metav1.ObjectMeta{Name: "llama-3-70b", Namespace: testNamespace},
				Spec: openchoreov1alpha1.ResourceSpec{
					Owner: openchoreov1alpha1.ResourceOwner{ProjectName: testProject},
					Type:  openchoreov1alpha1.ResourceTypeRef{Kind: openchoreov1alpha1.ResourceTypeRefKindClusterResourceType, Name: "self-hosted-llm"},
				},
			},
			&openchoreov1alpha1.ClusterAgentType{
				ObjectMeta: metav1.ObjectMeta{Name: testType},
				Spec: openchoreov1alpha1.ClusterAgentTypeSpec{
					WorkloadType: openchoreov1alpha1.AgentWorkloadTypeDeployment,
					Traits: []openchoreov1alpha1.ClusterComponentTypeTrait{{
						Kind: openchoreov1alpha1.ClusterTraitRefKindClusterTrait, Name: "caller-grants", InstanceName: "callers",
					}},
					Resources: []openchoreov1alpha1.AgentResourceTemplate{{
						ID: "deployment",
						Template: &runtime.RawExtension{Raw: []byte(
							`{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"${metadata.name}"}}`)},
					}},
				},
			},
		}
		for _, obj := range objs {
			Expect(k8sClient.Create(ctx, obj)).To(Succeed())
		}
	})

	It("cuts an AgentRelease and binds it in the first environment", func() {
		Expect(k8sClient.Create(ctx, agentFor("support-triage"))).To(Succeed())

		Eventually(readyCondition("support-triage"), timeout, interval).Should(
			Satisfy(conditionWith(metav1.ConditionTrue, string(ReasonAgentReleaseReady))))

		a := &openchoreov1alpha1.Agent{}
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: "support-triage", Namespace: testNamespace}, a)).To(Succeed())
		Expect(a.Finalizers).To(ContainElement(AgentFinalizer))
		Expect(a.Status.LatestRelease).NotTo(BeNil())

		release := &openchoreov1alpha1.AgentRelease{}
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: a.Status.LatestRelease.Name, Namespace: testNamespace}, release)).To(Succeed())
		Expect(release.Spec.Owner).To(Equal(openchoreov1alpha1.AgentReleaseOwner{ProjectName: testProject, AgentName: "support-triage"}))
		Expect(release.Spec.AgentType.Kind).To(Equal(openchoreov1alpha1.AgentTypeRefKindClusterAgentType))
		Expect(release.Spec.AgentType.Spec.Traits).To(HaveLen(1))
		Expect(release.Spec.Traits).To(HaveLen(1), "the embedded trait's spec is frozen")
		Expect(release.Spec.Agent.SystemPrompt).To(Equal("Triage incoming support tickets."))
		Expect(release.Spec.Agent.Models.Resources).To(HaveLen(1))
		Expect(release.Spec.Agent.Models.Resources[0].ResourceType).To(Equal("self-hosted-llm"))
		Expect(release.Spec.Skills).To(HaveLen(1))
		Expect(release.Spec.Skills[0].Ref).To(HavePrefix("registry.example/skills/refund-policy@sha256:"))
		Expect(release.Spec.Workload.Endpoints["a2a"].AppProtocol).To(Equal("a2a"))

		binding := &openchoreov1alpha1.AgentReleaseBinding{}
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: "support-triage-development", Namespace: testNamespace}, binding)).To(Succeed())
		Expect(binding.Spec.ReleaseName).To(Equal(release.Name))
		Expect(binding.Spec.Environment).To(Equal("development"))
	})

	It("cuts a new release when the Agent changes, and keeps the pin of an unchanged skill", func() {
		key := types.NamespacedName{Name: "support-triage", Namespace: testNamespace}
		a := &openchoreov1alpha1.Agent{}
		Expect(k8sClient.Get(ctx, key, a)).To(Succeed())
		first := a.Status.LatestRelease.Name
		pins := skills.Calls()

		Eventually(func() error {
			if err := k8sClient.Get(ctx, key, a); err != nil {
				return err
			}
			a.Spec.SystemPrompt = &openchoreov1alpha1.AgentSystemPrompt{
				Value: "Triage incoming support tickets, and hand invoices to the billing agent.",
			}
			return k8sClient.Update(ctx, a)
		}, timeout, interval).Should(Succeed())

		Eventually(func() string {
			b := &openchoreov1alpha1.AgentReleaseBinding{}
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: "support-triage-development", Namespace: testNamespace}, b); err != nil {
				return ""
			}
			return b.Spec.ReleaseName
		}, timeout, interval).ShouldNot(Or(BeEmpty(), Equal(first)))
		Expect(skills.Calls()).To(Equal(pins), "the skill's source did not change, so its pin is reused")
	})

	It("reports a missing type", func() {
		a := agentFor("no-type")
		a.Spec.AgentType.Name = "missing"
		Expect(k8sClient.Create(ctx, a)).To(Succeed())
		Eventually(readyCondition("no-type"), timeout, interval).Should(
			Satisfy(conditionWith(metav1.ConditionFalse, string(ReasonAgentTypeNotFound))))
	})

	It("reports a skill that cannot be pinned", func() {
		a := agentFor("git-skill")
		a.Spec.Workspace.Skills[0].Source = openchoreov1alpha1.AgentSkillSource{
			Git: &openchoreov1alpha1.AgentSkillGitSource{URL: "https://github.com/acme/support-runbooks", Path: "skills/triage-rubric"},
		}
		Expect(k8sClient.Create(ctx, a)).To(Succeed())
		Eventually(readyCondition("git-skill"), timeout, interval).Should(
			Satisfy(conditionWith(metav1.ConditionFalse, string(ReasonSkillNotPinned))))
	})

	It("reports a missing model Resource", func() {
		a := agentFor("no-model")
		a.Spec.Models.Resources[0].Ref = "missing-model"
		Expect(k8sClient.Create(ctx, a)).To(Succeed())
		Eventually(readyCondition("no-model"), timeout, interval).Should(
			Satisfy(conditionWith(metav1.ConditionFalse, string(ReasonResourceNotFound))))
	})

	It("refuses a trait that the type does not allow", func() {
		a := agentFor("extra-trait")
		a.Spec.Traits = []openchoreov1alpha1.ComponentTrait{{Kind: openchoreov1alpha1.TraitRefKindClusterTrait, Name: "hpa", InstanceName: "scale"}}
		Expect(k8sClient.Create(ctx, a)).To(Succeed())
		Eventually(readyCondition("extra-trait"), timeout, interval).Should(
			Satisfy(conditionWith(metav1.ConditionFalse, string(ReasonInvalidConfiguration))))
	})

	It("refuses an Agent that shares its name with a Component", func() {
		comp := &openchoreov1alpha1.Component{
			ObjectMeta: metav1.ObjectMeta{Name: "shared-name", Namespace: testNamespace},
			Spec: openchoreov1alpha1.ComponentSpec{
				Owner:         openchoreov1alpha1.ComponentOwner{ProjectName: testProject},
				ComponentType: openchoreov1alpha1.ComponentTypeRef{Kind: openchoreov1alpha1.ComponentTypeRefKindClusterComponentType, Name: "deployment/service"},
			},
		}
		Expect(k8sClient.Create(ctx, comp)).To(Succeed())
		Expect(k8sClient.Create(ctx, agentFor("shared-name"))).To(Succeed())
		Eventually(func() string {
			c := readyCondition("shared-name")()
			if c == nil {
				return ""
			}
			return c.Message
		}, timeout, interval).Should(ContainSubstring("cannot share a name"))
	})

	It("validates without releasing when autoDeploy is off", func() {
		a := agentFor("manual")
		a.Spec.AutoDeploy = false
		Expect(k8sClient.Create(ctx, a)).To(Succeed())
		Eventually(readyCondition("manual"), timeout, interval).Should(
			Satisfy(conditionWith(metav1.ConditionTrue, string(ReasonReconciled))))
		releases := &openchoreov1alpha1.AgentReleaseList{}
		Expect(k8sClient.List(ctx, releases, client.InNamespace(testNamespace))).To(Succeed())
		for _, r := range releases.Items {
			Expect(strings.HasPrefix(r.Name, "manual-")).To(BeFalse())
		}
	})

	It("freezes the system prompt of a workload file into the release, without its frontmatter", func() {
		const file = "---\nname: support-triage\ndescription: Triages incoming support tickets.\n---\n\nTriage incoming support tickets.\n"
		a := agentFor("prompt-file")
		a.Spec.Workload.Container.Files = []openchoreov1alpha1.FileVar{promptFile(file)}
		a.Spec.SystemPrompt = fromWorkloadFile("prompt.md")
		Expect(k8sClient.Create(ctx, a)).To(Succeed())
		Eventually(readyCondition("prompt-file"), timeout, interval).Should(
			Satisfy(conditionWith(metav1.ConditionTrue, string(ReasonAgentReleaseReady))))

		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(a), a)).To(Succeed())
		release := &openchoreov1alpha1.AgentRelease{}
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: a.Status.LatestRelease.Name, Namespace: testNamespace}, release)).To(Succeed())
		Expect(release.Spec.Agent.SystemPrompt).To(Equal("Triage incoming support tickets.\n"))
		Expect(release.Spec.Workload.Container.Files[0].Value).To(Equal(file), "the workload keeps the file as it is")
	})

	It("reports a system prompt that cannot be read, also without autoDeploy", func() {
		a := agentFor("broken-prompt")
		a.Spec.AutoDeploy = false
		a.Spec.Workload.Container.Files = []openchoreov1alpha1.FileVar{
			promptFile("---\nname: support-triage\nTriage incoming support tickets.\n"),
		}
		a.Spec.SystemPrompt = fromWorkloadFile("prompt.md")
		Expect(k8sClient.Create(ctx, a)).To(Succeed())
		Eventually(func() string {
			c := readyCondition("broken-prompt")()
			if c == nil || c.Status != metav1.ConditionFalse || c.Reason != string(ReasonSystemPromptNotResolved) {
				return ""
			}
			return c.Message
		}, timeout, interval).Should(ContainSubstring(`workload file "prompt.md": the frontmatter block that starts on line 1 has no closing "---" line`))

		By("closing the frontmatter block")
		Eventually(func() error {
			if err := k8sClient.Get(ctx, client.ObjectKeyFromObject(a), a); err != nil {
				return err
			}
			a.Spec.Workload.Container.Files[0].Value = "---\nname: support-triage\n---\nTriage incoming support tickets.\n"
			return k8sClient.Update(ctx, a)
		}, timeout, interval).Should(Succeed())
		Eventually(readyCondition("broken-prompt"), timeout, interval).Should(
			Satisfy(conditionWith(metav1.ConditionTrue, string(ReasonReconciled))))
	})

	It("deletes the Agent's bindings and releases with it", func() {
		key := types.NamespacedName{Name: "support-triage", Namespace: testNamespace}
		a := &openchoreov1alpha1.Agent{}
		Expect(k8sClient.Get(ctx, key, a)).To(Succeed())
		Expect(k8sClient.Delete(ctx, a)).To(Succeed())

		Eventually(func() bool {
			return apierrors.IsNotFound(k8sClient.Get(ctx, key, &openchoreov1alpha1.Agent{}))
		}, timeout, interval).Should(BeTrue())

		releases := &openchoreov1alpha1.AgentReleaseList{}
		Expect(k8sClient.List(ctx, releases, client.InNamespace(testNamespace))).To(Succeed())
		for _, r := range releases.Items {
			Expect(r.Spec.Owner.AgentName).NotTo(Equal("support-triage"))
		}
		bindings := &openchoreov1alpha1.AgentReleaseBindingList{}
		Expect(k8sClient.List(ctx, bindings, client.InNamespace(testNamespace))).To(Succeed())
		for _, b := range bindings.Items {
			Expect(b.Spec.Owner.AgentName).NotTo(Equal("support-triage"))
		}
	})
})

var _ = Describe("Agent system prompt check", func() {
	// The CRD refuses these Agents, so the check is called on them directly.
	DescribeTable("reports a workload file that the controller cannot read",
		func(files []openchoreov1alpha1.FileVar, message string) {
			a := agentFor("unreadable-prompt")
			a.Spec.Workload.Container.Files = files
			a.Spec.SystemPrompt = fromWorkloadFile("prompt.md")
			Expect(validateSystemPrompt(a)).To(BeFalse())

			c := meta.FindStatusCondition(a.Status.Conditions, string(ConditionReady))
			Expect(c).NotTo(BeNil())
			Expect(c.Status).To(Equal(metav1.ConditionFalse))
			Expect(c.Reason).To(Equal(string(ReasonSystemPromptNotResolved)))
			Expect(c.Message).To(Equal("Cannot read the system prompt: " + message))
		},
		Entry("a missing file", []openchoreov1alpha1.FileVar{
			{Key: "config.yaml", MountPath: "/etc/agent", Value: "maxTurns: 15\n"},
		}, `spec.workload.container.files has no file "prompt.md"`),
		Entry("a file from secretKeyRef", []openchoreov1alpha1.FileVar{{
			Key: "prompt.md", MountPath: "/etc/agent",
			ValueFrom: &openchoreov1alpha1.EnvVarValueFrom{
				SecretKeyRef: &openchoreov1alpha1.SecretKeyRef{Name: "prompts", Key: "support-triage"},
			},
		}}, `workload file "prompt.md" has no inline value, and a file from secretKeyRef cannot be read`),
	)

	It("passes an inline value and a readable workload file", func() {
		a := agentFor("readable-prompt")
		Expect(validateSystemPrompt(a)).To(BeTrue())

		a.Spec.Workload.Container.Files = []openchoreov1alpha1.FileVar{promptFile("Triage incoming support tickets.\n")}
		a.Spec.SystemPrompt = fromWorkloadFile("prompt.md")
		Expect(validateSystemPrompt(a)).To(BeTrue())
		Expect(a.Status.Conditions).To(BeEmpty())
	})
})
