// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agentreleasebinding

import (
	"context"
	"errors"
	"fmt"
	"time"

	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	kerrors "k8s.io/apimachinery/pkg/util/errors"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/log"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/controller"
	"github.com/openchoreo/openchoreo/internal/controller/releasebinding"
	"github.com/openchoreo/openchoreo/internal/controller/renderedrelease"
	"github.com/openchoreo/openchoreo/internal/labels"
	"github.com/openchoreo/openchoreo/internal/networkpolicy"
	componentpipeline "github.com/openchoreo/openchoreo/internal/pipeline/component"
	pipelinecontext "github.com/openchoreo/openchoreo/internal/pipeline/component/context"
	"github.com/openchoreo/openchoreo/internal/pipeline/component/renderer"
	"github.com/openchoreo/openchoreo/internal/releaseline"
	"github.com/openchoreo/openchoreo/internal/template"
)

// errNotOwned is returned when a RenderedRelease of the binding's name belongs to
// another object.
var errNotOwned = errors.New("the RenderedRelease exists but is not owned by this AgentReleaseBinding")

// Reconciler reconciles an AgentReleaseBinding object. It renders the bound
// AgentRelease for its environment through the component pipeline, with the context
// that an Agent adds, and writes the result into a RenderedRelease.
type Reconciler struct {
	client.Client
	Scheme *runtime.Scheme

	// Pipeline is the component rendering pipeline. SetupWithManager creates it.
	Pipeline *componentpipeline.Pipeline

	// CELCostLimit bounds the accumulated cost of a single CEL expression. Zero selects
	// the template engine's built-in default.
	CELCostLimit uint64

	// RenderTimeout bounds each rendering step of a reconcile. Zero disables it.
	RenderTimeout time.Duration
}

// +kubebuilder:rbac:groups=openchoreo.dev,resources=agentreleasebindings,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=openchoreo.dev,resources=agentreleasebindings/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=openchoreo.dev,resources=agentreleasebindings/finalizers,verbs=update
// +kubebuilder:rbac:groups=openchoreo.dev,resources=agentreleases,verbs=get;list;watch
// +kubebuilder:rbac:groups=openchoreo.dev,resources=agents,verbs=get;list;watch
// +kubebuilder:rbac:groups=openchoreo.dev,resources=projects,verbs=get;list;watch
// +kubebuilder:rbac:groups=openchoreo.dev,resources=environments,verbs=get;list;watch
// +kubebuilder:rbac:groups=openchoreo.dev,resources=dataplanes,verbs=get;list;watch
// +kubebuilder:rbac:groups=openchoreo.dev,resources=clusterdataplanes,verbs=get;list;watch
// +kubebuilder:rbac:groups=openchoreo.dev,resources=releasebindings,verbs=get;list;watch
// +kubebuilder:rbac:groups=openchoreo.dev,resources=componentreleases,verbs=get;list;watch
// +kubebuilder:rbac:groups=openchoreo.dev,resources=resourcereleasebindings,verbs=get;list;watch
// +kubebuilder:rbac:groups=openchoreo.dev,resources=secretreferences,verbs=get;list;watch
// +kubebuilder:rbac:groups=openchoreo.dev,resources=renderedreleases,verbs=get;list;watch;create;update;patch;delete;deletecollection

// Reconcile is part of the main kubernetes reconciliation loop.
func (r *Reconciler) Reconcile(ctx context.Context, req ctrl.Request) (result ctrl.Result, rErr error) {
	logger := log.FromContext(ctx)

	binding := &openchoreov1alpha1.AgentReleaseBinding{}
	if err := r.Get(ctx, req.NamespacedName, binding); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	old := binding.DeepCopy()

	if !binding.DeletionTimestamp.IsZero() {
		return r.finalize(ctx, old, binding)
	}
	if added, err := r.ensureFinalizer(ctx, binding); err != nil || added {
		return ctrl.Result{}, err
	}

	if binding.Generation != binding.Status.ObservedGeneration {
		now := metav1.Now()
		binding.Status.LastSpecUpdateTime = &now
	}
	binding.Status.ObservedGeneration = binding.Generation

	defer func() {
		setReadyCondition(binding)
		if apiequality.Semantic.DeepEqual(old.Status, binding.Status) {
			return
		}
		if err := r.Status().Update(ctx, binding); err != nil {
			logger.Error(err, "Failed to update AgentReleaseBinding status")
			rErr = kerrors.NewAggregate([]error{rErr, err})
		}
	}()

	in, ok, err := r.fetchInputs(ctx, binding)
	if err != nil || !ok {
		return ctrl.Result{}, err
	}
	if binding.Spec.State == openchoreov1alpha1.ReleaseStateUndeploy {
		return r.handleUndeploy(ctx, binding)
	}
	return r.reconcileRelease(ctx, binding, in)
}

// inputs are the objects that a binding renders from.
type inputs struct {
	release     *openchoreov1alpha1.AgentRelease
	environment *openchoreov1alpha1.Environment
	dataPlane   *controller.DataPlaneResult
	agent       *openchoreov1alpha1.Agent
	project     *openchoreov1alpha1.Project
}

// fetchInputs reads the release, the environment, its data plane, the agent and the
// project. It reports false with ReleaseSynced set when one is missing or the
// release does not belong to the binding's agent.
func (r *Reconciler) fetchInputs(ctx context.Context, binding *openchoreov1alpha1.AgentReleaseBinding) (*inputs, bool, error) {
	ns := binding.Namespace
	notFound := func(err error, reason controller.ConditionReason, msg string) (*inputs, bool, error) {
		if apierrors.IsNotFound(err) {
			controller.MarkFalseCondition(binding, ConditionReleaseSynced, reason, msg)
			return nil, false, nil
		}
		return nil, false, err
	}

	in := &inputs{release: &openchoreov1alpha1.AgentRelease{}}
	if binding.Spec.ReleaseName == "" {
		controller.MarkFalseCondition(binding, ConditionReleaseSynced, ReasonAgentReleaseNotFound, "spec.releaseName is not set")
		return nil, false, nil
	}
	if err := r.Get(ctx, types.NamespacedName{Name: binding.Spec.ReleaseName, Namespace: ns}, in.release); err != nil {
		return notFound(err, ReasonAgentReleaseNotFound, fmt.Sprintf("AgentRelease %q not found", binding.Spec.ReleaseName))
	}
	owner := in.release.Spec.Owner
	if owner.ProjectName != binding.Spec.Owner.ProjectName || owner.AgentName != binding.Spec.Owner.AgentName {
		controller.MarkFalseCondition(binding, ConditionReleaseSynced, ReasonInvalidReleaseConfiguration,
			fmt.Sprintf("AgentRelease %q belongs to agent %s/%s, not to %s/%s", in.release.Name,
				owner.ProjectName, owner.AgentName, binding.Spec.Owner.ProjectName, binding.Spec.Owner.AgentName))
		return nil, false, nil
	}

	in.environment = &openchoreov1alpha1.Environment{}
	if err := r.Get(ctx, types.NamespacedName{Name: binding.Spec.Environment, Namespace: ns}, in.environment); err != nil {
		return notFound(err, ReasonEnvironmentNotFound, fmt.Sprintf("Environment %q not found", binding.Spec.Environment))
	}
	dp, err := controller.GetDataPlaneFromRef(ctx, r.Client, in.environment.Namespace, in.environment.Spec.DataPlaneRef)
	if err != nil {
		return notFound(err, ReasonDataPlaneNotFound, fmt.Sprintf("DataPlane not found for environment %q", in.environment.Name))
	}
	in.dataPlane = dp

	in.agent = &openchoreov1alpha1.Agent{}
	if err := r.Get(ctx, types.NamespacedName{Name: owner.AgentName, Namespace: ns}, in.agent); err != nil {
		return notFound(err, ReasonAgentNotFound, fmt.Sprintf("Agent %q not found", owner.AgentName))
	}
	in.project = &openchoreov1alpha1.Project{}
	if err := r.Get(ctx, types.NamespacedName{Name: owner.ProjectName, Namespace: ns}, in.project); err != nil {
		return notFound(err, ReasonProjectNotFound, fmt.Sprintf("Project %q not found", owner.ProjectName))
	}
	return in, true, nil
}

// reconcileRelease renders the release, writes the RenderedRelease, publishes the
// agent's endpoints and evaluates readiness.
func (r *Reconciler) reconcileRelease(ctx context.Context, binding *openchoreov1alpha1.AgentReleaseBinding, in *inputs) (ctrl.Result, error) {
	logger := log.FromContext(ctx)
	dataPlane := in.dataPlane.ToDataPlane()
	metadata := buildMetadataContext(metadataInput{
		release: in.release, agent: in.agent, project: in.project, dataPlane: dataPlane, environment: in.environment,
	})

	items, err := r.resolveDependencies(ctx, binding, in.release)
	if err != nil {
		return ctrl.Result{}, fmt.Errorf("failed to resolve dependencies: %w", err)
	}
	resources, err := r.resolveResourceDependencies(ctx, binding, in.release)
	if err != nil {
		return ctrl.Result{}, fmt.Errorf("failed to resolve resource dependencies: %w", err)
	}

	_, _, _, workload := renderObjects(in.release)
	secretRefs, err := releasebinding.CollectSecretReferences(ctx, r.Client, binding.Namespace, workload, binding.Spec.WorkloadOverrides)
	if err != nil {
		msg := fmt.Sprintf("Failed to collect SecretReferences: %v", err)
		controller.MarkFalseCondition(binding, ConditionReleaseSynced, ReasonRenderingFailed, msg)
		return ctrl.Result{}, fmt.Errorf("failed to collect SecretReferences: %w", err)
	}

	renderInput := buildRenderInput(renderSource{
		binding: binding, release: in.release, environment: in.environment, dataPlane: dataPlane,
		metadata: metadata, items: items, resources: resources, secretRefs: secretRefs,
	})
	ctx = template.WithReconcileBudget(ctx, r.CELCostLimit)
	output, err := r.Pipeline.Render(ctx, renderInput)
	if err != nil {
		controller.MarkFalseCondition(binding, ConditionReleaseSynced, ReasonRenderingFailed,
			fmt.Sprintf("Failed to render resources: %v", err))
		logger.Info("Failed to render the agent", "error", err)
		// A refused rule or a template error does not go away by retrying; a change to
		// an input brings the binding back.
		return ctrl.Result{}, nil
	}

	dataPlaneObjects, rendered, skipped := dataPlaneObjectsOf(output, metadata, in.release, dataPlane)
	manifests, err := releasebinding.ToRenderedManifests(dataPlaneObjects)
	if err != nil {
		controller.MarkFalseCondition(binding, ConditionReleaseSynced, ReasonRenderingFailed,
			fmt.Sprintf("Failed to convert the rendered resources: %v", err))
		return ctrl.Result{}, err
	}

	rr, op, err := r.writeRenderedRelease(ctx, binding, in.release, manifests)
	if err != nil {
		if errors.Is(err, errNotOwned) {
			controller.MarkFalseCondition(binding, ConditionReleaseSynced, ReasonReleaseOwnershipConflict, err.Error())
			return ctrl.Result{}, nil
		}
		controller.MarkFalseCondition(binding, ConditionReleaseSynced, ReasonReleaseUpdateFailed,
			fmt.Sprintf("Failed to write the RenderedRelease: %v", err))
		return ctrl.Result{}, err
	}

	// Publish the agent's endpoints even while its own dependencies are pending, so
	// the agents that call it can resolve it.
	binding.Status.Endpoints = releasebinding.ResolveEndpointURLStatuses(ctx, manifests, in.release.Spec.Workload.Endpoints,
		in.environment, dataPlane)
	binding.Status.Endpoints = releasebinding.ResolveServiceURLs(ctx, manifests, in.release.Spec.Workload.Endpoints,
		binding.Status.Endpoints)
	// Record which generation the endpoints describe before the guards below can
	// return, so an Endpoint routing to this agent can tell a missing Service from one
	// not reported yet without waiting on the agent's own dependencies.
	binding.Status.EndpointsObservedGeneration = binding.Generation

	if !setConnectionsCondition(binding) {
		logger.Info("Connections not yet resolved, waiting for the providers' endpoints",
			"pending", len(binding.Status.PendingConnections))
		return ctrl.Result{}, nil
	}
	if !setResourceDependenciesCondition(binding) {
		logger.Info("Resource dependencies not yet resolved, waiting for the providers' outputs",
			"pending", len(binding.Status.PendingResourceDependencies))
		return ctrl.Result{}, nil
	}

	msg := fmt.Sprintf("RenderedRelease %q is up to date with %d resources", rr.Name, len(manifests))
	reason := ReasonReleaseSynced
	if op == controllerutil.OperationResultCreated || op == controllerutil.OperationResultUpdated {
		msg = fmt.Sprintf("RenderedRelease %q %s with %d resources", rr.Name, op, len(manifests))
		reason = ReasonReleaseCreated
	}
	if skipped > 0 {
		msg += fmt.Sprintf("; %d observability plane resources were skipped, which agents do not support yet", skipped)
	}
	controller.MarkTrueCondition(binding, ConditionReleaseSynced, reason, msg)

	if op == controllerutil.OperationResultCreated || op == controllerutil.OperationResultUpdated {
		// The RenderedRelease controller applies the new spec; its status update brings
		// the binding back to evaluate readiness.
		return ctrl.Result{RequeueAfter: time.Second}, nil
	}
	r.setResourcesReady(ctx, binding, in.release, rr, rendered)
	return ctrl.Result{}, nil
}

// renderSource holds what an agent is rendered from in one environment.
type renderSource struct {
	binding     *openchoreov1alpha1.AgentReleaseBinding
	release     *openchoreov1alpha1.AgentRelease
	environment *openchoreov1alpha1.Environment
	dataPlane   *openchoreov1alpha1.DataPlane
	metadata    pipelinecontext.MetadataContext
	items       []pipelinecontext.AgentDependencyItem
	resources   []pipelinecontext.AgentResourceDependencyItem
	secretRefs  map[string]*openchoreov1alpha1.SecretReference
}

// buildRenderInput assembles the input of the component pipeline for an agent: the
// objects the release froze, the binding's settings for the environment, and the
// context that the Agent adds.
func buildRenderInput(in renderSource) *componentpipeline.RenderInput {
	component, componentType, traits, workload := renderObjects(in.release)
	return &componentpipeline.RenderInput{
		ComponentType:           componentType,
		Component:               component,
		Traits:                  traits,
		Workload:                workload,
		Environment:             in.environment,
		ReleaseBinding:          bindingSettings(in.binding),
		DataPlane:               in.dataPlane,
		SecretReferences:        in.secretRefs,
		Metadata:                in.metadata,
		DependencyItems:         connectionItems(in.items),
		ResourceDependencyItems: resourceItems(in.resources),
		AgentContext:            buildAgentContext(in.release, in.items, in.resources),
	}
}

// dataPlaneObjectsOf returns the data plane objects of a render, with the ingress
// policy of the agent's pods added, which follows the visibility of its endpoints as a
// component's does. It also returns the objects by the template that rendered them,
// and the number of objects for another plane, which agents do not support yet.
func dataPlaneObjectsOf(output *componentpipeline.RenderOutput, metadata pipelinecontext.MetadataContext,
	release *openchoreov1alpha1.AgentRelease, dataPlane *openchoreov1alpha1.DataPlane) ([]map[string]any, renderedState, int) {
	rendered := make([]renderer.RenderedResource, 0, len(output.Resources))
	objects := make([]map[string]any, 0, len(output.Resources)+1)
	skipped := 0
	for _, rr := range output.Resources {
		if rr.TargetPlane != openchoreov1alpha1.TargetPlaneDataPlane {
			skipped++
			continue
		}
		rendered = append(rendered, rr)
		objects = append(objects, rr.Resource)
	}
	objects = append(objects, networkpolicy.MakeComponentPolicies(networkpolicy.ComponentPolicyParams{
		Namespace:     metadata.Namespace,
		CPNamespace:   metadata.ComponentNamespace,
		Environment:   metadata.EnvironmentName,
		ComponentName: metadata.ComponentName,
		PodSelectors:  metadata.PodSelectors,
		Endpoints:     release.Spec.Workload.Endpoints,
		Provider:      networkpolicy.ProviderFromAnnotations(dataPlane.Annotations),
	})...)
	return objects, renderedState{byTemplate: indexByTemplate(rendered), context: output.Context}, skipped
}

// writeRenderedRelease creates or updates the binding's RenderedRelease.
func (r *Reconciler) writeRenderedRelease(ctx context.Context, binding *openchoreov1alpha1.AgentReleaseBinding,
	release *openchoreov1alpha1.AgentRelease, manifests []openchoreov1alpha1.RenderedManifest) (
	*openchoreov1alpha1.RenderedRelease, controllerutil.OperationResult, error) {
	rr := &openchoreov1alpha1.RenderedRelease{ObjectMeta: metav1.ObjectMeta{
		Name:      releaseline.RenderedReleaseName(binding.Spec.Owner.AgentName, "", binding.Spec.Environment),
		Namespace: binding.Namespace,
	}}
	op, err := controllerutil.CreateOrUpdate(ctx, r.Client, rr, func() error {
		if rr.UID != "" && !metav1.IsControlledBy(rr, binding) {
			return errNotOwned
		}
		rr.Labels = map[string]string{
			labels.LabelKeyNamespaceName:    binding.Namespace,
			labels.LabelKeyProjectName:      binding.Spec.Owner.ProjectName,
			labels.LabelKeyAgentName:        binding.Spec.Owner.AgentName,
			labels.LabelKeyEnvironmentName:  binding.Spec.Environment,
			labels.LabelKeyAgentReleaseName: release.Name,
			labels.LabelKeyAgentReleaseUID:  string(release.UID),
		}
		rr.Spec = openchoreov1alpha1.RenderedReleaseSpec{
			Owner: openchoreov1alpha1.RenderedReleaseOwner{
				ProjectName: binding.Spec.Owner.ProjectName,
				AgentName:   binding.Spec.Owner.AgentName,
			},
			EnvironmentName: binding.Spec.Environment,
			TargetPlane:     openchoreov1alpha1.TargetPlaneDataPlane,
			Mode:            renderedrelease.ManageMode(rr.Spec.Mode),
			Resources:       manifests,
		}
		return controllerutil.SetControllerReference(binding, rr, r.Scheme)
	})
	return rr, op, err
}

// setReadyCondition aggregates the binding's conditions into Ready. ReleaseSynced and
// ResourcesReady must be True, and ConnectionsResolved and ResourceDependenciesReady
// must not be False.
func setReadyCondition(binding *openchoreov1alpha1.AgentReleaseBinding) {
	find := func(t controller.ConditionType) *metav1.Condition {
		for i := range binding.Status.Conditions {
			if binding.Status.Conditions[i].Type == string(t) {
				return &binding.Status.Conditions[i]
			}
		}
		return nil
	}
	isTrue := func(c *metav1.Condition) bool { return c != nil && c.Status == metav1.ConditionTrue }

	synced, ready := find(ConditionReleaseSynced), find(ConditionResourcesReady)
	connections, resources := find(ConditionConnectionsResolved), find(ConditionResourceDependenciesReady)
	for _, c := range []*metav1.Condition{synced, connections, resources, ready} {
		if c != nil && c.Status != metav1.ConditionTrue {
			controller.MarkFalseCondition(binding, ConditionReady, controller.ConditionReason(c.Reason), c.Message)
			return
		}
	}
	if isTrue(synced) && isTrue(ready) {
		controller.MarkTrueCondition(binding, ConditionReady, ReasonReady, "AgentReleaseBinding is ready")
		return
	}
	controller.MarkFalseCondition(binding, ConditionReady, ReasonResourcesProgressing, "Resources are being evaluated")
}

// SetupWithManager sets up the controller with the Manager.
func (r *Reconciler) SetupWithManager(mgr ctrl.Manager) error {
	if r.Pipeline == nil {
		r.Pipeline = componentpipeline.NewPipeline(
			componentpipeline.WithCostLimit(r.CELCostLimit),
			componentpipeline.WithRenderTimeout(r.RenderTimeout),
		)
	}
	if err := r.setupIndexes(context.Background(), mgr); err != nil {
		return fmt.Errorf("failed to setup AgentReleaseBinding indexes: %w", err)
	}

	return ctrl.NewControllerManagedBy(mgr).
		For(&openchoreov1alpha1.AgentReleaseBinding{}).
		Owns(&openchoreov1alpha1.RenderedRelease{}).
		Watches(&openchoreov1alpha1.AgentRelease{}, handler.EnqueueRequestsFromMapFunc(r.bindingsForRelease)).
		Watches(&openchoreov1alpha1.Agent{}, handler.EnqueueRequestsFromMapFunc(r.bindingsForAgent)).
		Watches(&openchoreov1alpha1.ReleaseBinding{}, handler.EnqueueRequestsFromMapFunc(r.consumersOfComponent),
			builder.WithPredicates(changedPredicate(componentEndpoints))).
		Watches(&openchoreov1alpha1.AgentReleaseBinding{}, handler.EnqueueRequestsFromMapFunc(r.consumersOfAgent),
			builder.WithPredicates(changedPredicate(agentEndpoints))).
		Watches(&openchoreov1alpha1.ResourceReleaseBinding{}, handler.EnqueueRequestsFromMapFunc(r.consumersOfResource),
			builder.WithPredicates(changedPredicate(resourceOutputs))).
		Watches(&openchoreov1alpha1.DataPlane{}, handler.EnqueueRequestsFromMapFunc(r.bindingsInScope),
			builder.WithPredicates(changedPredicate(renderInputs))).
		Watches(&openchoreov1alpha1.ClusterDataPlane{}, handler.EnqueueRequestsFromMapFunc(r.bindingsInScope),
			builder.WithPredicates(changedPredicate(renderInputs))).
		Watches(&openchoreov1alpha1.Environment{}, handler.EnqueueRequestsFromMapFunc(r.bindingsInScope)).
		Named("agentreleasebinding").
		Complete(r)
}
