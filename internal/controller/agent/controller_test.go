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
	testWorkflow  = "dockerfile-builder"
	builtAgent    = "built-agent"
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

// notResolvedMessage returns the message of the Agent's Ready condition when it is
// False with SystemPromptNotResolved, or "".
func notResolvedMessage(name string) func() string {
	return func() string {
		c := readyCondition(name)()
		if c == nil || c.Status != metav1.ConditionFalse || c.Reason != string(ReasonSystemPromptNotResolved) {
			return ""
		}
		return c.Message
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
					"a2a": {Protocol: openchoreov1alpha1.EndpointProtocolA2A, Port: 8080},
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

// agentThatBuilds returns an Agent of the test type that builds its image through the
// test workflow, and reads its system prompt from the prompt.md of its build.
func agentThatBuilds() *openchoreov1alpha1.Agent {
	a := agentFor(builtAgent)
	a.Spec.Workload = nil
	a.Spec.Workflow = &openchoreov1alpha1.ComponentWorkflowConfig{
		Kind: openchoreov1alpha1.WorkflowRefKindClusterWorkflow, Name: testWorkflow,
	}
	a.Spec.SystemPrompt = fromPromptFile()
	return a
}

// workloadOfBuild returns the Workload that the build of builtAgent writes.
func workloadOfBuild() *openchoreov1alpha1.Workload {
	return &openchoreov1alpha1.Workload{
		ObjectMeta: metav1.ObjectMeta{Name: builtAgent + "-workload", Namespace: testNamespace},
		Spec: openchoreov1alpha1.WorkloadSpec{
			Owner: openchoreov1alpha1.WorkloadOwner{ProjectName: testProject, AgentName: builtAgent},
			WorkloadTemplateSpec: openchoreov1alpha1.WorkloadTemplateSpec{
				Container: openchoreov1alpha1.Container{
					Image: "registry.example/agents/built-agent:v1-abc123",
					Files: []openchoreov1alpha1.FileVar{promptFile("---\nname: built-agent\n---\nTriage incoming support tickets.\n")},
				},
				Endpoints: map[string]openchoreov1alpha1.WorkloadEndpoint{
					"a2a": {Protocol: openchoreov1alpha1.EndpointProtocolA2A, Port: 8080},
				},
			},
		},
	}
}

// boundRelease returns the AgentRelease that builtAgent has bound in the first
// environment, or nil.
func boundRelease() *openchoreov1alpha1.AgentRelease {
	b := &openchoreov1alpha1.AgentReleaseBinding{}
	if err := k8sClient.Get(ctx, types.NamespacedName{Name: builtAgent + "-development", Namespace: testNamespace}, b); err != nil {
		return nil
	}
	r := &openchoreov1alpha1.AgentRelease{}
	if err := k8sClient.Get(ctx, types.NamespacedName{Name: b.Spec.ReleaseName, Namespace: testNamespace}, r); err != nil {
		return nil
	}
	return r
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
			&openchoreov1alpha1.ClusterWorkflow{
				ObjectMeta: metav1.ObjectMeta{Name: testWorkflow},
				Spec: openchoreov1alpha1.ClusterWorkflowSpec{RunTemplate: &runtime.RawExtension{
					Raw: []byte(`{"apiVersion":"argoproj.io/v1alpha1","kind":"Workflow","metadata":{"generateName":"build-"}}`),
				}},
			},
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
					AllowedWorkflows: []openchoreov1alpha1.ClusterWorkflowRef{{
						Kind: openchoreov1alpha1.ClusterWorkflowRefKindClusterWorkflow, Name: testWorkflow,
					}},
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
		Expect(release.Spec.Workload.Endpoints["a2a"].Port).To(Equal(int32(8080)))
		Expect(release.Spec.Workload.Endpoints["a2a"].EffectiveProtocol()).To(Equal(openchoreov1alpha1.EndpointProtocolA2A))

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
		a.Spec.SystemPrompt = fromPromptFile()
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
		a.Spec.SystemPrompt = fromPromptFile()
		Expect(k8sClient.Create(ctx, a)).To(Succeed())
		Eventually(notResolvedMessage("broken-prompt"), timeout, interval).Should(Equal(
			`Cannot read the system prompt: workload file "prompt.md": the frontmatter block that starts on line 1 has no closing "---" line`))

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

	DescribeTable("reports a workload file that the controller cannot read",
		func(name string, files []openchoreov1alpha1.FileVar, message string) {
			a := agentFor(name)
			a.Spec.AutoDeploy = false
			a.Spec.Workload.Container.Files = files
			a.Spec.SystemPrompt = fromPromptFile()
			Expect(k8sClient.Create(ctx, a)).To(Succeed())
			Eventually(notResolvedMessage(name), timeout, interval).Should(Equal("Cannot read the system prompt: " + message))
		},
		Entry("a missing file", "prompt-missing", []openchoreov1alpha1.FileVar{
			{Key: "config.yaml", MountPath: "/etc/agent", Value: "maxTurns: 15\n"},
		}, `spec.workload.container.files has no file "prompt.md"`),
		Entry("a file from secretKeyRef", "prompt-secret", []openchoreov1alpha1.FileVar{{
			Key: "prompt.md", MountPath: "/etc/agent",
			ValueFrom: &openchoreov1alpha1.EnvVarValueFrom{
				SecretKeyRef: &openchoreov1alpha1.SecretKeyRef{Name: "prompts", Key: "support-triage"},
			},
		}}, `workload file "prompt.md" has no inline value, and a file from secretKeyRef cannot be read`),
	)

	It("waits for a build while an Agent that builds has no Workload", func() {
		Expect(k8sClient.Create(ctx, agentThatBuilds())).To(Succeed())
		Eventually(readyCondition(builtAgent), timeout, interval).Should(
			Satisfy(conditionWith(metav1.ConditionFalse, string(ReasonAwaitingBuild))))
		Expect(readyCondition(builtAgent)().Message).To(ContainSubstring("openchoreo.dev/agent=" + builtAgent))
		Consistently(boundRelease, "1s", interval).Should(BeNil())
	})

	It("releases the workload and the prompt of the Workload that the build wrote", func() {
		Expect(k8sClient.Create(ctx, workloadOfBuild())).To(Succeed())
		Eventually(readyCondition(builtAgent), timeout, interval).Should(
			Satisfy(conditionWith(metav1.ConditionTrue, string(ReasonAgentReleaseReady))))
		Eventually(boundRelease, timeout, interval).ShouldNot(BeNil())
		release := boundRelease()
		Expect(release.Spec.Workload.Container.Image).To(Equal("registry.example/agents/built-agent:v1-abc123"))
		Expect(release.Spec.Agent.SystemPrompt).To(Equal("Triage incoming support tickets.\n"),
			"the prompt of the built Workload's file, without its frontmatter")
		Expect(release.Spec.Workload.Endpoints["a2a"].EffectiveProtocol()).To(Equal(openchoreov1alpha1.EndpointProtocolA2A),
			"the A2A endpoint of the built Workload")
	})

	It("cuts a new release when the build writes a new image", func() {
		first := boundRelease().Name
		Eventually(func() error {
			w := &openchoreov1alpha1.Workload{}
			if err := k8sClient.Get(ctx, types.NamespacedName{Name: builtAgent + "-workload", Namespace: testNamespace}, w); err != nil {
				return err
			}
			w.Spec.Container.Image = "registry.example/agents/built-agent:v2-def456"
			return k8sClient.Update(ctx, w)
		}, timeout, interval).Should(Succeed())
		Eventually(func() string {
			if r := boundRelease(); r != nil && r.Name != first {
				return r.Spec.Workload.Container.Image
			}
			return ""
		}, timeout, interval).Should(Equal("registry.example/agents/built-agent:v2-def456"))
	})

	It("deletes the Workload that the build wrote with the Agent", func() {
		Expect(k8sClient.Delete(ctx, agentThatBuilds())).To(Succeed())
		Eventually(func() bool {
			return apierrors.IsNotFound(k8sClient.Get(ctx,
				types.NamespacedName{Name: builtAgent + "-workload", Namespace: testNamespace}, &openchoreov1alpha1.Workload{}))
		}, timeout, interval).Should(BeTrue())
		Eventually(func() bool {
			return apierrors.IsNotFound(k8sClient.Get(ctx,
				types.NamespacedName{Name: builtAgent, Namespace: testNamespace}, &openchoreov1alpha1.Agent{}))
		}, timeout, interval).Should(BeTrue())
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
