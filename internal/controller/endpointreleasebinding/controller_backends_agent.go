// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package endpointreleasebinding

import (
	"context"
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/controller"
	endpointpipeline "github.com/openchoreo/openchoreo/internal/pipeline/endpoint"
)

// resolveAgentBackend resolves an Agent backend through the AgentReleaseBinding
// of the agent in the environment, the way resolveComponentBackend resolves a
// component through its ReleaseBinding. An Agent has only its main line, so
// there is no release line to pick.
//
// The workload endpoint (its ports, protocol and base path) comes from the
// AgentRelease the binding runs, and the pods from the agent's UID.
//
// The agent's own Service is optional, as a component's is. When the AgentType
// renders one, the AgentReleaseBinding's status reports its in-cluster address
// for the endpoint, and the backend carries its name, URL, port and protocol
// from that status entry. When the AgentReleaseBinding has computed its
// endpoints for its current spec without reporting one, the AgentType renders
// no Service for the endpoint, and the backend resolves without it. Until then
// the address may still come, so the backend waits.
func (r *Reconciler) resolveAgentBackend(
	ctx context.Context,
	binding *openchoreov1alpha1.EndpointReleaseBinding,
	ref openchoreov1alpha1.EndpointBackendRef,
	md endpointpipeline.MetadataContext,
) (backendResolution, error) {
	dpNamespace := md.Namespace
	env := binding.Spec.Environment
	agentName := ref.Agent.Name
	endpoint := ref.Agent.Endpoint
	unresolved := func(reason, format string, args ...any) (backendResolution, error) {
		return backendResolution{reason: reason, message: fmt.Sprintf(format, args...)}, nil
	}
	subject := fmt.Sprintf("agent %q", agentName)

	var arbList openchoreov1alpha1.AgentReleaseBindingList
	if err := r.List(ctx, &arbList,
		client.InNamespace(binding.Namespace),
		client.MatchingFields{controller.IndexKeyAgentReleaseBindingOwnerEnv: controller.MakeAgentReleaseBindingOwnerEnvKey(
			binding.Spec.Owner.ProjectName, agentName, env)},
	); err != nil {
		return backendResolution{}, fmt.Errorf("list AgentReleaseBindings for agent %q: %w", agentName, err)
	}

	switch len(arbList.Items) {
	case 0:
		return unresolved(BackendReasonNotDeployed, "%s is not deployed in environment %q", subject, env)
	case 1:
	default:
		return unresolved(BackendReasonAmbiguous, "%s has %d AgentReleaseBindings in environment %q",
			subject, len(arbList.Items), env)
	}

	arb := &arbList.Items[0]
	if arb.Spec.State == openchoreov1alpha1.ReleaseStateUndeploy {
		return unresolved(BackendReasonNotDeployed, "%s is undeployed in environment %q", subject, env)
	}

	// The agent's own Service, when its AgentType renders one. Its address and
	// protocol come from the same status entry, so they describe the same
	// rendered release even while the binding is rolling out a new one.
	var serviceURL *openchoreov1alpha1.EndpointURL
	var serviceProtocol openchoreov1alpha1.EndpointProtocol
	for i := range arb.Status.Endpoints {
		if arb.Status.Endpoints[i].Name == endpoint {
			serviceURL = arb.Status.Endpoints[i].ServiceURL
			serviceProtocol = arb.Status.Endpoints[i].Type
			break
		}
	}
	if serviceURL == nil && !hasObservedCurrentAgentEndpoints(arb) {
		return unresolved(BackendReasonEndpointNotAvailable,
			"endpoint %q of %s has no in-cluster address in environment %q yet", endpoint, subject, env)
	}

	var serviceName string
	if serviceURL != nil {
		var serviceNamespace string
		var ok bool
		serviceName, serviceNamespace, ok = splitServiceHost(serviceURL.Host)
		if !ok {
			return unresolved(BackendReasonEndpointNotAvailable,
				"endpoint %q of %s has an unrecognized service host %q", endpoint, subject, serviceURL.Host)
		}
		// Routes render into the project's shared data-plane namespace and
		// reference backend Services without a ReferenceGrant, so the backend
		// must live in that namespace too.
		if serviceNamespace != dpNamespace {
			return unresolved(BackendReasonNamespaceMismatch,
				"endpoint %q of %s is served from namespace %q, but routes render into %q",
				endpoint, subject, serviceNamespace, dpNamespace)
		}
		serviceURL = serviceURL.DeepCopy()
	}

	agent := &openchoreov1alpha1.Agent{}
	if err := r.Get(ctx, types.NamespacedName{Namespace: binding.Namespace, Name: agentName}, agent); err != nil {
		if apierrors.IsNotFound(err) {
			return unresolved(BackendReasonNotDeployed, "agent %q not found", agentName)
		}
		return backendResolution{}, fmt.Errorf("get Agent %q: %w", agentName, err)
	}
	wep, err := r.releasedAgentEndpoint(ctx, arb, endpoint)
	if err != nil {
		return backendResolution{}, err
	}
	if wep == nil {
		return unresolved(BackendReasonEndpointNotAvailable,
			"endpoint %q of %s is not in the release deployed in environment %q", endpoint, subject, env)
	}
	protocol := wep.EffectiveProtocol()
	if serviceURL != nil && serviceProtocol != "" {
		protocol = serviceProtocol
	}
	if !isRoutableProtocol(protocol) {
		return unresolved(BackendReasonUnsupportedProtocol,
			"endpoint %q of %s uses protocol %s, which no route can carry", endpoint, subject, protocol)
	}
	targetPort := wep.TargetPort
	if targetPort == 0 {
		targetPort = wep.Port
	}

	podSelectors := controller.AgentPodSelectors(controller.AgentPodSelectorInput{
		NamespaceName:   binding.Namespace,
		ProjectName:     binding.Spec.Owner.ProjectName,
		AgentName:       agentName,
		EnvironmentName: env,
		AgentUID:        string(agent.UID),
		EnvironmentUID:  md.EnvironmentUID,
		ProjectUID:      md.ProjectUID,
	})

	backend := &endpointpipeline.Backend{
		Name:         ref.Name,
		Kind:         string(ref.Kind),
		AgentName:    agentName,
		Endpoint:     endpoint,
		Protocol:     string(protocol),
		Namespace:    dpNamespace,
		Port:         wep.Port,
		TargetPort:   targetPort,
		PodSelectors: podSelectors,
		BasePath:     basePathOf(wep.BasePath),
	}
	if serviceURL != nil {
		backend.ServiceName = serviceName
		backend.Port = serviceURL.Port
		backend.ServiceURL = formatURL(serviceURL)
		backend.BasePath = basePathOf(serviceURL.Path)
	}
	return backendResolution{
		backend:    backend,
		serviceURL: serviceURL,
		target: policyTarget{
			backendName:  ref.Name,
			podSelectors: podSelectors,
			port:         targetPort,
			protocol:     protocol,
		},
	}, nil
}

// hasObservedCurrentAgentEndpoints reports whether the AgentReleaseBinding has
// computed status.endpoints from the release its current spec deploys. An
// endpoint without a service address then has no Service from the AgentType,
// rather than one not reported yet.
//
// The AgentReleaseBinding records this as soon as the release is rendered,
// before it waits on its own connections and resource dependencies, so a
// backend never waits on what the backend agent depends on. Two agents
// depending on each other through such Endpoints would never resolve
// otherwise.
func hasObservedCurrentAgentEndpoints(arb *openchoreov1alpha1.AgentReleaseBinding) bool {
	return arb.Status.EndpointsObservedGeneration != 0 && arb.Status.EndpointsObservedGeneration == arb.Generation
}

// releasedAgentEndpoint returns the workload endpoint in the release the
// AgentReleaseBinding deploys, or nil when the release or the endpoint is
// missing.
func (r *Reconciler) releasedAgentEndpoint(
	ctx context.Context, arb *openchoreov1alpha1.AgentReleaseBinding, endpoint string,
) (*openchoreov1alpha1.WorkloadEndpoint, error) {
	if arb.Spec.ReleaseName == "" {
		return nil, nil
	}
	ar := &openchoreov1alpha1.AgentRelease{}
	if err := r.Get(ctx, types.NamespacedName{Namespace: arb.Namespace, Name: arb.Spec.ReleaseName}, ar); err != nil {
		if apierrors.IsNotFound(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("get AgentRelease %q: %w", arb.Spec.ReleaseName, err)
	}
	ep, ok := ar.Spec.Workload.Endpoints[endpoint]
	if !ok || ep.Port == 0 {
		return nil, nil
	}
	return &ep, nil
}
