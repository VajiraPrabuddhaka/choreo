// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package workflowrun

import (
	"context"
	"fmt"
	"strings"

	"k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/log"

	openchoreodevv1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/labels"
)

// validateComponentWorkflowResult holds the outcome of component workflow validation.
type validateComponentWorkflowResult struct {
	// shouldReturn indicates the caller should return immediately with the given result.
	shouldReturn bool
	result       ctrl.Result
}

// validateBuildWorkflowRun validates a WorkflowRun that builds a Component or an Agent.
// Its openchoreo.dev/component or openchoreo.dev/agent label says which one, and a run
// cannot have both. A run without these labels and the project label is a standalone
// run.
func (r *Reconciler) validateBuildWorkflowRun(
	ctx context.Context,
	workflowRun *openchoreodevv1alpha1.WorkflowRun,
) validateComponentWorkflowResult {
	if workflowRun.Labels[labels.LabelKeyAgentName] == "" {
		return r.validateComponentWorkflowRun(ctx, workflowRun)
	}
	if workflowRun.Labels[labels.LabelKeyComponentName] != "" {
		setAgentValidationFailedCondition(workflowRun,
			"workflow run cannot have both openchoreo.dev/component and openchoreo.dev/agent labels")
		return validateComponentWorkflowResult{shouldReturn: true, result: ctrl.Result{}}
	}
	return r.validateAgentWorkflowRun(ctx, workflowRun)
}

// validateAgentWorkflowRun validates a WorkflowRun that builds an Agent: the Agent exists
// in the project of the run, its type allows the run's workflow, and the workflow is
// the Agent's spec.workflow. Its last step writes the Workload that the Agent takes its
// workload from.
func (r *Reconciler) validateAgentWorkflowRun(
	ctx context.Context,
	workflowRun *openchoreodevv1alpha1.WorkflowRun,
) validateComponentWorkflowResult {
	projectLabel := workflowRun.Labels[labels.LabelKeyProjectName]
	agentLabel := workflowRun.Labels[labels.LabelKeyAgentName]
	fail := func(msg string) validateComponentWorkflowResult {
		setAgentValidationFailedCondition(workflowRun, msg)
		return validateComponentWorkflowResult{shouldReturn: true, result: ctrl.Result{}}
	}
	if projectLabel == "" {
		return fail("agent workflow run must have both openchoreo.dev/project and openchoreo.dev/agent labels")
	}

	logger := log.FromContext(ctx)
	agent := &openchoreodevv1alpha1.Agent{}
	if err := r.Get(ctx, types.NamespacedName{Name: agentLabel, Namespace: workflowRun.Namespace}, agent); err != nil {
		if errors.IsNotFound(err) {
			return fail(fmt.Sprintf("agent %q not found", agentLabel))
		}
		logger.Error(err, "failed to fetch Agent", "agent", agentLabel)
		return validateComponentWorkflowResult{shouldReturn: true, result: ctrl.Result{Requeue: true}}
	}
	if agent.Spec.Owner.ProjectName != projectLabel {
		return fail(fmt.Sprintf("workflow run project label %q does not match agent %q owner project %q",
			projectLabel, agent.Name, agent.Spec.Owner.ProjectName))
	}

	allowedWorkflows, found, err := r.agentTypeWorkflows(ctx, agent)
	if err != nil {
		logger.Error(err, "failed to resolve the type of the Agent", "agent", agent.Name)
		return validateComponentWorkflowResult{shouldReturn: true, result: ctrl.Result{Requeue: true}}
	}
	if !found {
		return fail(fmt.Sprintf("agent type %q not found for agent %q", agent.Spec.AgentType.Name, agent.Name))
	}

	wfKind := workflowRun.Spec.Workflow.Kind
	wfName := workflowRun.Spec.Workflow.Name
	if len(allowedWorkflows) == 0 {
		return fail(fmt.Sprintf("no workflows are allowed by agent type %q, but workflow run references workflow %s/%s",
			agent.Spec.AgentType.Name, wfKind, wfName))
	}
	allowed := false
	for _, ref := range allowedWorkflows {
		if ref.Kind == wfKind && ref.Name == wfName {
			allowed = true
			break
		}
	}
	if !allowed {
		return fail(fmt.Sprintf("workflow %s/%s is not allowed for agent type %q; allowed: %v",
			wfKind, wfName, agent.Spec.AgentType.Name, formatAllowedWorkflows(allowedWorkflows)))
	}

	wf := agent.Spec.Workflow
	if wf == nil {
		return fail(fmt.Sprintf("agent %q has no spec.workflow, so a workflow run cannot build it", agent.Name))
	}
	if wfKind != wf.Kind || wfName != wf.Name {
		return fail(fmt.Sprintf("workflow run references workflow %s/%s but agent %q is configured with workflow %s/%s",
			wfKind, wfName, agent.Name, wf.Kind, wf.Name))
	}
	return validateComponentWorkflowResult{}
}

// agentTypeWorkflows returns the allowed workflows of the AgentType or ClusterAgentType of
// an Agent. It reports false when the type does not exist.
func (r *Reconciler) agentTypeWorkflows(
	ctx context.Context,
	agent *openchoreodevv1alpha1.Agent,
) ([]openchoreodevv1alpha1.WorkflowRef, bool, error) {
	ref := agent.Spec.AgentType
	if ref.Kind == openchoreodevv1alpha1.AgentTypeRefKindClusterAgentType {
		cat := &openchoreodevv1alpha1.ClusterAgentType{}
		if err := r.Get(ctx, types.NamespacedName{Name: ref.Name}, cat); err != nil {
			if errors.IsNotFound(err) {
				return nil, false, nil
			}
			return nil, false, fmt.Errorf("failed to fetch ClusterAgentType %q: %w", ref.Name, err)
		}
		return cat.Spec.ToAgentTypeSpec().AllowedWorkflows, true, nil
	}
	at := &openchoreodevv1alpha1.AgentType{}
	if err := r.Get(ctx, types.NamespacedName{Name: ref.Name, Namespace: agent.Namespace}, at); err != nil {
		if errors.IsNotFound(err) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("failed to fetch AgentType %q: %w", ref.Name, err)
	}
	return at.Spec.AllowedWorkflows, true, nil
}

// validateComponentWorkflowRun validates that a component-scoped WorkflowRun references
// a workflow that is allowed by the component's ComponentType and matches the component's
// configured workflow. Returns a result indicating whether the caller should return early.
//
// Label rules:
//   - Both project + component labels present → validate workflow against component/componentType
//   - Neither label present → standalone workflow run, skip validation
//   - Only one label present → invalid, fail permanently
func (r *Reconciler) validateComponentWorkflowRun(
	ctx context.Context,
	workflowRun *openchoreodevv1alpha1.WorkflowRun,
) validateComponentWorkflowResult {
	projectLabel := workflowRun.Labels[labels.LabelKeyProjectName]
	componentLabel := workflowRun.Labels[labels.LabelKeyComponentName]

	hasProject := projectLabel != ""
	hasComponent := componentLabel != ""

	// Neither label → standalone workflow run, skip validation
	if !hasProject && !hasComponent {
		return validateComponentWorkflowResult{}
	}

	// Only one label present → invalid
	if hasProject != hasComponent {
		msg := "component workflow run must have both openchoreo.dev/project and openchoreo.dev/component labels"
		setComponentValidationFailedCondition(workflowRun, msg)
		return validateComponentWorkflowResult{shouldReturn: true, result: ctrl.Result{}}
	}

	// Both labels present → validate
	logger := log.FromContext(ctx)

	// Fetch the Component
	comp := &openchoreodevv1alpha1.Component{}
	compKey := types.NamespacedName{Name: componentLabel, Namespace: workflowRun.Namespace}
	if err := r.Get(ctx, compKey, comp); err != nil {
		if errors.IsNotFound(err) {
			msg := fmt.Sprintf("component %q not found", componentLabel)
			setComponentValidationFailedCondition(workflowRun, msg)
			return validateComponentWorkflowResult{shouldReturn: true, result: ctrl.Result{}}
		}
		logger.Error(err, "failed to fetch Component", "component", componentLabel)
		return validateComponentWorkflowResult{shouldReturn: true, result: ctrl.Result{Requeue: true}}
	}

	// Verify the project label matches the Component's owning project
	if comp.Spec.Owner.ProjectName != projectLabel {
		msg := fmt.Sprintf(
			"workflow run project label %q does not match component %q owner project %q",
			projectLabel, comp.Name, comp.Spec.Owner.ProjectName)
		setComponentValidationFailedCondition(workflowRun, msg)
		return validateComponentWorkflowResult{shouldReturn: true, result: ctrl.Result{}}
	}

	// Resolve the ComponentType
	ct, err := r.resolveComponentType(ctx, comp)
	if err != nil {
		logger.Error(err, "failed to resolve ComponentType", "component", comp.Name)
		return validateComponentWorkflowResult{shouldReturn: true, result: ctrl.Result{Requeue: true}}
	}
	if ct == nil {
		// ct is nil when the ComponentType was not found — permanent failure
		msg := fmt.Sprintf("component type %q not found for component %q", comp.Spec.ComponentType.Name, comp.Name)
		setComponentValidationFailedCondition(workflowRun, msg)
		return validateComponentWorkflowResult{shouldReturn: true, result: ctrl.Result{}}
	}

	// Validate workflow against ComponentType's allowedWorkflows
	wfKind := workflowRun.Spec.Workflow.Kind
	wfName := workflowRun.Spec.Workflow.Name

	if len(ct.Spec.AllowedWorkflows) > 0 {
		compositeKey := string(wfKind) + ":" + wfName
		allowed := false
		for _, ref := range ct.Spec.AllowedWorkflows {
			if string(ref.Kind)+":"+ref.Name == compositeKey {
				allowed = true
				break
			}
		}
		if !allowed {
			msg := fmt.Sprintf("workflow %s/%s is not allowed for component type %q; allowed: %v",
				wfKind, wfName, ct.Name, formatAllowedWorkflows(ct.Spec.AllowedWorkflows))
			setComponentValidationFailedCondition(workflowRun, msg)
			return validateComponentWorkflowResult{shouldReturn: true, result: ctrl.Result{}}
		}
	} else {
		msg := fmt.Sprintf("no workflows are allowed by component type %q, but workflow run references workflow %s/%s",
			ct.Name, wfKind, wfName)
		setComponentValidationFailedCondition(workflowRun, msg)
		return validateComponentWorkflowResult{shouldReturn: true, result: ctrl.Result{}}
	}

	// Validate workflow matches component's configured workflow
	if comp.Spec.Workflow != nil {
		compWfKind := comp.Spec.Workflow.Kind
		if wfKind != compWfKind || wfName != comp.Spec.Workflow.Name {
			msg := fmt.Sprintf(
				"workflow run references workflow %s/%s but component %q is configured with workflow %s/%s",
				wfKind, wfName, comp.Name, compWfKind, comp.Spec.Workflow.Name)
			setComponentValidationFailedCondition(workflowRun, msg)
			return validateComponentWorkflowResult{shouldReturn: true, result: ctrl.Result{}}
		}
	}

	return validateComponentWorkflowResult{}
}

// resolveComponentType fetches the ComponentType or ClusterComponentType referenced by the component.
// Returns nil (no error) if the type was not found.
func (r *Reconciler) resolveComponentType(
	ctx context.Context,
	comp *openchoreodevv1alpha1.Component,
) (*openchoreodevv1alpha1.ComponentType, error) {
	ctRef := comp.Spec.ComponentType

	// Parse componentType name: {workloadType}/{componentTypeName}
	parts := strings.SplitN(ctRef.Name, "/", 2)
	if len(parts) != 2 {
		return nil, fmt.Errorf("invalid componentType name format %q, expected {workloadType}/{name}", ctRef.Name)
	}
	ctName := parts[1]

	switch ctRef.Kind {
	case openchoreodevv1alpha1.ComponentTypeRefKindClusterComponentType:
		cct := &openchoreodevv1alpha1.ClusterComponentType{}
		if err := r.Get(ctx, types.NamespacedName{Name: ctName}, cct); err != nil {
			if errors.IsNotFound(err) {
				return nil, nil
			}
			return nil, fmt.Errorf("failed to fetch ClusterComponentType %q: %w", ctName, err)
		}
		// Convert ClusterWorkflowRef to WorkflowRef for uniform handling
		allowedWorkflows := make([]openchoreodevv1alpha1.WorkflowRef, len(cct.Spec.AllowedWorkflows))
		for i, ref := range cct.Spec.AllowedWorkflows {
			allowedWorkflows[i] = openchoreodevv1alpha1.WorkflowRef{
				Kind: openchoreodevv1alpha1.WorkflowRefKind(ref.Kind),
				Name: ref.Name,
			}
		}
		return &openchoreodevv1alpha1.ComponentType{
			ObjectMeta: cct.ObjectMeta,
			Spec: openchoreodevv1alpha1.ComponentTypeSpec{
				WorkloadType:     cct.Spec.WorkloadType,
				AllowedWorkflows: allowedWorkflows,
			},
		}, nil

	default:
		ct := &openchoreodevv1alpha1.ComponentType{}
		if err := r.Get(ctx, types.NamespacedName{Name: ctName, Namespace: comp.Namespace}, ct); err != nil {
			if errors.IsNotFound(err) {
				return nil, nil
			}
			return nil, fmt.Errorf("failed to fetch ComponentType %q: %w", ctName, err)
		}
		return ct, nil
	}
}

// formatAllowedWorkflows returns a human-readable list of allowed workflow references.
func formatAllowedWorkflows(refs []openchoreodevv1alpha1.WorkflowRef) string {
	parts := make([]string, len(refs))
	for i, ref := range refs {
		parts[i] = fmt.Sprintf("%s/%s", ref.Kind, ref.Name)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}
