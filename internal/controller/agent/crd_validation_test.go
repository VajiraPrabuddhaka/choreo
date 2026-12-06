// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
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
					"a2a": {Protocol: openchoreov1alpha1.EndpointProtocolA2A, Port: 8080},
				},
			},
			SystemPrompt: &openchoreov1alpha1.AgentSystemPrompt{Value: "Triage incoming support tickets."},
			Models: &openchoreov1alpha1.AgentModels{
				Resources: []openchoreov1alpha1.WorkloadResourceDependency{{
					Ref:         "llama-3-70b",
					EnvBindings: map[string]string{"baseUrl": "OPENAI_BASE_URL"},
				}},
				Endpoints: []openchoreov1alpha1.AgentModelEndpoint{{
					Ref: "claude-sonnet", Project: "ai-platform", Visibility: openchoreov1alpha1.EndpointVisibilityNamespace,
					EnvBindings: map[string]string{
						"provider": "MODEL_PROVIDER", "model": "MODEL_NAME", "baseUrl": "ANTHROPIC_BASE_URL",
					},
				}},
			},
			Tools: &openchoreov1alpha1.AgentTools{
				MCP: []openchoreov1alpha1.AgentMCPTool{{
					Component: &openchoreov1alpha1.AgentMCPComponentTarget{
						Project: "support-platform", Name: "zendesk-mcp", Endpoint: "mcp",
					},
					EnvBindings: openchoreov1alpha1.ConnectionEnvBindings{Address: "ZENDESK_MCP_URL"},
					Tools:       []string{"search_tickets"},
				}},
				A2A: []openchoreov1alpha1.AgentA2ATool{{
					Agent:       &openchoreov1alpha1.AgentA2AAgentTarget{Project: "billing", Name: "billing-agent", Endpoint: "a2a"},
					EnvBindings: openchoreov1alpha1.ConnectionEnvBindings{Address: "BILLING_AGENT_URL"},
				}},
			},
			Workspace: &openchoreov1alpha1.AgentWorkspace{
				Volumes: []openchoreov1alpha1.AgentWorkspaceVolume{
					{Name: "support-runbooks", Type: "git", Parameters: &runtime.RawExtension{
						Raw: []byte(`{"url":"https://github.com/acme/support-runbooks","revision":"v1.0.0"}`),
					}},
					{Name: "refund-policy", Type: "skill", Parameters: &runtime.RawExtension{
						Raw: []byte(`{"image":"registry.example/skills/refund-policy:2.0.1"}`),
					}},
				},
			},
		},
	}
}

// promptFile is a prompt.md file of an Agent's workload with an inline value.
func promptFile(value string) openchoreov1alpha1.FileVar {
	return openchoreov1alpha1.FileVar{Key: "prompt.md", MountPath: "/etc/agent", Value: value}
}

// fromPromptFile is a system prompt that is read from the workload file prompt.md.
func fromPromptFile() *openchoreov1alpha1.AgentSystemPrompt {
	return &openchoreov1alpha1.AgentSystemPrompt{
		ValueFrom: &openchoreov1alpha1.AgentSystemPromptValueFrom{WorkloadFile: "prompt.md"},
	}
}

var _ = Describe("Agent CRD validation", func() {
	It("accepts the design's Agent", func() {
		a := newValidAgent("crd-valid")
		Expect(k8sClient.Create(ctx, a)).To(Succeed())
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
		a.Spec.SystemPrompt = fromPromptFile()
		Expect(k8sClient.Create(ctx, a)).To(Succeed())

		stored := &openchoreov1alpha1.Agent{}
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(a), stored)).To(Succeed())
		Expect(stored.Spec.SystemPrompt).To(Equal(fromPromptFile()))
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

	It("keeps a workspace volume as written", func() {
		a := newValidAgent("crd-volume")
		Expect(k8sClient.Create(ctx, a)).To(Succeed())

		stored := &openchoreov1alpha1.Agent{}
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(a), stored)).To(Succeed())
		Expect(stored.Spec.Workspace.Volumes).To(HaveLen(2))
		Expect(stored.Spec.Workspace.Volumes[0].Type).To(Equal("git"))
		Expect(string(stored.Spec.Workspace.Volumes[0].Parameters.Raw)).To(
			MatchJSON(`{"url":"https://github.com/acme/support-runbooks","revision":"v1.0.0"}`),
			"the parameters of a volume have no schema, and are kept as written")
		Expect(stored.Spec.Workspace.Volumes[1].Type).To(Equal("skill"))
		Expect(k8sClient.Delete(ctx, a)).To(Succeed())
	})

	It("accepts a workspace volume without parameters", func() {
		a := newValidAgent("crd-volume-noparams")
		a.Spec.Workspace.Volumes[1] = openchoreov1alpha1.AgentWorkspaceVolume{Name: "scratch", Type: "scratch"}
		Expect(k8sClient.Create(ctx, a)).To(Succeed())
		Expect(k8sClient.Delete(ctx, a)).To(Succeed())
	})

	It("refuses a workspace volume without a type", func() {
		a := newValidAgent("crd-volume-notype")
		a.Spec.Workspace.Volumes[1].Type = ""
		err := k8sClient.Create(ctx, a)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("spec.workspace.volumes[1].type"))
	})

	It("refuses parameters of a workspace volume that are not an object", func() {
		a := newValidAgent("crd-volume-params")
		a.Spec.Workspace.Volumes[1].Parameters = &runtime.RawExtension{Raw: []byte(`"registry.example/skills/refund-policy:2.0.1"`)}
		err := k8sClient.Create(ctx, a)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("spec.workspace.volumes[1].parameters"))
	})

	It("refuses two workspace volumes with the same name", func() {
		a := newValidAgent("crd-volume-dup")
		a.Spec.Workspace.Volumes[1].Name = "support-runbooks"
		err := k8sClient.Create(ctx, a)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("Duplicate value"))
	})

	It("keeps the output bindings of a model Endpoint", func() {
		a := newValidAgent("crd-model-endpoint")
		Expect(k8sClient.Create(ctx, a)).To(Succeed())

		stored := &openchoreov1alpha1.Agent{}
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(a), stored)).To(Succeed())
		Expect(stored.Spec.Models.Endpoints).To(Equal([]openchoreov1alpha1.AgentModelEndpoint{{
			Ref: "claude-sonnet", Project: "ai-platform", Visibility: openchoreov1alpha1.EndpointVisibilityNamespace,
			EnvBindings: map[string]string{
				"provider": "MODEL_PROVIDER", "model": "MODEL_NAME", "baseUrl": "ANTHROPIC_BASE_URL",
			},
		}}))
		Expect(k8sClient.Delete(ctx, a)).To(Succeed())
	})

	It("refuses a model Endpoint without a ref", func() {
		a := newValidAgent("crd-model-endpoint-noref")
		a.Spec.Models.Endpoints[0].Ref = ""
		err := k8sClient.Create(ctx, a)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("spec.models.endpoints[0].ref"))
	})

	It("refuses a model Endpoint that binds an output to an empty env name", func() {
		a := newValidAgent("crd-model-endpoint-emptyenv")
		a.Spec.Models.Endpoints[0].EnvBindings["baseUrl"] = ""
		err := k8sClient.Create(ctx, a)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("envBindings keys (output names) and values (env var names) cannot be empty"))
	})

	It("refuses a model Endpoint without a visibility", func() {
		a := newValidAgent("crd-model-endpoint-novis")
		a.Spec.Models.Endpoints[0].Visibility = ""
		err := k8sClient.Create(ctx, a)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("spec.models.endpoints[0].visibility"))
	})

	It("refuses two model Endpoints with the same ref", func() {
		a := newValidAgent("crd-model-endpoint-dup")
		a.Spec.Models.Endpoints = append(a.Spec.Models.Endpoints, openchoreov1alpha1.AgentModelEndpoint{
			Ref: "claude-sonnet", Visibility: openchoreov1alpha1.EndpointVisibilityNamespace,
		})
		err := k8sClient.Create(ctx, a)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("Duplicate value"))
	})

	It("accepts an MCP server behind an Endpoint", func() {
		a := newValidAgent("crd-mcp-endpoint")
		a.Spec.Tools.MCP = append(a.Spec.Tools.MCP, openchoreov1alpha1.AgentMCPTool{
			Endpoint: &openchoreov1alpha1.AgentToolEndpointTarget{
				Project: "support-platform", Name: "support-tools", Visibility: openchoreov1alpha1.EndpointVisibilityInternal,
			},
			EnvBindings: openchoreov1alpha1.ConnectionEnvBindings{Address: "SUPPORT_TOOLS_MCP_URL"},
			Tools:       []string{"search_tickets", "get_issue"},
		})
		Expect(k8sClient.Create(ctx, a)).To(Succeed())

		stored := &openchoreov1alpha1.Agent{}
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(a), stored)).To(Succeed())
		Expect(stored.Spec.Tools.MCP).To(HaveLen(2))
		Expect(stored.Spec.Tools.MCP[0].Component).To(Equal(&openchoreov1alpha1.AgentMCPComponentTarget{
			Project: "support-platform", Name: "zendesk-mcp", Endpoint: "mcp",
		}))
		Expect(stored.Spec.Tools.MCP[1].Endpoint).To(Equal(&openchoreov1alpha1.AgentToolEndpointTarget{
			Project: "support-platform", Name: "support-tools", Visibility: openchoreov1alpha1.EndpointVisibilityInternal,
		}))
		Expect(k8sClient.Delete(ctx, a)).To(Succeed())
	})

	It("refuses an MCP server behind an Endpoint with a visibility outside the four levels", func() {
		a := newValidAgent("crd-mcp-endpoint-vis")
		a.Spec.Tools.MCP[0].Component = nil
		a.Spec.Tools.MCP[0].Endpoint = &openchoreov1alpha1.AgentToolEndpointTarget{Name: "support-tools", Visibility: "cluster"}
		err := k8sClient.Create(ctx, a)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("spec.tools.mcp[0].endpoint.visibility"))
	})

	It("refuses an MCP server with both a component and an endpoint", func() {
		a := newValidAgent("crd-mcp-both")
		a.Spec.Tools.MCP[0].Endpoint = &openchoreov1alpha1.AgentToolEndpointTarget{
			Name: "support-tools", Visibility: openchoreov1alpha1.EndpointVisibilityNamespace,
		}
		err := k8sClient.Create(ctx, a)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("set exactly one of component and endpoint"))
	})

	It("refuses an MCP server with neither a component nor an endpoint", func() {
		a := newValidAgent("crd-mcp-neither")
		a.Spec.Tools.MCP[0].Component = nil
		err := k8sClient.Create(ctx, a)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("set exactly one of component and endpoint"))
	})

	It("accepts another agent behind an Endpoint", func() {
		a := newValidAgent("crd-a2a-endpoint")
		a.Spec.Tools.A2A = append(a.Spec.Tools.A2A, openchoreov1alpha1.AgentA2ATool{
			Endpoint: &openchoreov1alpha1.AgentToolEndpointTarget{
				Project: "billing", Name: "billing-a2a", Visibility: openchoreov1alpha1.EndpointVisibilityNamespace,
			},
			EnvBindings: openchoreov1alpha1.ConnectionEnvBindings{Address: "BILLING_A2A_URL"},
		})
		Expect(k8sClient.Create(ctx, a)).To(Succeed())

		stored := &openchoreov1alpha1.Agent{}
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(a), stored)).To(Succeed())
		Expect(stored.Spec.Tools.A2A).To(HaveLen(2))
		Expect(stored.Spec.Tools.A2A[0].Agent).To(Equal(&openchoreov1alpha1.AgentA2AAgentTarget{
			Project: "billing", Name: "billing-agent", Endpoint: "a2a",
		}))
		Expect(stored.Spec.Tools.A2A[1].Endpoint).To(Equal(&openchoreov1alpha1.AgentToolEndpointTarget{
			Project: "billing", Name: "billing-a2a", Visibility: openchoreov1alpha1.EndpointVisibilityNamespace,
		}))
		Expect(k8sClient.Delete(ctx, a)).To(Succeed())
	})

	It("refuses another agent with both an agent and an endpoint", func() {
		a := newValidAgent("crd-a2a-both")
		a.Spec.Tools.A2A[0].Endpoint = &openchoreov1alpha1.AgentToolEndpointTarget{
			Name: "billing-a2a", Visibility: openchoreov1alpha1.EndpointVisibilityNamespace,
		}
		err := k8sClient.Create(ctx, a)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("set exactly one of agent and endpoint"))
	})

	It("refuses another agent with neither an agent nor an endpoint", func() {
		a := newValidAgent("crd-a2a-neither")
		a.Spec.Tools.A2A[0].Agent = nil
		err := k8sClient.Create(ctx, a)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("set exactly one of agent and endpoint"))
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

// newAgentWorkload returns a Workload that an Agent owns, as the Agent's build writes
// it.
func newAgentWorkload(name string) *openchoreov1alpha1.Workload {
	return &openchoreov1alpha1.Workload{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec: openchoreov1alpha1.WorkloadSpec{
			Owner: openchoreov1alpha1.WorkloadOwner{ProjectName: "customer-support", AgentName: "crd-agent"},
			WorkloadTemplateSpec: openchoreov1alpha1.WorkloadTemplateSpec{
				Container: openchoreov1alpha1.Container{Image: "registry.example/agents/crd-agent@sha256:0123"},
			},
		},
	}
}

var _ = Describe("Workload owner CRD validation", func() {
	It("accepts a Workload that an Agent owns", func() {
		w := newAgentWorkload("crd-agent-workload")
		Expect(k8sClient.Create(ctx, w)).To(Succeed())
		Expect(k8sClient.Delete(ctx, w)).To(Succeed())
	})

	It("refuses a Workload that names both a Component and an Agent", func() {
		w := newAgentWorkload("crd-both-owners")
		w.Spec.Owner.ComponentName = "crd-agent"
		err := k8sClient.Create(ctx, w)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("set exactly one of componentName and agentName"))
	})

	It("refuses a Workload that names neither a Component nor an Agent", func() {
		w := newAgentWorkload("crd-no-owner")
		w.Spec.Owner.AgentName = ""
		err := k8sClient.Create(ctx, w)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("set exactly one of componentName and agentName"))
	})

	It("refuses a release line on an agent's Workload", func() {
		w := newAgentWorkload("crd-agent-line")
		w.Spec.Owner.ReleaseLine = "canary"
		err := k8sClient.Create(ctx, w)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("releaseLine is not supported for an agent's Workload"))
	})

	It("refuses a change of the agent that owns a Workload", func() {
		w := newAgentWorkload("crd-agent-immutable")
		Expect(k8sClient.Create(ctx, w)).To(Succeed())
		w.Spec.Owner.AgentName = "other-agent"
		err := k8sClient.Update(ctx, w)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("spec.owner is immutable"))
		Expect(k8sClient.Delete(ctx, newAgentWorkload("crd-agent-immutable"))).To(Succeed())
	})
})

var _ = Describe("Workload endpoint protocol CRD validation", func() {
	// A workload descriptor sets only type, and the Workload webhook copies protocol
	// and type to each other, so both fields have to accept A2A.
	It("accepts an A2A endpoint in protocol and in the deprecated type", func() {
		w := newAgentWorkload("crd-a2a-endpoint")
		w.Spec.Endpoints = map[string]openchoreov1alpha1.WorkloadEndpoint{
			"a2a":        {Protocol: openchoreov1alpha1.EndpointProtocolA2A, Port: 8080},
			"a2a-legacy": {Type: openchoreov1alpha1.EndpointProtocolA2A, Port: 8081},
			"a2a-synced": {Protocol: openchoreov1alpha1.EndpointProtocolA2A, Type: openchoreov1alpha1.EndpointProtocolA2A, Port: 8082},
		}
		Expect(k8sClient.Create(ctx, w)).To(Succeed())
		Expect(k8sClient.Delete(ctx, w)).To(Succeed())
	})

	It("refuses an endpoint protocol outside the known ones", func() {
		w := newAgentWorkload("crd-unknown-protocol")
		w.Spec.Endpoints = map[string]openchoreov1alpha1.WorkloadEndpoint{
			"a2a": {Protocol: "a2a", Port: 8080},
		}
		err := k8sClient.Create(ctx, w)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring(`Unsupported value: "a2a"`))
	})
})

// newWorkloadDependingOn returns a component's Workload with one endpoint dependency.
func newWorkloadDependingOn(name string, dep openchoreov1alpha1.WorkloadConnection) *openchoreov1alpha1.Workload {
	return &openchoreov1alpha1.Workload{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec: openchoreov1alpha1.WorkloadSpec{
			Owner: openchoreov1alpha1.WorkloadOwner{ProjectName: "customer-support", ComponentName: "desk-console"},
			WorkloadTemplateSpec: openchoreov1alpha1.WorkloadTemplateSpec{
				Container: openchoreov1alpha1.Container{Image: "registry.example/desk-console@sha256:0123"},
				Dependencies: &openchoreov1alpha1.WorkloadDependencies{
					Endpoints: []openchoreov1alpha1.WorkloadConnection{dep},
				},
			},
		},
	}
}

var _ = Describe("Workload dependency target CRD validation", func() {
	agentDep := func() openchoreov1alpha1.WorkloadConnection {
		return openchoreov1alpha1.WorkloadConnection{
			Agent: "support-triage", Name: "a2a", Visibility: "project",
			EnvBindings: openchoreov1alpha1.ConnectionEnvBindings{Address: "TRIAGE_AGENT_URL"},
		}
	}

	It("accepts a dependency on an agent's endpoint", func() {
		w := newWorkloadDependingOn("crd-dep-agent", agentDep())
		Expect(k8sClient.Create(ctx, w)).To(Succeed())
		stored := &openchoreov1alpha1.Workload{}
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(w), stored)).To(Succeed())
		Expect(stored.Spec.GetDependencyEndpoints()).To(HaveLen(1))
		Expect(stored.Spec.GetDependencyEndpoints()[0].Agent).To(Equal("support-triage"))
		Expect(stored.Spec.GetDependencyEndpoints()[0].Component).To(BeEmpty())
		Expect(k8sClient.Delete(ctx, w)).To(Succeed())
	})

	It("accepts a dependency on a component's release line", func() {
		w := newWorkloadDependingOn("crd-dep-component-line", openchoreov1alpha1.WorkloadConnection{
			Component: "orders", ReleaseLine: "canary", Name: "http", Visibility: "project",
			EnvBindings: openchoreov1alpha1.ConnectionEnvBindings{Address: "ORDERS_URL"},
		})
		Expect(k8sClient.Create(ctx, w)).To(Succeed())
		Expect(k8sClient.Delete(ctx, w)).To(Succeed())
	})

	It("refuses a dependency that names both a component and an agent", func() {
		dep := agentDep()
		dep.Component = "orders"
		err := k8sClient.Create(ctx, newWorkloadDependingOn("crd-dep-both", dep))
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("set exactly one of component and agent"))
	})

	It("refuses a dependency that names neither a component nor an agent", func() {
		dep := agentDep()
		dep.Agent = ""
		err := k8sClient.Create(ctx, newWorkloadDependingOn("crd-dep-neither", dep))
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("set exactly one of component and agent"))
	})

	It("refuses a release line on a dependency on an agent", func() {
		dep := agentDep()
		dep.ReleaseLine = "canary"
		err := k8sClient.Create(ctx, newWorkloadDependingOn("crd-dep-agent-line", dep))
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("releaseLine is supported only with component"))
	})
})
