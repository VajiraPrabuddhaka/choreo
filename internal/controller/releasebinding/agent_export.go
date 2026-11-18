// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package releasebinding

import (
	"context"

	"sigs.k8s.io/controller-runtime/pkg/client"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	pipelinecontext "github.com/openchoreo/openchoreo/internal/pipeline/component/context"
)

// The functions in this file give the AgentReleaseBinding controller the endpoint,
// manifest and readiness logic of a ReleaseBinding, so an agent resolves its
// dependencies, publishes its endpoints and reports readiness the way a component does.

// ResolveURLForVisibility returns the address of an endpoint for the visibility at
// which a dependency consumes it, or nil when the endpoint has none.
func ResolveURLForVisibility(
	ep openchoreov1alpha1.EndpointURLStatus,
	visibility openchoreov1alpha1.EndpointVisibility,
) *openchoreov1alpha1.EndpointURL {
	return resolveURLForVisibility(ep, visibility)
}

// ConnectionEnvVars returns the env vars that envBindings names for a resolved
// address.
func ConnectionEnvVars(
	bindings openchoreov1alpha1.ConnectionEnvBindings,
	url openchoreov1alpha1.EndpointURL,
) []pipelinecontext.EnvVarEntry {
	return buildEnvVarsForConnection(
		openchoreov1alpha1.WorkloadConnection{EnvBindings: bindings},
		openchoreov1alpha1.ResolvedConnection{URL: url},
	)
}

// ResolveEndpointURLStatuses returns the gateway URLs of the workload endpoints, from
// the routes among the rendered manifests.
func ResolveEndpointURLStatuses(
	ctx context.Context,
	resources []openchoreov1alpha1.RenderedManifest,
	endpoints map[string]openchoreov1alpha1.WorkloadEndpoint,
	environment *openchoreov1alpha1.Environment,
	dataPlane *openchoreov1alpha1.DataPlane,
) []openchoreov1alpha1.EndpointURLStatus {
	return resolveEndpointURLStatuses(ctx, resources, endpoints, environment, dataPlane)
}

// ResolveServiceURLs adds the in-cluster Service URL of each workload endpoint to
// existing, from the Service among the rendered manifests.
func ResolveServiceURLs(
	ctx context.Context,
	resources []openchoreov1alpha1.RenderedManifest,
	endpoints map[string]openchoreov1alpha1.WorkloadEndpoint,
	existing []openchoreov1alpha1.EndpointURLStatus,
) []openchoreov1alpha1.EndpointURLStatus {
	return resolveServiceURLs(ctx, resources, endpoints, existing)
}

// ResourceID returns the ID that a rendered resource has in a RenderedRelease.
func ResourceID(resource map[string]any, index int) string {
	return (&Reconciler{}).generateResourceID(resource, index)
}

// ToRenderedManifests converts rendered resources into the manifests of a
// RenderedRelease, each with the ID that ResourceID gives it.
func ToRenderedManifests(resources []map[string]any) ([]openchoreov1alpha1.RenderedManifest, error) {
	return (&Reconciler{}).convertToReleaseResources(resources)
}

// EvaluateResourcesStatus judges the health of applied resources the way a
// ReleaseBinding does: for a deployment, by its Deployment and the resources that
// support it, and otherwise by every resource.
func EvaluateResourcesStatus(
	statuses []openchoreov1alpha1.RenderedManifestStatus,
	workloadType string,
) (ready bool, reason, message string) {
	if WorkloadType(workloadType) == WorkloadTypeDeployment {
		return evaluateDeploymentStatus(statuses, WorkloadTypeDeployment)
	}
	return evaluateGenericStatus(statuses)
}

// CollectSecretReferences returns the SecretReferences that a workload and its
// overrides read, keyed by name. It fails when one does not exist or lacks the key
// that is asked for.
func CollectSecretReferences(
	ctx context.Context,
	c client.Client,
	namespace string,
	workload *openchoreov1alpha1.Workload,
	overrides *openchoreov1alpha1.WorkloadOverrideTemplateSpec,
) (map[string]*openchoreov1alpha1.SecretReference, error) {
	rb := &openchoreov1alpha1.ReleaseBinding{}
	rb.Namespace = namespace
	rb.Spec.WorkloadOverrides = overrides
	return (&Reconciler{Client: c}).collectSecretReferences(ctx, workload, rb)
}
