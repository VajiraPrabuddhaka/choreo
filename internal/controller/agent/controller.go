// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	kerrors "k8s.io/apimachinery/pkg/util/errors"
	"k8s.io/client-go/tools/record"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/log"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/agentrelease"
	"github.com/openchoreo/openchoreo/internal/agentskill"
	"github.com/openchoreo/openchoreo/internal/controller"
	"github.com/openchoreo/openchoreo/internal/labels"
	"github.com/openchoreo/openchoreo/internal/releaseline"
	componentvalidation "github.com/openchoreo/openchoreo/internal/validation/component"
)

const (
	// skillPinTimeout bounds the registry calls that pin the skills of one Agent.
	skillPinTimeout = 30 * time.Second

	// skillPinRetryInterval is how long to wait before pinning again after a registry
	// failure, which may be passing.
	skillPinRetryInterval = time.Minute
)

// Reconciler reconciles an Agent object. It checks the Agent against its type, and
// with autoDeploy, cuts an AgentRelease and binds it in the first environment.
type Reconciler struct {
	client.Client
	Scheme   *runtime.Scheme
	Recorder record.EventRecorder

	// SkillResolver pins the skills of an Agent. SetupWithManager defaults it to a
	// registry resolver over SkillInsecureRegistries.
	SkillResolver agentskill.Resolver

	// SkillInsecureRegistries are the registries (host[:port]) that the default skill
	// resolver may reach over plain HTTP, such as a local development registry.
	SkillInsecureRegistries []string
}

// +kubebuilder:rbac:groups=openchoreo.dev,resources=agents,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=openchoreo.dev,resources=agents/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=openchoreo.dev,resources=agents/finalizers,verbs=update
// +kubebuilder:rbac:groups=openchoreo.dev,resources=agenttypes,verbs=get;list;watch
// +kubebuilder:rbac:groups=openchoreo.dev,resources=clusteragenttypes,verbs=get;list;watch
// +kubebuilder:rbac:groups=openchoreo.dev,resources=agentreleases,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=openchoreo.dev,resources=agentreleasebindings,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=openchoreo.dev,resources=traits,verbs=get;list;watch
// +kubebuilder:rbac:groups=openchoreo.dev,resources=clustertraits,verbs=get;list;watch
// +kubebuilder:rbac:groups=openchoreo.dev,resources=workflows,verbs=get;list;watch
// +kubebuilder:rbac:groups=openchoreo.dev,resources=clusterworkflows,verbs=get;list;watch
// +kubebuilder:rbac:groups=openchoreo.dev,resources=resources,verbs=get;list;watch
// +kubebuilder:rbac:groups=openchoreo.dev,resources=workloads,verbs=get;list;watch;delete
// +kubebuilder:rbac:groups=openchoreo.dev,resources=components,verbs=get;list;watch
// +kubebuilder:rbac:groups=openchoreo.dev,resources=projects,verbs=get;list;watch
// +kubebuilder:rbac:groups=openchoreo.dev,resources=deploymentpipelines,verbs=get;list;watch
// +kubebuilder:rbac:groups="",resources=events,verbs=create;patch

// Reconcile is part of the main kubernetes reconciliation loop.
func (r *Reconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	agent := &openchoreov1alpha1.Agent{}
	if err := r.Get(ctx, req.NamespacedName, agent); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		logger.Error(err, "Failed to get Agent")
		return ctrl.Result{}, err
	}

	old := agent.DeepCopy()
	if !agent.DeletionTimestamp.IsZero() {
		logger.Info("Finalizing Agent")
		return r.finalize(ctx, old, agent)
	}

	if added, err := r.ensureFinalizer(ctx, agent); err != nil || added {
		return ctrl.Result{}, err
	}

	return r.reconcileAgent(ctx, agent)
}

// reconcileAgent checks the Agent against its type and, with autoDeploy, releases it.
// A check that fails sets the Ready condition and stops the reconcile without an
// error, as a watch on the cause brings the Agent back.
func (r *Reconciler) reconcileAgent(ctx context.Context, agent *openchoreov1alpha1.Agent) (result ctrl.Result, rErr error) {
	logger := log.FromContext(ctx)
	old := agent.DeepCopy()

	defer func() {
		agent.Status.ObservedGeneration = agent.Generation
		if apiequality.Semantic.DeepEqual(old.Status, agent.Status) {
			return
		}
		if err := r.Status().Update(ctx, agent); err != nil {
			logger.Error(err, "Failed to update Agent status")
			rErr = kerrors.NewAggregate([]error{rErr, err})
		}
	}()

	agentType, err := r.fetchAgentType(ctx, agent)
	if err != nil || agentType == nil {
		return ctrl.Result{}, err
	}
	if ok, err := r.validateWorkflow(ctx, agent, &agentType.Spec); err != nil || !ok {
		return ctrl.Result{}, err
	}
	built, ok, err := r.fetchBuiltWorkload(ctx, agent)
	if err != nil || !ok {
		return ctrl.Result{}, err
	}
	if !validateWorkload(agent, built) {
		return ctrl.Result{}, nil
	}
	if !validateSystemPrompt(agent, built) {
		return ctrl.Result{}, nil
	}
	if !validateTraits(agent, agentType) {
		return ctrl.Result{}, nil
	}
	traits, clusterTraits, err := r.fetchTraits(ctx, agent, &agentType.Spec)
	if err != nil || traits == nil {
		return ctrl.Result{}, err
	}
	if ok, err := r.checkNameIsFree(ctx, agent); err != nil || !ok {
		return ctrl.Result{}, err
	}
	resourceTypes, err := r.resolveModelResources(ctx, agent)
	if err != nil || resourceTypes == nil {
		return ctrl.Result{}, err
	}
	skills, retry, err := r.pinSkills(ctx, agent)
	if err != nil || skills == nil {
		return ctrl.Result{RequeueAfter: retry}, err
	}
	firstEnv, err := r.firstEnvironment(ctx, agent)
	if err != nil || firstEnv == "" {
		return ctrl.Result{}, err
	}

	if !agent.Spec.AutoDeploy {
		controller.MarkTrueCondition(agent, ConditionReady, ReasonReconciled, "Agent validated against its type")
		return ctrl.Result{}, nil
	}

	latest, err := r.handleAutoDeploy(ctx, agent, built, agentType, traits, clusterTraits, resourceTypes, skills, firstEnv)
	agent.Status.LatestRelease = latest
	if err != nil {
		msg := fmt.Sprintf("Failed to handle autoDeploy: %v", err)
		controller.MarkFalseCondition(agent, ConditionReady, ReasonAutoDeployFailed, msg)
		logger.Error(err, "Failed to handle autoDeploy")
		if apierrors.IsInvalid(err) || apierrors.IsBadRequest(err) {
			r.Recorder.Event(agent, corev1.EventTypeWarning, string(ReasonAutoDeployFailed), msg)
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	controller.MarkTrueCondition(agent, ConditionReady, ReasonAgentReleaseReady,
		fmt.Sprintf("AgentRelease %q is bound in environment %q", latest.Name, firstEnv))
	return ctrl.Result{}, nil
}

// fetchAgentType returns the type of the Agent in its namespace-scoped form, or nil
// with the condition set when it does not exist.
func (r *Reconciler) fetchAgentType(ctx context.Context, agent *openchoreov1alpha1.Agent) (*openchoreov1alpha1.AgentReleaseAgentType, error) {
	ref := agent.Spec.AgentType
	if ref.Kind == openchoreov1alpha1.AgentTypeRefKindClusterAgentType {
		cat := &openchoreov1alpha1.ClusterAgentType{}
		if err := r.Get(ctx, types.NamespacedName{Name: ref.Name}, cat); err != nil {
			if apierrors.IsNotFound(err) {
				controller.MarkFalseCondition(agent, ConditionReady, ReasonAgentTypeNotFound,
					fmt.Sprintf("ClusterAgentType %q not found", ref.Name))
				return nil, nil
			}
			return nil, fmt.Errorf("failed to get ClusterAgentType %q: %w", ref.Name, err)
		}
		return &openchoreov1alpha1.AgentReleaseAgentType{
			Kind: openchoreov1alpha1.AgentTypeRefKindClusterAgentType,
			Name: cat.Name,
			Spec: cat.Spec.ToAgentTypeSpec(),
		}, nil
	}

	at := &openchoreov1alpha1.AgentType{}
	if err := r.Get(ctx, types.NamespacedName{Name: ref.Name, Namespace: agent.Namespace}, at); err != nil {
		if apierrors.IsNotFound(err) {
			controller.MarkFalseCondition(agent, ConditionReady, ReasonAgentTypeNotFound,
				fmt.Sprintf("AgentType %q not found", ref.Name))
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get AgentType %q: %w", ref.Name, err)
	}
	return &openchoreov1alpha1.AgentReleaseAgentType{
		Kind: openchoreov1alpha1.AgentTypeRefKindAgentType,
		Name: at.Name,
		Spec: at.Spec,
	}, nil
}

// validateWorkflow checks that the workflow of the Agent is allowed by its type and
// exists. An Agent without a workflow passes.
func (r *Reconciler) validateWorkflow(ctx context.Context, agent *openchoreov1alpha1.Agent, spec *openchoreov1alpha1.AgentTypeSpec) (bool, error) {
	wf := agent.Spec.Workflow
	if wf == nil {
		return true, nil
	}
	allowed := false
	for _, ref := range spec.AllowedWorkflows {
		if ref.Kind == wf.Kind && ref.Name == wf.Name {
			allowed = true
			break
		}
	}
	if !allowed {
		controller.MarkFalseCondition(agent, ConditionReady, ReasonWorkflowNotAllowed,
			fmt.Sprintf("Workflow %q (kind %s) is not allowed by agent type %q", wf.Name, wf.Kind, agent.Spec.AgentType.Name))
		return false, nil
	}
	if _, err := controller.ResolveWorkflow(ctx, r.Client, agent.Namespace, wf.Kind, wf.Name); err != nil {
		if apierrors.IsNotFound(err) {
			controller.MarkFalseCondition(agent, ConditionReady, ReasonWorkflowNotFound,
				fmt.Sprintf("Workflow %q (kind %s) not found", wf.Name, wf.Kind))
			return false, nil
		}
		return false, fmt.Errorf("failed to get workflow %q: %w", wf.Name, err)
	}
	return true, nil
}

// fetchBuiltWorkload returns the Workload object that the build of the Agent wrote, or
// nil for an Agent without spec.workflow. While an Agent that builds has no Workload
// yet, it reports false with the condition set. That is not an error: the Workload
// watch brings the Agent back once its build writes one.
func (r *Reconciler) fetchBuiltWorkload(ctx context.Context, agent *openchoreov1alpha1.Agent) (*openchoreov1alpha1.Workload, bool, error) {
	wf := agent.Spec.Workflow
	if agent.Spec.Workload != nil || wf == nil {
		return nil, true, nil
	}
	workloads := &openchoreov1alpha1.WorkloadList{}
	if err := r.List(ctx, workloads, client.InNamespace(agent.Namespace), client.MatchingFields{
		controller.IndexKeyWorkloadAgentOwner: controller.MakeAgentOwnerKey(agent.Spec.Owner.ProjectName, agent.Name),
	}); err != nil {
		return nil, false, fmt.Errorf("failed to list the Workloads of the Agent: %w", err)
	}
	switch len(workloads.Items) {
	case 0:
		controller.MarkFalseCondition(agent, ConditionReady, ReasonAwaitingBuild, fmt.Sprintf(
			"Waiting for a build to write the Agent's Workload. Start one with a WorkflowRun of workflow %q (kind %s) "+
				"labeled %s=%s and %s=%s", wf.Name, wf.Kind,
			labels.LabelKeyProjectName, agent.Spec.Owner.ProjectName, labels.LabelKeyAgentName, agent.Name))
		return nil, false, nil
	case 1:
		return &workloads.Items[0], true, nil
	default:
		names := make([]string, 0, len(workloads.Items))
		for _, w := range workloads.Items {
			names = append(names, w.Name)
		}
		sort.Strings(names)
		controller.MarkFalseCondition(agent, ConditionReady, ReasonInvalidConfiguration, fmt.Sprintf(
			"The Agent owns %d Workloads (%s), and it takes its workload from exactly one", len(names), strings.Join(names, ", ")))
		return nil, false, nil
	}
}

// validateWorkload checks that the Agent has a workload, inline or written by its
// build, and that every endpoint of it has a protocol.
func validateWorkload(agent *openchoreov1alpha1.Agent, built *openchoreov1alpha1.Workload) bool {
	workload := agentrelease.WorkloadOf(agent, built)
	if workload == nil {
		controller.MarkFalseCondition(agent, ConditionReady, ReasonWorkloadNotFound,
			"The Agent has no workload. Set spec.workload, or set spec.workflow to build one")
		return false
	}
	names := make([]string, 0, len(workload.Endpoints))
	for name := range workload.Endpoints {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if workload.Endpoints[name].EffectiveProtocol() == "" {
			controller.MarkFalseCondition(agent, ConditionReady, ReasonInvalidConfiguration,
				fmt.Sprintf("Workload endpoint %q needs a protocol", name))
			return false
		}
	}
	return true
}

// validateSystemPrompt checks that the system prompt of the Agent can be read. A
// workload file that it names has to exist, have an inline value and hold a prompt
// after its frontmatter.
func validateSystemPrompt(agent *openchoreov1alpha1.Agent, built *openchoreov1alpha1.Workload) bool {
	if _, err := agentrelease.ResolveSystemPrompt(agent, built); err != nil {
		controller.MarkFalseCondition(agent, ConditionReady, ReasonSystemPromptNotResolved,
			fmt.Sprintf("Cannot read the system prompt: %v", err))
		return false
	}
	return true
}

// validateTraits checks that the traits of the Agent are allowed by its type and that
// their instance names are unique, also against the type's embedded traits.
func validateTraits(agent *openchoreov1alpha1.Agent, agentType *openchoreov1alpha1.AgentReleaseAgentType) bool {
	if err := componentvalidation.ValidateAllowedTraits(agent.Spec.Traits, agentType.Spec.AllowedTraits); err != nil {
		controller.MarkFalseCondition(agent, ConditionReady, ReasonInvalidConfiguration,
			fmt.Sprintf("Agent type %q: %v", agentType.Name, err))
		return false
	}
	if err := componentvalidation.ValidateTraitInstanceNameUniqueness(agent.Spec.Traits, agentType.Spec.Traits); err != nil {
		controller.MarkFalseCondition(agent, ConditionReady, ReasonInvalidConfiguration,
			fmt.Sprintf("Agent type %q: %v", agentType.Name, err))
		return false
	}
	return true
}

// fetchTraits returns the specs of the type's embedded traits and of the Agent's
// traits, keyed by name. It returns nil maps with the condition set when one does not
// exist.
func (r *Reconciler) fetchTraits(ctx context.Context, agent *openchoreov1alpha1.Agent, spec *openchoreov1alpha1.AgentTypeSpec) (
	map[string]openchoreov1alpha1.TraitSpec, map[string]openchoreov1alpha1.ClusterTraitSpec, error) {
	traits := map[string]openchoreov1alpha1.TraitSpec{}
	clusterTraits := map[string]openchoreov1alpha1.ClusterTraitSpec{}

	add := func(kind openchoreov1alpha1.TraitRefKind, name string) (bool, error) {
		var err error
		if kind == openchoreov1alpha1.TraitRefKindClusterTrait {
			if _, ok := clusterTraits[name]; ok {
				return true, nil
			}
			t := &openchoreov1alpha1.ClusterTrait{}
			if err = r.Get(ctx, types.NamespacedName{Name: name}, t); err == nil {
				clusterTraits[name] = t.Spec
			}
		} else {
			if _, ok := traits[name]; ok {
				return true, nil
			}
			t := &openchoreov1alpha1.Trait{}
			if err = r.Get(ctx, types.NamespacedName{Name: name, Namespace: agent.Namespace}, t); err == nil {
				traits[name] = t.Spec
			}
		}
		if apierrors.IsNotFound(err) {
			controller.MarkFalseCondition(agent, ConditionReady, ReasonTraitNotFound,
				fmt.Sprintf("%s %q not found", traitKindName(kind), name))
			return false, nil
		}
		return err == nil, err
	}

	for _, t := range spec.Traits {
		if ok, err := add(t.Kind, t.Name); err != nil || !ok {
			return nil, nil, err
		}
	}
	for _, t := range agent.Spec.Traits {
		if ok, err := add(t.Kind, t.Name); err != nil || !ok {
			return nil, nil, err
		}
	}
	return traits, clusterTraits, nil
}

func traitKindName(kind openchoreov1alpha1.TraitRefKind) string {
	if kind == "" {
		return string(openchoreov1alpha1.TraitRefKindTrait)
	}
	return string(kind)
}

// checkNameIsFree checks that no Component of the namespace has the Agent's name.
// Their RenderedReleases, and in one project their data plane objects, would collide.
func (r *Reconciler) checkNameIsFree(ctx context.Context, agent *openchoreov1alpha1.Agent) (bool, error) {
	comp := &openchoreov1alpha1.Component{}
	err := r.Get(ctx, types.NamespacedName{Name: agent.Name, Namespace: agent.Namespace}, comp)
	if apierrors.IsNotFound(err) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("failed to check for a Component named %q: %w", agent.Name, err)
	}
	controller.MarkFalseCondition(agent, ConditionReady, ReasonInvalidConfiguration,
		fmt.Sprintf("A Component named %q exists in namespace %q. An Agent and a Component of one namespace cannot share a name, "+
			"because their rendered objects would collide", agent.Name, agent.Namespace))
	return false, nil
}

// resolveModelResources returns the type name of each model Resource of the Agent,
// which the release freezes. It returns nil with the condition set when a Resource does
// not exist or belongs to another project.
func (r *Reconciler) resolveModelResources(ctx context.Context, agent *openchoreov1alpha1.Agent) (map[string]string, error) {
	typeNames := map[string]string{}
	if agent.Spec.Models == nil {
		return typeNames, nil
	}
	for _, dep := range agent.Spec.Models.Resources {
		res := &openchoreov1alpha1.Resource{}
		if err := r.Get(ctx, types.NamespacedName{Name: dep.Ref, Namespace: agent.Namespace}, res); err != nil {
			if apierrors.IsNotFound(err) {
				controller.MarkFalseCondition(agent, ConditionReady, ReasonResourceNotFound,
					fmt.Sprintf("Model Resource %q not found", dep.Ref))
				return nil, nil
			}
			return nil, fmt.Errorf("failed to get Resource %q: %w", dep.Ref, err)
		}
		if res.Spec.Owner.ProjectName != agent.Spec.Owner.ProjectName {
			controller.MarkFalseCondition(agent, ConditionReady, ReasonInvalidConfiguration,
				fmt.Sprintf("Model Resource %q belongs to project %q. A model Resource has to be in the agent's own project %q",
					dep.Ref, res.Spec.Owner.ProjectName, agent.Spec.Owner.ProjectName))
			return nil, nil
		}
		typeNames[dep.Ref] = res.Spec.Type.Name
	}
	return typeNames, nil
}

// pinSkills pins each skill of the Agent as an image with a digest. A skill whose
// source is the same as in the latest release keeps that release's pin, so a tag that
// moves does not cut a release by itself. It returns nil with the condition set, and
// a retry interval for a registry failure, when a skill cannot be pinned.
func (r *Reconciler) pinSkills(ctx context.Context, agent *openchoreov1alpha1.Agent) ([]openchoreov1alpha1.AgentReleaseSkill, time.Duration, error) {
	pinned := []openchoreov1alpha1.AgentReleaseSkill{}
	if agent.Spec.Workspace == nil || len(agent.Spec.Workspace.Skills) == 0 {
		return pinned, 0, nil
	}

	previous, err := r.latestReleaseSkills(ctx, agent)
	if err != nil {
		return nil, 0, err
	}

	pinCtx, cancel := context.WithTimeout(ctx, skillPinTimeout)
	defer cancel()
	for _, skill := range agent.Spec.Workspace.Skills {
		if p, ok := previous[skill.Name]; ok && apiequality.Semantic.DeepEqual(p.Source, skill.Source) {
			pinned = append(pinned, p)
			continue
		}
		pin, err := r.SkillResolver.Pin(pinCtx, skill.Source)
		if err != nil {
			controller.MarkFalseCondition(agent, ConditionReady, ReasonSkillNotPinned,
				fmt.Sprintf("Skill %q could not be pinned: %v", skill.Name, err))
			if errors.Is(err, agentskill.ErrSourceNotSupported) {
				return nil, 0, nil
			}
			return nil, skillPinRetryInterval, nil
		}
		pinned = append(pinned, openchoreov1alpha1.AgentReleaseSkill{
			Name:       skill.Name,
			Ref:        pin.Ref,
			HasScripts: pin.HasScripts,
			Source:     *skill.Source.DeepCopy(),
		})
	}
	return pinned, 0, nil
}

// latestReleaseSkills returns the pinned skills of the Agent's latest release by name.
func (r *Reconciler) latestReleaseSkills(ctx context.Context, agent *openchoreov1alpha1.Agent) (map[string]openchoreov1alpha1.AgentReleaseSkill, error) {
	out := map[string]openchoreov1alpha1.AgentReleaseSkill{}
	if agent.Status.LatestRelease == nil {
		return out, nil
	}
	release := &openchoreov1alpha1.AgentRelease{}
	err := r.Get(ctx, types.NamespacedName{Name: agent.Status.LatestRelease.Name, Namespace: agent.Namespace}, release)
	if apierrors.IsNotFound(err) {
		return out, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get AgentRelease %q: %w", agent.Status.LatestRelease.Name, err)
	}
	for _, s := range release.Spec.Skills {
		out[s.Name] = s
	}
	return out, nil
}

// firstEnvironment returns the root environment of the project's deployment pipeline,
// or "" with the condition set when the project or the pipeline is not usable.
func (r *Reconciler) firstEnvironment(ctx context.Context, agent *openchoreov1alpha1.Agent) (string, error) {
	project := &openchoreov1alpha1.Project{}
	if err := r.Get(ctx, types.NamespacedName{Name: agent.Spec.Owner.ProjectName, Namespace: agent.Namespace}, project); err != nil {
		if apierrors.IsNotFound(err) {
			controller.MarkFalseCondition(agent, ConditionReady, ReasonProjectNotFound,
				fmt.Sprintf("Project %q not found", agent.Spec.Owner.ProjectName))
			return "", nil
		}
		return "", fmt.Errorf("failed to get Project %q: %w", agent.Spec.Owner.ProjectName, err)
	}
	if project.Spec.DeploymentPipelineRef.Name == "" {
		controller.MarkFalseCondition(agent, ConditionReady, ReasonInvalidConfiguration,
			fmt.Sprintf("Project %q has an empty deploymentPipelineRef", project.Name))
		return "", nil
	}
	pipeline := &openchoreov1alpha1.DeploymentPipeline{}
	if err := r.Get(ctx, types.NamespacedName{Name: project.Spec.DeploymentPipelineRef.Name, Namespace: project.Namespace}, pipeline); err != nil {
		if apierrors.IsNotFound(err) {
			controller.MarkFalseCondition(agent, ConditionReady, ReasonDeploymentPipelineNotFound,
				fmt.Sprintf("DeploymentPipeline %q not found", project.Spec.DeploymentPipelineRef.Name))
			return "", nil
		}
		return "", fmt.Errorf("failed to get DeploymentPipeline %q: %w", project.Spec.DeploymentPipelineRef.Name, err)
	}
	firstEnv, err := controller.FindRootEnvironment(pipeline)
	if err != nil {
		controller.MarkFalseCondition(agent, ConditionReady, ReasonInvalidConfiguration,
			fmt.Sprintf("Invalid deployment pipeline configuration: %v", err))
		return "", nil
	}
	return firstEnv, nil
}

// handleAutoDeploy cuts the AgentRelease of the Agent's current content and binds it in
// the first environment. It returns the latest release to record in status, which is
// set even when the binding fails.
func (r *Reconciler) handleAutoDeploy(
	ctx context.Context,
	agent *openchoreov1alpha1.Agent,
	built *openchoreov1alpha1.Workload,
	agentType *openchoreov1alpha1.AgentReleaseAgentType,
	traits map[string]openchoreov1alpha1.TraitSpec,
	clusterTraits map[string]openchoreov1alpha1.ClusterTraitSpec,
	resourceTypes map[string]string,
	skills []openchoreov1alpha1.AgentReleaseSkill,
	firstEnv string,
) (*openchoreov1alpha1.LatestRelease, error) {
	spec, err := agentrelease.BuildSpec(agentrelease.BuildInput{
		Agent:              agent,
		Workload:           built,
		AgentType:          *agentType,
		Traits:             traits,
		ClusterTraits:      clusterTraits,
		ModelResourceTypes: resourceTypes,
		Skills:             skills,
	})
	if err != nil {
		return agent.Status.LatestRelease, fmt.Errorf("failed to build the AgentRelease: %w", err)
	}
	releaseHash := agentrelease.ComputeHash(spec)
	releaseName := agentrelease.ReleaseName(agent.Name, releaseHash)

	if err := r.ensureAgentRelease(ctx, agent, spec, releaseName, releaseHash); err != nil {
		return agent.Status.LatestRelease, err
	}
	latest := &openchoreov1alpha1.LatestRelease{Name: releaseName, ReleaseHash: releaseHash}
	return latest, r.ensureAgentReleaseBinding(ctx, agent, releaseName, firstEnv)
}

// ensureAgentRelease creates the AgentRelease unless it exists. An existing release
// with the name must hold the same content.
func (r *Reconciler) ensureAgentRelease(ctx context.Context, agent *openchoreov1alpha1.Agent,
	spec *openchoreov1alpha1.AgentReleaseSpec, name, releaseHash string) error {
	existing := &openchoreov1alpha1.AgentRelease{}
	err := r.Get(ctx, types.NamespacedName{Name: name, Namespace: agent.Namespace}, existing)
	if err == nil {
		if agentrelease.ComputeHash(&existing.Spec) != releaseHash {
			return fmt.Errorf("AgentRelease %q exists with other content", name)
		}
		return nil
	}
	if !apierrors.IsNotFound(err) {
		return fmt.Errorf("failed to get AgentRelease %q: %w", name, err)
	}

	release := &openchoreov1alpha1.AgentRelease{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: agent.Namespace},
		Spec:       *spec,
	}
	if err := r.Create(ctx, release); err != nil && !apierrors.IsAlreadyExists(err) {
		return fmt.Errorf("failed to create AgentRelease %q: %w", name, err)
	}
	log.FromContext(ctx).Info("Created AgentRelease", "release", name)
	return nil
}

// ensureAgentReleaseBinding binds the release in the environment. It finds the
// Agent's binding there by owner and environment, creates one when there is none,
// and points it at the release otherwise.
func (r *Reconciler) ensureAgentReleaseBinding(ctx context.Context, agent *openchoreov1alpha1.Agent, releaseName, env string) error {
	bindings := &openchoreov1alpha1.AgentReleaseBindingList{}
	if err := r.List(ctx, bindings, client.InNamespace(agent.Namespace),
		client.MatchingFields{controller.IndexKeyAgentReleaseBindingOwnerEnv: controller.MakeAgentReleaseBindingOwnerEnvKey(
			agent.Spec.Owner.ProjectName, agent.Name, env)}); err != nil {
		return fmt.Errorf("failed to list AgentReleaseBindings: %w", err)
	}

	switch len(bindings.Items) {
	case 0:
		binding := &openchoreov1alpha1.AgentReleaseBinding{
			ObjectMeta: metav1.ObjectMeta{
				Name:      releaseline.ScopedName(agent.Name, "", env),
				Namespace: agent.Namespace,
			},
			Spec: openchoreov1alpha1.AgentReleaseBindingSpec{
				Owner: openchoreov1alpha1.AgentReleaseBindingOwner{
					ProjectName: agent.Spec.Owner.ProjectName,
					AgentName:   agent.Name,
				},
				Environment: env,
				ReleaseName: releaseName,
			},
		}
		if err := r.Create(ctx, binding); err != nil {
			return fmt.Errorf("failed to create AgentReleaseBinding: %w", err)
		}
		log.FromContext(ctx).Info("Created AgentReleaseBinding", "binding", binding.Name, "release", releaseName)
		return nil
	case 1:
		binding := &bindings.Items[0]
		if binding.Spec.ReleaseName == releaseName {
			return nil
		}
		binding.Spec.ReleaseName = releaseName
		if err := r.Update(ctx, binding); err != nil {
			return fmt.Errorf("failed to update AgentReleaseBinding %q: %w", binding.Name, err)
		}
		log.FromContext(ctx).Info("Updated AgentReleaseBinding", "binding", binding.Name, "release", releaseName)
		return nil
	default:
		return fmt.Errorf("found %d AgentReleaseBindings for environment %q", len(bindings.Items), env)
	}
}

// SetupWithManager sets up the controller with the Manager.
func (r *Reconciler) SetupWithManager(mgr ctrl.Manager) error {
	if r.Recorder == nil {
		r.Recorder = mgr.GetEventRecorderFor("agent-controller")
	}
	if r.SkillResolver == nil {
		r.SkillResolver = agentskill.NewRegistryResolver(r.SkillInsecureRegistries)
	}
	if err := r.setupIndexes(context.Background(), mgr); err != nil {
		return fmt.Errorf("failed to setup Agent indexes: %w", err)
	}

	return ctrl.NewControllerManagedBy(mgr).
		For(&openchoreov1alpha1.Agent{}).
		Watches(&openchoreov1alpha1.AgentType{}, handler.EnqueueRequestsFromMapFunc(r.agentsForAgentType)).
		Watches(&openchoreov1alpha1.ClusterAgentType{}, handler.EnqueueRequestsFromMapFunc(r.agentsForClusterAgentType)).
		Watches(&openchoreov1alpha1.Trait{}, handler.EnqueueRequestsFromMapFunc(r.agentsInScope)).
		Watches(&openchoreov1alpha1.ClusterTrait{}, handler.EnqueueRequestsFromMapFunc(r.agentsInScope)).
		Watches(&openchoreov1alpha1.Workflow{}, handler.EnqueueRequestsFromMapFunc(r.agentsInScope)).
		Watches(&openchoreov1alpha1.ClusterWorkflow{}, handler.EnqueueRequestsFromMapFunc(r.agentsInScope)).
		Watches(&openchoreov1alpha1.DeploymentPipeline{}, handler.EnqueueRequestsFromMapFunc(r.agentsInScope)).
		Watches(&openchoreov1alpha1.Resource{}, handler.EnqueueRequestsFromMapFunc(r.agentsForResource)).
		Watches(&openchoreov1alpha1.Project{}, handler.EnqueueRequestsFromMapFunc(r.agentsForProject)).
		Watches(&openchoreov1alpha1.Component{}, handler.EnqueueRequestsFromMapFunc(r.agentWithSameName)).
		Watches(&openchoreov1alpha1.AgentRelease{}, handler.EnqueueRequestsFromMapFunc(r.agentForRelease)).
		Watches(&openchoreov1alpha1.AgentReleaseBinding{}, handler.EnqueueRequestsFromMapFunc(r.agentForBinding)).
		Watches(&openchoreov1alpha1.Workload{}, handler.EnqueueRequestsFromMapFunc(r.agentForWorkload)).
		Named("agent").
		Complete(r)
}
