// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package handlers

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	agentsvc "github.com/openchoreo/openchoreo/internal/openchoreo-api/services/agent"
	agentreleasesvc "github.com/openchoreo/openchoreo/internal/openchoreo-api/services/agentrelease"
	agentreleasebindingsvc "github.com/openchoreo/openchoreo/internal/openchoreo-api/services/agentreleasebinding"
	agenttypesvc "github.com/openchoreo/openchoreo/internal/openchoreo-api/services/agenttype"
	clusteragenttypesvc "github.com/openchoreo/openchoreo/internal/openchoreo-api/services/clusteragenttype"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services/handlerservices"
)

const (
	httpAgentProject = "support-desk"
	httpAgentEnv     = "development"
)

// agentBundle holds the real HTTP handler for the agent kinds, wired to a fake
// K8s client so tests can drive the API and inspect the stored objects.
type agentBundle struct {
	handler    http.Handler
	fakeClient client.Client
}

func newAgentBundle(t *testing.T, objects ...client.Object) agentBundle {
	t.Helper()
	fc := fake.NewClientBuilder().WithScheme(newTestScheme(t)).WithObjects(objects...).Build()
	pdp := &allowAllPDP{}
	services := &handlerservices.Services{
		AgentService:               agentsvc.NewServiceWithAuthz(fc, pdp, slog.Default()),
		AgentTypeService:           agenttypesvc.NewServiceWithAuthz(fc, pdp, slog.Default()),
		ClusterAgentTypeService:    clusteragenttypesvc.NewServiceWithAuthz(fc, pdp, slog.Default()),
		AgentReleaseService:        agentreleasesvc.NewServiceWithAuthz(fc, pdp, slog.Default()),
		AgentReleaseBindingService: agentreleasebindingsvc.NewServiceWithAuthz(fc, pdp, slog.Default()),
	}
	return agentBundle{handler: newTestHTTPHandler(t, services), fakeClient: fc}
}

func rawJSON(s string) *runtime.RawExtension {
	return &runtime.RawExtension{Raw: []byte(s)}
}

func agentTypeSpecFixture() openchoreov1alpha1.AgentTypeSpec {
	return openchoreov1alpha1.AgentTypeSpec{
		WorkloadType:     openchoreov1alpha1.AgentWorkloadTypeDeployment,
		AllowedWorkflows: []openchoreov1alpha1.WorkflowRef{{Kind: openchoreov1alpha1.WorkflowRefKindClusterWorkflow, Name: "dockerfile-builder"}},
		EnvironmentConfigs: &openchoreov1alpha1.SchemaSection{
			OpenAPIV3Schema: rawJSON(`{"type":"object","properties":{"replicas":{"type":"integer","default":1}}}`),
		},
		AllowedEndpoints: []openchoreov1alpha1.AllowedEndpointType{{
			Protocols: []openchoreov1alpha1.EndpointProtocol{"A2A"},
			Ref:       openchoreov1alpha1.EndpointTypeRef{Kind: openchoreov1alpha1.EndpointTypeRefKindClusterEndpointType, Name: "http-gateway"},
			Default:   true,
		}},
		PreRenderValidations: []openchoreov1alpha1.ValidationRule{{Rule: "${size(agent.models.resources) > 0}", Message: "an agent needs a model"}},
		Resources: []openchoreov1alpha1.AgentResourceTemplate{{
			ID:        "deployment",
			Template:  rawJSON(`{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"${metadata.name}"}}`),
			ReadyWhen: "${applied.deployment.status.readyReplicas > 0}",
		}},
	}
}

func workloadFixture() openchoreov1alpha1.WorkloadTemplateSpec {
	return openchoreov1alpha1.WorkloadTemplateSpec{
		Container: openchoreov1alpha1.Container{
			Image: "registry.example.com/support-desk/support-triage:abc123",
			Env: []openchoreov1alpha1.EnvVar{
				{Key: "LOG_LEVEL", Value: "debug"},
				{Key: "API_TOKEN", ValueFrom: &openchoreov1alpha1.EnvVarValueFrom{
					SecretKeyRef: &openchoreov1alpha1.SecretKeyRef{Name: "triage-secrets", Key: "token"},
				}},
			},
			Files: []openchoreov1alpha1.FileVar{{Key: "prompt.md", MountPath: "/app/prompt.md", Value: "You triage tickets."}},
		},
		Endpoints: map[string]openchoreov1alpha1.WorkloadEndpoint{
			"a2a": {Protocol: "A2A", Type: "A2A", Port: 8001},
		},
		Dependencies: &openchoreov1alpha1.WorkloadDependencies{
			Resources: []openchoreov1alpha1.WorkloadResourceDependency{{Ref: "tickets-db", EnvBindings: map[string]string{"url": "DATABASE_URL"}}},
		},
		Source: &openchoreov1alpha1.WorkloadSource{Commit: "abc123", Branch: "main", Repository: "https://github.com/example/support-desk"},
	}
}

func agentToolsFixture() openchoreov1alpha1.AgentTools {
	return openchoreov1alpha1.AgentTools{
		MCP: []openchoreov1alpha1.AgentMCPTool{{
			Component:   &openchoreov1alpha1.AgentMCPComponentTarget{Project: httpAgentProject, Name: "gitea-mcp", Endpoint: "mcp"},
			EnvBindings: openchoreov1alpha1.ConnectionEnvBindings{Address: "GITEA_MCP_URL"},
			Tools:       []string{"list_issues", "issue_read"},
		}, {
			Endpoint:    &openchoreov1alpha1.AgentToolEndpointTarget{Name: "mcp-gateway", Visibility: openchoreov1alpha1.EndpointVisibilityNamespace},
			EnvBindings: openchoreov1alpha1.ConnectionEnvBindings{Address: "MCP_GATEWAY_URL"},
		}},
		A2A: []openchoreov1alpha1.AgentA2ATool{{
			Agent:       &openchoreov1alpha1.AgentA2AAgentTarget{Project: httpAgentProject, Name: "billing-agent", Endpoint: "a2a"},
			EnvBindings: openchoreov1alpha1.ConnectionEnvBindings{Address: "BILLING_AGENT_URL", Host: "BILLING_AGENT_HOST"},
		}},
	}
}

// builtAgentFixture is an Agent built by a workflow, with every list of the spec set.
func builtAgentFixture() *openchoreov1alpha1.Agent {
	tools := agentToolsFixture()
	return &openchoreov1alpha1.Agent{
		ObjectMeta: metav1.ObjectMeta{
			Name:        "support-triage",
			Namespace:   testNS,
			Labels:      map[string]string{"team": "support"},
			Annotations: map[string]string{"openchoreo.dev/display-name": "Support triage"},
		},
		Spec: openchoreov1alpha1.AgentSpec{
			Owner:      openchoreov1alpha1.AgentOwner{ProjectName: httpAgentProject},
			AgentType:  openchoreov1alpha1.AgentTypeRef{Kind: openchoreov1alpha1.AgentTypeRefKindAgentType, Name: "support-desk-agent"},
			AutoDeploy: true,
			AutoBuild:  ptr.To(false),
			Workflow: &openchoreov1alpha1.ComponentWorkflowConfig{
				Kind:       openchoreov1alpha1.WorkflowRefKindClusterWorkflow,
				Name:       "dockerfile-builder",
				Parameters: rawJSON(`{"docker":{"context":"/","filePath":"/agents/support-triage/Dockerfile"},"repository":{"revision":{"branch":"main"},"url":"https://github.com/example/support-desk"}}`),
			},
			Parameters: rawJSON(`{"replicas":1,"resources":{"memory":"512Mi"}}`),
			Traits: []openchoreov1alpha1.ComponentTrait{{
				Kind: openchoreov1alpha1.TraitRefKindTrait, Name: "alerts", InstanceName: "triage-alerts",
				Parameters: rawJSON(`{"threshold":5}`),
			}},
			SystemPrompt: &openchoreov1alpha1.AgentSystemPrompt{
				ValueFrom: &openchoreov1alpha1.AgentSystemPromptValueFrom{WorkloadFile: "prompt.md"},
			},
			Models: &openchoreov1alpha1.AgentModels{
				Resources: []openchoreov1alpha1.WorkloadResourceDependency{{
					Ref:         "openrouter",
					EnvBindings: map[string]string{"apiKey": "OPENROUTER_API_KEY", "model": "OPENROUTER_MODEL"},
				}},
				Endpoints: []openchoreov1alpha1.AgentModelEndpoint{{
					Ref: "llm-proxy", Visibility: openchoreov1alpha1.EndpointVisibilityProject,
					EnvBindings: map[string]string{"url": "LLM_PROXY_URL"},
				}},
			},
			Tools: &tools,
			Workspace: &openchoreov1alpha1.AgentWorkspace{
				Volumes: []openchoreov1alpha1.AgentWorkspaceVolume{{
					Name: "triage-rubric", Type: "skill",
					Parameters: rawJSON(`{"image":"registry.example.com/support-desk/skills/triage-rubric:v1"}`),
				}},
			},
		},
		Status: openchoreov1alpha1.AgentStatus{
			ObservedGeneration: 2,
			Conditions: []metav1.Condition{{
				Type: "Ready", Status: metav1.ConditionTrue, Reason: "AgentReleaseReady", ObservedGeneration: 2,
				Message:            `AgentRelease "support-triage-bcff8f7d8" is bound in environment "development"`,
				LastTransitionTime: metav1.NewTime(time.Date(2026, 12, 5, 7, 21, 43, 0, time.UTC)),
			}},
			LatestRelease: &openchoreov1alpha1.LatestRelease{Name: "support-triage-bcff8f7d8", ReleaseHash: "bcff8f7d8"},
		},
	}
}

// inlineAgentFixture is an Agent that carries its workload inline.
func inlineAgentFixture() *openchoreov1alpha1.Agent {
	workload := workloadFixture()
	return &openchoreov1alpha1.Agent{
		ObjectMeta: metav1.ObjectMeta{Name: "billing-agent", Namespace: testNS},
		Spec: openchoreov1alpha1.AgentSpec{
			Owner:        openchoreov1alpha1.AgentOwner{ProjectName: httpAgentProject},
			AgentType:    openchoreov1alpha1.AgentTypeRef{Kind: openchoreov1alpha1.AgentTypeRefKindClusterAgentType, Name: "agent-service"},
			SystemPrompt: &openchoreov1alpha1.AgentSystemPrompt{Value: "You answer billing questions."},
			Workload:     &workload,
		},
	}
}

func agentReleaseFixture() *openchoreov1alpha1.AgentRelease {
	tools := agentToolsFixture()
	return &openchoreov1alpha1.AgentRelease{
		ObjectMeta: metav1.ObjectMeta{Name: "support-triage-bcff8f7d8", Namespace: testNS},
		Spec: openchoreov1alpha1.AgentReleaseSpec{
			Owner: openchoreov1alpha1.AgentReleaseOwner{ProjectName: httpAgentProject, AgentName: "support-triage"},
			AgentType: openchoreov1alpha1.AgentReleaseAgentType{
				Kind: openchoreov1alpha1.AgentTypeRefKindAgentType, Name: "support-desk-agent", Spec: agentTypeSpecFixture(),
			},
			Traits: []openchoreov1alpha1.ComponentReleaseTrait{{
				Kind: openchoreov1alpha1.TraitRefKindTrait, Name: "alerts",
				Spec: openchoreov1alpha1.TraitSpec{},
			}},
			AgentProfile: &openchoreov1alpha1.ComponentProfile{
				Parameters: rawJSON(`{"replicas":1}`),
				Traits: []openchoreov1alpha1.ComponentProfileTrait{{
					Kind: openchoreov1alpha1.TraitRefKindTrait, Name: "alerts", InstanceName: "triage-alerts",
				}},
			},
			Workload: workloadFixture(),
			Agent: openchoreov1alpha1.AgentReleaseEntries{
				SystemPrompt: "You triage tickets.",
				Models: openchoreov1alpha1.AgentReleaseModels{
					Resources: []openchoreov1alpha1.AgentReleaseModelResource{{
						WorkloadResourceDependency: openchoreov1alpha1.WorkloadResourceDependency{
							Ref: "openrouter", EnvBindings: map[string]string{"apiKey": "OPENROUTER_API_KEY"},
						},
						ResourceType: "llm-model",
					}},
				},
				Tools: tools,
			},
			Workspace: openchoreov1alpha1.AgentWorkspace{
				Volumes: []openchoreov1alpha1.AgentWorkspaceVolume{{Name: "triage-rubric", Type: "skill", Parameters: rawJSON(`{"image":"skills/triage-rubric:v1"}`)}},
			},
		},
	}
}

func agentReleaseBindingFixture() *openchoreov1alpha1.AgentReleaseBinding {
	transition := metav1.NewTime(time.Date(2026, 12, 5, 7, 21, 44, 0, time.UTC))
	return &openchoreov1alpha1.AgentReleaseBinding{
		ObjectMeta: metav1.ObjectMeta{Name: "support-triage-development", Namespace: testNS},
		Spec: openchoreov1alpha1.AgentReleaseBindingSpec{
			Owner:                       openchoreov1alpha1.AgentReleaseBindingOwner{ProjectName: httpAgentProject, AgentName: "support-triage"},
			Environment:                 httpAgentEnv,
			ReleaseName:                 "support-triage-bcff8f7d8",
			AgentTypeEnvironmentConfigs: rawJSON(`{"replicas":2}`),
			TraitEnvironmentConfigs:     map[string]runtime.RawExtension{"triage-alerts": *rawJSON(`{"enabled":true}`)},
			WorkloadOverrides: &openchoreov1alpha1.WorkloadOverrideTemplateSpec{
				Container: &openchoreov1alpha1.ContainerOverride{
					Env:   []openchoreov1alpha1.EnvVar{{Key: "LOG_LEVEL", Value: "info"}},
					Files: []openchoreov1alpha1.FileVar{{Key: "config.yaml", MountPath: "/app/config.yaml", Value: "mode: strict"}},
				},
			},
			State: openchoreov1alpha1.ReleaseStateActive,
		},
		Status: openchoreov1alpha1.AgentReleaseBindingStatus{
			ObservedGeneration: 5,
			LastSpecUpdateTime: &transition,
			Conditions: []metav1.Condition{
				{Type: "Ready", Status: metav1.ConditionTrue, Reason: "Ready", Message: "AgentReleaseBinding is ready", ObservedGeneration: 5, LastTransitionTime: transition},
				{Type: "ConnectionsResolved", Status: metav1.ConditionFalse, Reason: "ConnectionsPending", ObservedGeneration: 5, LastTransitionTime: transition},
			},
			Endpoints: []openchoreov1alpha1.EndpointURLStatus{{
				Name: "a2a", Type: "A2A",
				ServiceURL: &openchoreov1alpha1.EndpointURL{Scheme: "http", Host: "support-triage.dp-default-support-desk-development.svc.cluster.local", Port: 8001},
			}},
			EndpointsObservedGeneration: 5,
			ConnectionTargets: []openchoreov1alpha1.AgentConnectionTarget{
				{Namespace: testNS, Project: httpAgentProject, Component: "gitea-mcp", Endpoint: "mcp", Visibility: openchoreov1alpha1.EndpointVisibilityProject, Environment: httpAgentEnv},
				{Namespace: testNS, Project: httpAgentProject, Agent: "billing-agent", Endpoint: "a2a", Visibility: openchoreov1alpha1.EndpointVisibilityProject, Environment: httpAgentEnv},
			},
			ResolvedConnections: []openchoreov1alpha1.AgentResolvedConnection{{
				Namespace: testNS, Project: httpAgentProject, Component: "gitea-mcp", Endpoint: "mcp",
				Visibility: openchoreov1alpha1.EndpointVisibilityProject, TargetPort: 8080,
				URL: openchoreov1alpha1.EndpointURL{Scheme: "http", Host: "gitea-mcp.dp-default-support-desk-development.svc.cluster.local", Port: 8080, Path: "/mcp"},
			}},
			PendingConnections: []openchoreov1alpha1.AgentPendingConnection{{
				Namespace: testNS, Project: httpAgentProject, Agent: "billing-agent", Endpoint: "a2a",
				Reason: `agent "billing-agent" has no binding in environment "development"`,
			}},
			ResourceDependencyTargets: []openchoreov1alpha1.ResourceDependencyTarget{{
				Namespace: testNS, Project: httpAgentProject, ResourceName: "openrouter", Environment: httpAgentEnv,
			}},
			PendingResourceDependencies: []openchoreov1alpha1.PendingResourceDependency{{
				Namespace: testNS, Project: httpAgentProject, ResourceName: "tickets-db", Reason: "ResourceReleaseBinding not ready",
			}},
		},
	}
}

func clusterAgentTypeFixture() *openchoreov1alpha1.ClusterAgentType {
	spec := agentTypeSpecFixture()
	return &openchoreov1alpha1.ClusterAgentType{
		ObjectMeta: metav1.ObjectMeta{Name: "agent-service"},
		Spec: openchoreov1alpha1.ClusterAgentTypeSpec{
			WorkloadType:     spec.WorkloadType,
			AllowedWorkflows: []openchoreov1alpha1.ClusterWorkflowRef{{Kind: openchoreov1alpha1.ClusterWorkflowRefKindClusterWorkflow, Name: "dockerfile-builder"}},
			Resources:        spec.Resources,
		},
	}
}

// TestAgentKindsHTTPGetConformsToSpec reads every agent kind through the router
// and checks each response against the OpenAPI contract.
func TestAgentKindsHTTPGetConformsToSpec(t *testing.T) {
	bundle := newAgentBundle(t,
		&openchoreov1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Name: httpAgentProject, Namespace: testNS}},
		builtAgentFixture(),
		inlineAgentFixture(),
		&openchoreov1alpha1.AgentType{ObjectMeta: metav1.ObjectMeta{Name: "support-desk-agent", Namespace: testNS}, Spec: agentTypeSpecFixture()},
		clusterAgentTypeFixture(),
		agentReleaseFixture(),
		agentReleaseBindingFixture(),
	)

	paths := map[string]int{
		"/api/v1/namespaces/" + testNS + "/agents":                                                  2,
		"/api/v1/namespaces/" + testNS + "/agents?project=" + httpAgentProject:                      2,
		"/api/v1/namespaces/" + testNS + "/agents/support-triage":                                   -1,
		"/api/v1/namespaces/" + testNS + "/agents/billing-agent":                                    -1,
		"/api/v1/namespaces/" + testNS + "/agenttypes":                                              1,
		"/api/v1/namespaces/" + testNS + "/agenttypes/support-desk-agent":                           -1,
		"/api/v1/clusteragenttypes":                                                                 1,
		"/api/v1/clusteragenttypes/agent-service":                                                   -1,
		"/api/v1/namespaces/" + testNS + "/agentreleases?agent=support-triage":                      1,
		"/api/v1/namespaces/" + testNS + "/agentreleases/support-triage-bcff8f7d8":                  -1,
		"/api/v1/namespaces/" + testNS + "/agentreleasebindings?agent=support-triage":               1,
		"/api/v1/namespaces/" + testNS + "/agentreleasebindings/support-triage-development":         -1,
		"/api/v1/namespaces/" + testNS + "/agentreleasebindings?agent=billing-agent&labelSelector=": 0,
	}
	for path, wantItems := range paths {
		t.Run(path, func(t *testing.T) {
			requireRouteInSpec(t, http.MethodGet, path)
			req, rec := doRequest(t, bundle.handler, http.MethodGet, path, nil)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			body := rec.Body.Bytes()
			if wantItems >= 0 {
				var list struct {
					Items []json.RawMessage `json:"items"`
				}
				require.NoError(t, json.Unmarshal(body, &list))
				assert.Len(t, list.Items, wantItems)
			}
			assertConformsToSpec(t, req, rec.Code, rec.Result().Header, body)
		})
	}
}

// TestAgentHTTPPutRoundTrip puts an Agent back as the API returned it and checks
// that the stored spec is unchanged, so a client that edits one field of what it
// read does not drop the others.
func TestAgentHTTPPutRoundTrip(t *testing.T) {
	for _, fixture := range []*openchoreov1alpha1.Agent{builtAgentFixture(), inlineAgentFixture()} {
		t.Run(fixture.Name, func(t *testing.T) {
			bundle := newAgentBundle(t,
				&openchoreov1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Name: httpAgentProject, Namespace: testNS}},
				fixture.DeepCopy(),
			)
			path := "/api/v1/namespaces/" + testNS + "/agents/" + fixture.Name

			_, getRec := doRequest(t, bundle.handler, http.MethodGet, path, nil)
			require.Equal(t, http.StatusOK, getRec.Code, getRec.Body.String())

			req, rec := doRequest(t, bundle.handler, http.MethodPut, path, getRec.Body.Bytes())
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			assertConformsToSpec(t, req, rec.Code, rec.Result().Header, rec.Body.Bytes())

			stored := &openchoreov1alpha1.Agent{}
			require.NoError(t, bundle.fakeClient.Get(context.Background(), client.ObjectKeyFromObject(fixture), stored))
			assertSameJSON(t, fixture.Spec, stored.Spec)
			assert.Equal(t, fixture.Annotations, stored.Annotations)
			assertSameJSON(t, fixture.Status, stored.Status)
		})
	}
}

// TestAgentReleaseBindingHTTPPutRoundTrip moves a binding to another release with
// a PUT of what the API returned, and checks that only releaseName changed.
func TestAgentReleaseBindingHTTPPutRoundTrip(t *testing.T) {
	fixture := agentReleaseBindingFixture()
	bundle := newAgentBundle(t, fixture.DeepCopy())
	path := "/api/v1/namespaces/" + testNS + "/agentreleasebindings/" + fixture.Name

	_, getRec := doRequest(t, bundle.handler, http.MethodGet, path, nil)
	require.Equal(t, http.StatusOK, getRec.Code, getRec.Body.String())

	var body map[string]any
	require.NoError(t, json.Unmarshal(getRec.Body.Bytes(), &body))
	body["spec"].(map[string]any)["releaseName"] = "support-triage-74b447574b"
	update, err := json.Marshal(body)
	require.NoError(t, err)

	req, rec := doRequest(t, bundle.handler, http.MethodPut, path, update)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assertConformsToSpec(t, req, rec.Code, rec.Result().Header, rec.Body.Bytes())

	stored := &openchoreov1alpha1.AgentReleaseBinding{}
	require.NoError(t, bundle.fakeClient.Get(context.Background(), client.ObjectKeyFromObject(fixture), stored))
	want := fixture.Spec.DeepCopy()
	want.ReleaseName = "support-triage-74b447574b"
	assertSameJSON(t, want, stored.Spec)
	assertSameJSON(t, fixture.Status, stored.Status)
}

// assertSameJSON compares two values by their JSON form, which ignores the key
// order of raw extensions and the location of times.
func assertSameJSON(t *testing.T, want, got any) {
	t.Helper()
	wantJSON, err := json.Marshal(want)
	require.NoError(t, err)
	gotJSON, err := json.Marshal(got)
	require.NoError(t, err)
	assert.JSONEq(t, string(wantJSON), string(gotJSON))
}
