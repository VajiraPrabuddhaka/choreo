// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agentreleasebinding

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/controller"
	"github.com/openchoreo/openchoreo/internal/controller/releasebinding"
	"github.com/openchoreo/openchoreo/internal/controller/renderedrelease"
	"github.com/openchoreo/openchoreo/internal/pipeline/component/renderer"
)

// renderedEntry is a data plane object that one resource template of the type rendered.
type renderedEntry struct {
	manifestID string
	object     map[string]any
}

// renderedState is what a reconcile rendered: the objects by the id of the template
// that rendered them, and the context they were rendered with.
type renderedState struct {
	byTemplate map[string]renderedEntry
	context    map[string]any
}

// indexByTemplate maps the id of each template that rendered exactly one data plane
// object to that object and its ID in the RenderedRelease. An entry with forEach
// renders several objects, which applied.<id> cannot name, so it is left out.
func indexByTemplate(resources []renderer.RenderedResource) map[string]renderedEntry {
	out := map[string]renderedEntry{}
	count := map[string]int{}
	for i, rr := range resources {
		if rr.TemplateID == "" {
			continue
		}
		count[rr.TemplateID]++
		out[rr.TemplateID] = renderedEntry{manifestID: releasebinding.ResourceID(rr.Resource, i), object: rr.Resource}
	}
	for id, n := range count {
		if n > 1 {
			delete(out, id)
		}
	}
	return out
}

// appliedObject returns the object as readyWhen reads it: the object as it was
// rendered, with the status and the metadata.generation that the data plane reports.
// Every number is a double, as in the rest of the context.
func appliedObject(rendered map[string]any, status *openchoreov1alpha1.RenderedManifestStatus) map[string]any {
	obj := map[string]any{}
	if b, err := json.Marshal(rendered); err == nil {
		_ = json.Unmarshal(b, &obj)
	}
	if status == nil {
		return obj
	}
	if status.Status != nil && len(status.Status.Raw) > 0 {
		var s map[string]any
		if err := json.Unmarshal(status.Status.Raw, &s); err == nil && s != nil {
			obj["status"] = s
		}
	}
	if status.Generation > 0 {
		md, _ := obj["metadata"].(map[string]any)
		if md == nil {
			md = map[string]any{}
			obj["metadata"] = md
		}
		md["generation"] = float64(status.Generation)
	}
	return obj
}

// setResourcesReady sets ResourcesReady from the applied objects. A resource with
// readyWhen is ready when its expression is true. The other resources are judged by
// the health that OpenChoreo infers for their kind: for a deployment type, by the
// Deployment and the resources that support it, which includes a Deployment that also
// has readyWhen.
func (r *Reconciler) setResourcesReady(ctx context.Context, binding *openchoreov1alpha1.AgentReleaseBinding,
	release *openchoreov1alpha1.AgentRelease, rr *openchoreov1alpha1.RenderedRelease, rendered renderedState) {
	if applyCond := renderedrelease.ApplyFailedCondition(rr); applyCond != nil {
		controller.MarkFalseCondition(binding, ConditionResourcesReady, ReasonResourceApplyFailed, applyCond.Message)
		return
	}
	if len(rr.Status.Resources) == 0 {
		controller.MarkFalseCondition(binding, ConditionResourcesReady, ReasonResourcesProgressing,
			fmt.Sprintf("RenderedRelease %q has no resources yet", rr.Name))
		return
	}

	statusByID := make(map[string]*openchoreov1alpha1.RenderedManifestStatus, len(rr.Status.Resources))
	for i := range rr.Status.Resources {
		statusByID[rr.Status.Resources[i].ID] = &rr.Status.Resources[i]
	}

	readyWhen := release.Spec.AgentType.Spec.ReadyWhenByID()
	applied := make(map[string]any, len(rendered.byTemplate))
	judgedByReadyWhen := map[string]bool{}
	for id, entry := range rendered.byTemplate {
		applied[id] = appliedObject(entry.object, statusByID[entry.manifestID])
		if readyWhen[id] != "" {
			judgedByReadyWhen[entry.manifestID] = true
		}
	}

	ids := make([]string, 0, len(readyWhen))
	for id := range readyWhen {
		if _, ok := rendered.byTemplate[id]; ok {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	for _, id := range ids {
		ready, err := r.Pipeline.EvaluateReadyWhen(ctx, rendered.context, applied, readyWhen[id])
		if err != nil {
			controller.MarkFalseCondition(binding, ConditionResourcesReady, ReasonReadyWhenNotMet,
				fmt.Sprintf("readyWhen of resource %q cannot be evaluated yet: %v", id, err))
			return
		}
		if !ready {
			controller.MarkFalseCondition(binding, ConditionResourcesReady, ReasonReadyWhenNotMet,
				fmt.Sprintf("readyWhen of resource %q is false", id))
			return
		}
	}

	workloadType := release.Spec.AgentType.Spec.WorkloadType
	others := make([]openchoreov1alpha1.RenderedManifestStatus, 0, len(rr.Status.Resources))
	for i := range rr.Status.Resources {
		st := rr.Status.Resources[i]
		if workloadType != openchoreov1alpha1.AgentWorkloadTypeDeployment && judgedByReadyWhen[st.ID] {
			continue
		}
		others = append(others, st)
	}
	ready, reason, message := releasebinding.EvaluateResourcesStatus(others, workloadType)
	if len(ids) > 0 {
		message = fmt.Sprintf("%s; readyWhen is true for %v", message, ids)
	}
	if ready {
		controller.MarkTrueCondition(binding, ConditionResourcesReady, controller.ConditionReason(reason), message)
		return
	}
	controller.MarkFalseCondition(binding, ConditionResourcesReady, controller.ConditionReason(reason), message)
}
