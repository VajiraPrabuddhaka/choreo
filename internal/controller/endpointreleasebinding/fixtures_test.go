// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package endpointreleasebinding

import (
	"fmt"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
)

const (
	testNamespace = "default"
	testProject   = "shop"
	testEnvName   = "dev"
	testEndpoint  = "greeter-api"
	testRelease   = "greeter-api-abc123"
	testLine      = "next"
	testAgent     = "billing-agent"
)

// weightedRouteTemplate renders one HTTPRoute whose backendRefs carry every
// resolved backend's Service, port, and weight.
const weightedRouteTemplate = `{
  "apiVersion": "gateway.networking.k8s.io/v1",
  "kind": "HTTPRoute",
  "metadata": {"name": "${metadata.name}", "namespace": "${metadata.namespace}", "labels": "${metadata.labels}"},
  "spec": {"rules": [{"backendRefs": "${backends.map(b, {\"name\": b.serviceName, \"port\": b.port, \"weight\": b.weight})}"}]}
}`

// projectServiceTemplate renders, for project visibility, a Service in front
// of the first backend's pods: what an EndpointType serving the project scope
// renders in place of the component's own Service.
const projectServiceTemplate = `{
  "apiVersion": "v1",
  "kind": "Service",
  "metadata": {"name": "${metadata.name}", "namespace": "${metadata.namespace}", "labels": "${metadata.labels}"},
  "spec": {
    "selector": "${backends[0].podSelectors}",
    "ports": [{"name": "http", "port": "${backends[0].port}", "targetPort": "${backends[0].targetPort}"}]
  }
}`

// withProjectService makes the release's type render projectServiceTemplate
// for project visibility, and resolve urls.project to that Service only when
// the Endpoint lists project.
func withProjectService(release *openchoreov1alpha1.EndpointRelease) *openchoreov1alpha1.EndpointRelease {
	spec := &release.Spec.EndpointType.Spec
	spec.Resources = append(spec.Resources, openchoreov1alpha1.ResourceTemplate{
		ID:          "service",
		IncludeWhen: `${"project" in visibility}`,
		Template:    &runtime.RawExtension{Raw: []byte(projectServiceTemplate)},
	})
	spec.URLs = &openchoreov1alpha1.EndpointTypeURLs{
		Project: &openchoreov1alpha1.EndpointURLTemplate{
			IncludeWhen: `${"project" in visibility}`,
			Scheme:      "http",
			Host:        "${metadata.name}.${metadata.namespace}.svc.cluster.local",
			Port:        "${backends[0].port}",
		},
	}
	return release
}

func newBinding(name, release string) *openchoreov1alpha1.EndpointReleaseBinding {
	return &openchoreov1alpha1.EndpointReleaseBinding{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: testNamespace},
		Spec: openchoreov1alpha1.EndpointReleaseBindingSpec{
			Owner: openchoreov1alpha1.EndpointReleaseBindingOwner{
				ProjectName:  testProject,
				EndpointName: testEndpoint,
			},
			Environment:     testEnvName,
			EndpointRelease: release,
		},
	}
}

func componentBackend(name, component string, weight int32) openchoreov1alpha1.EndpointBackendRef {
	return openchoreov1alpha1.EndpointBackendRef{
		Name:      name,
		Kind:      openchoreov1alpha1.EndpointBackendKindComponent,
		Component: &openchoreov1alpha1.EndpointComponentBackend{Name: component, Endpoint: "http"},
		Weight:    ptr.To(weight),
	}
}

func newRelease(name string, backends ...openchoreov1alpha1.EndpointBackendRef) *openchoreov1alpha1.EndpointRelease {
	return &openchoreov1alpha1.EndpointRelease{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: testNamespace},
		Spec: openchoreov1alpha1.EndpointReleaseSpec{
			Owner: openchoreov1alpha1.EndpointReleaseOwner{ProjectName: testProject, EndpointName: testEndpoint},
			EndpointType: openchoreov1alpha1.EndpointReleaseEndpointType{
				Kind: openchoreov1alpha1.EndpointTypeRefKindClusterEndpointType,
				Name: "weighted-route",
				Spec: openchoreov1alpha1.EndpointTypeSpec{
					Resources: []openchoreov1alpha1.ResourceTemplate{{
						ID:       "route",
						Template: &runtime.RawExtension{Raw: []byte(weightedRouteTemplate)},
					}},
				},
			},
			Visibility:  []openchoreov1alpha1.EndpointVisibility{openchoreov1alpha1.EndpointVisibilityExternal},
			BackendRefs: backends,
		},
	}
}

func newEnvironment() *openchoreov1alpha1.Environment {
	return &openchoreov1alpha1.Environment{
		ObjectMeta: metav1.ObjectMeta{Name: testEnvName, Namespace: testNamespace},
		Spec: openchoreov1alpha1.EnvironmentSpec{
			DataPlaneRef: &openchoreov1alpha1.DataPlaneRef{
				Kind: openchoreov1alpha1.DataPlaneRefKindDataPlane,
				Name: "primary",
			},
		},
	}
}

func newDataPlane() *openchoreov1alpha1.DataPlane {
	return &openchoreov1alpha1.DataPlane{ObjectMeta: metav1.ObjectMeta{Name: "primary", Namespace: testNamespace}}
}

func newProject() *openchoreov1alpha1.Project {
	return &openchoreov1alpha1.Project{
		ObjectMeta: metav1.ObjectMeta{Name: testProject, Namespace: testNamespace},
		Spec: openchoreov1alpha1.ProjectSpec{
			DeploymentPipelineRef: openchoreov1alpha1.DeploymentPipelineRef{Name: "default"},
			Type:                  openchoreov1alpha1.ProjectTypeRef{Name: "default"},
		},
	}
}

func newEndpointCR() *openchoreov1alpha1.Endpoint {
	return &openchoreov1alpha1.Endpoint{
		ObjectMeta: metav1.ObjectMeta{Name: testEndpoint, Namespace: testNamespace},
		Spec: openchoreov1alpha1.EndpointSpec{
			Owner:       openchoreov1alpha1.EndpointOwner{ProjectName: testProject},
			Type:        openchoreov1alpha1.EndpointTypeRef{Kind: openchoreov1alpha1.EndpointTypeRefKindClusterEndpointType, Name: "weighted-route"},
			Visibility:  []openchoreov1alpha1.EndpointVisibility{openchoreov1alpha1.EndpointVisibilityExternal},
			BackendRefs: []openchoreov1alpha1.EndpointBackendRef{componentBackend("stable", "greeter", 1)},
		},
	}
}

// deployedComponent returns a ReleaseBinding reporting an in-cluster address
// for the component's "http" endpoint in serviceNamespace.
func deployedComponent(component, serviceNamespace string) *openchoreov1alpha1.ReleaseBinding {
	return &openchoreov1alpha1.ReleaseBinding{
		ObjectMeta: metav1.ObjectMeta{Name: component + "-" + testEnvName, Namespace: testNamespace},
		Spec: openchoreov1alpha1.ReleaseBindingSpec{
			Owner:       openchoreov1alpha1.ReleaseBindingOwner{ProjectName: testProject, ComponentName: component},
			Environment: testEnvName,
			ReleaseName: component + "-release",
		},
		Status: openchoreov1alpha1.ReleaseBindingStatus{
			Endpoints: []openchoreov1alpha1.EndpointURLStatus{{
				Name: "http",
				Type: openchoreov1alpha1.EndpointProtocolHTTP,
				ServiceURL: &openchoreov1alpha1.EndpointURL{
					Scheme: "http",
					Host:   fmt.Sprintf("%s-svc.%s.svc.cluster.local", component, serviceNamespace),
					Port:   8080,
				},
			}},
		},
	}
}

// renderedWithoutService returns a ReleaseBinding of the "greeter" component
// that has computed its endpoints for its current spec without reporting a
// Service for its "http" endpoint, as for a ComponentType that leaves Services
// to Endpoints. It carries no conditions: whether it is synced does not matter.
func renderedWithoutService() *openchoreov1alpha1.ReleaseBinding {
	rb := deployedComponent("greeter", "")
	rb.Generation = 1
	rb.Status.Endpoints = nil
	rb.Status.EndpointsObservedGeneration = 1
	return rb
}

// agentBackend returns an Agent backend routing to the agent's "a2a" endpoint.
func agentBackend(name, agent string, weight int32) openchoreov1alpha1.EndpointBackendRef {
	return openchoreov1alpha1.EndpointBackendRef{
		Name:   name,
		Kind:   openchoreov1alpha1.EndpointBackendKindAgent,
		Agent:  &openchoreov1alpha1.EndpointAgentBackend{Name: agent, Endpoint: "a2a"},
		Weight: ptr.To(weight),
	}
}

// deployedAgent returns an AgentReleaseBinding reporting an in-cluster address
// for the agent's "a2a" endpoint in serviceNamespace, as for an AgentType that
// renders a Service named after the agent.
func deployedAgent(agent, serviceNamespace string) *openchoreov1alpha1.AgentReleaseBinding {
	return &openchoreov1alpha1.AgentReleaseBinding{
		ObjectMeta: metav1.ObjectMeta{Name: agent + "-" + testEnvName, Namespace: testNamespace, Generation: 1},
		Spec: openchoreov1alpha1.AgentReleaseBindingSpec{
			Owner:       openchoreov1alpha1.AgentReleaseBindingOwner{ProjectName: testProject, AgentName: agent},
			Environment: testEnvName,
			ReleaseName: agent + "-release",
		},
		Status: openchoreov1alpha1.AgentReleaseBindingStatus{
			EndpointsObservedGeneration: 1,
			Endpoints: []openchoreov1alpha1.EndpointURLStatus{{
				Name: "a2a",
				Type: openchoreov1alpha1.EndpointProtocolA2A,
				ServiceURL: &openchoreov1alpha1.EndpointURL{
					Scheme: "http",
					Host:   fmt.Sprintf("%s.%s.svc.cluster.local", agent, serviceNamespace),
					Port:   8002,
				},
			}},
		},
	}
}

// agentRenderedWithoutService returns an AgentReleaseBinding of testAgent that
// has computed its endpoints for its current spec without reporting a Service
// for its "a2a" endpoint, as for an AgentType that leaves Services to Endpoints.
func agentRenderedWithoutService() *openchoreov1alpha1.AgentReleaseBinding {
	arb := deployedAgent(testAgent, "")
	arb.Status.Endpoints = nil
	return arb
}

// agentReleaseBindingInputs returns the Agent and AgentRelease an
// AgentReleaseBinding fixture deploys: the agent, with a fixed UID, and, when
// the binding names one, a release whose "a2a" workload endpoint has the
// protocol A2A and listens on 8002.
func agentReleaseBindingInputs(arb *openchoreov1alpha1.AgentReleaseBinding) []client.Object {
	agent := arb.Spec.Owner.AgentName
	objs := []client.Object{
		&openchoreov1alpha1.Agent{
			ObjectMeta: metav1.ObjectMeta{Name: agent, Namespace: testNamespace, UID: types.UID(agent + "-uid")},
			Spec: openchoreov1alpha1.AgentSpec{
				Owner: openchoreov1alpha1.AgentOwner{ProjectName: testProject},
			},
		},
	}
	if arb.Spec.ReleaseName == "" {
		return objs
	}
	return append(objs,
		&openchoreov1alpha1.AgentRelease{
			ObjectMeta: metav1.ObjectMeta{Name: arb.Spec.ReleaseName, Namespace: testNamespace},
			Spec: openchoreov1alpha1.AgentReleaseSpec{
				Owner: openchoreov1alpha1.AgentReleaseOwner{ProjectName: testProject, AgentName: agent},
				Workload: openchoreov1alpha1.WorkloadTemplateSpec{
					Container: openchoreov1alpha1.Container{Image: "agent"},
					Endpoints: map[string]openchoreov1alpha1.WorkloadEndpoint{
						"a2a": {Protocol: openchoreov1alpha1.EndpointProtocolA2A, Port: 8002},
					},
				},
			},
		})
}

// lineBackend returns a Component backend, named after testLine, routing to
// the "greeter" component's testLine.
func lineBackend(weight int32) openchoreov1alpha1.EndpointBackendRef {
	ref := componentBackend(testLine, "greeter", weight)
	ref.Component.ReleaseLine = testLine
	return ref
}

// newReleaseLine returns the component's ReleaseLine named testLine.
func newReleaseLine(component string) *openchoreov1alpha1.ReleaseLine {
	return &openchoreov1alpha1.ReleaseLine{
		ObjectMeta: metav1.ObjectMeta{Name: testLine, Namespace: testNamespace, UID: types.UID(component + "-" + testLine + "-uid")},
		Spec: openchoreov1alpha1.ReleaseLineSpec{
			Owner: openchoreov1alpha1.ReleaseLineOwner{ProjectName: testProject, ComponentName: component},
		},
	}
}

// deployedLine returns the ReleaseBinding of the component's testLine,
// reporting its own Service for the "http" endpoint in serviceNamespace.
func deployedLine(component, serviceNamespace string) *openchoreov1alpha1.ReleaseBinding {
	rb := deployedComponent(component, serviceNamespace)
	rb.Name = component + "-" + testLine + "-" + testEnvName
	rb.Spec.Owner.ReleaseLine = testLine
	rb.Spec.ReleaseName = component + "-" + testLine + "-release"
	rb.Status.Endpoints[0].ServiceURL.Host = fmt.Sprintf("%s-%s-svc.%s.svc.cluster.local", component, testLine, serviceNamespace)
	return rb
}

// releaseBindingInputs returns the Component and ComponentRelease a
// ReleaseBinding fixture deploys: the component, with a fixed UID, and, when
// the binding names one, a release whose "http" workload endpoint listens on
// 9090, so a test can tell the container port a policy opens from the Service
// port a route targets.
func releaseBindingInputs(rb *openchoreov1alpha1.ReleaseBinding) []client.Object {
	component := rb.Spec.Owner.ComponentName
	objs := []client.Object{
		&openchoreov1alpha1.Component{
			ObjectMeta: metav1.ObjectMeta{Name: component, Namespace: testNamespace, UID: types.UID(component + "-uid")},
			Spec: openchoreov1alpha1.ComponentSpec{
				Owner: openchoreov1alpha1.ComponentOwner{ProjectName: testProject},
			},
		},
	}
	if rb.Spec.ReleaseName == "" {
		return objs
	}
	return append(objs,
		&openchoreov1alpha1.ComponentRelease{
			ObjectMeta: metav1.ObjectMeta{Name: rb.Spec.ReleaseName, Namespace: testNamespace},
			Spec: openchoreov1alpha1.ComponentReleaseSpec{
				Owner: openchoreov1alpha1.ComponentReleaseOwner{
					ProjectName: testProject, ComponentName: component, ReleaseLine: rb.Spec.Owner.ReleaseLine,
				},
				Workload: openchoreov1alpha1.WorkloadTemplateSpec{
					Container: openchoreov1alpha1.Container{Image: "greeter"},
					Endpoints: map[string]openchoreov1alpha1.WorkloadEndpoint{
						"http": {Protocol: openchoreov1alpha1.EndpointProtocolHTTP, Port: 9090},
					},
				},
			},
		})
}
