// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package handlers

import (
	"context"
	"errors"
	"net/http"

	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/selection"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	ocLabels "github.com/openchoreo/openchoreo/internal/labels"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/api/gen"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
	agentsvc "github.com/openchoreo/openchoreo/internal/openchoreo-api/services/agent"
	workflowrunsvc "github.com/openchoreo/openchoreo/internal/openchoreo-api/services/workflowrun"
	"github.com/openchoreo/openchoreo/internal/server/middleware/audit"
)

// ListAgentWorkflowRuns returns the workflow runs that build an agent. The agent is read
// first, so the caller needs agent:view, and then each run is filtered by workflowrun:view
// as on the namespace-wide list.
func (h *Handler) ListAgentWorkflowRuns(
	ctx context.Context,
	request gen.ListAgentWorkflowRunsRequestObject,
) (gen.ListAgentWorkflowRunsResponseObject, error) {
	h.logger.Debug("ListAgentWorkflowRuns called", "namespaceName", request.NamespaceName, "agentName", request.AgentName)

	agent, err := h.services.AgentService.GetAgent(ctx, request.NamespaceName, request.AgentName)
	if err != nil {
		switch {
		case errors.Is(err, services.ErrForbidden):
			return gen.ListAgentWorkflowRuns403JSONResponse{ForbiddenJSONResponse: forbidden()}, nil
		case errors.Is(err, agentsvc.ErrAgentNotFound):
			return gen.ListAgentWorkflowRuns404JSONResponse{NotFoundJSONResponse: notFound("Agent")}, nil
		}
		h.logger.Error("Failed to get agent", "error", err)
		return gen.ListAgentWorkflowRuns500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	opts := NormalizeListOptions(request.Params.Limit, request.Params.Cursor, request.Params.LabelSelector)
	selector, err := agentBuildSelector(opts.LabelSelector, agent)
	if err != nil {
		return gen.ListAgentWorkflowRuns400JSONResponse{BadRequestJSONResponse: badRequest("invalid label selector: " + err.Error())}, nil
	}
	opts.LabelSelector = selector

	result, err := h.services.WorkflowRunService.ListWorkflowRuns(ctx, request.NamespaceName, "", "", "", opts)
	if err != nil {
		if validationErr, ok := errors.AsType[*services.ValidationError](err); ok {
			return gen.ListAgentWorkflowRuns400JSONResponse{BadRequestJSONResponse: badRequest(validationErr.Msg)}, nil
		}
		h.logger.Error("Failed to list agent workflow runs", "error", err)
		return gen.ListAgentWorkflowRuns500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	items, err := convertList[openchoreov1alpha1.WorkflowRun, gen.WorkflowRun](result.Items)
	if err != nil {
		h.logger.Error("Failed to convert workflow runs", "error", err)
		return gen.ListAgentWorkflowRuns500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	return gen.ListAgentWorkflowRuns200JSONResponse(gen.WorkflowRunList{
		Items:      items,
		Pagination: ToPagination(result),
	}), nil
}

// agentBuildSelector narrows a caller's label selector to the build runs of an agent: the
// runs labeled with the agent and its project, as the WorkflowRun controller requires of
// them. The API server matches the labels in the list call, so a page is not filtered
// down after it is read.
func agentBuildSelector(callerSelector string, agent *openchoreov1alpha1.Agent) (string, error) {
	selector, err := labels.Parse(callerSelector)
	if err != nil {
		return "", err
	}
	for _, label := range []struct{ key, value string }{
		{ocLabels.LabelKeyAgentName, agent.Name},
		{ocLabels.LabelKeyProjectName, agent.Spec.Owner.ProjectName},
	} {
		req, err := labels.NewRequirement(label.key, selection.Equals, []string{label.value})
		if err != nil {
			return "", err
		}
		selector = selector.Add(*req)
	}
	return selector.String(), nil
}

// CreateAgentWorkflowRun starts a build of an agent with its spec.workflow.
func (h *Handler) CreateAgentWorkflowRun(
	ctx context.Context,
	request gen.CreateAgentWorkflowRunRequestObject,
) (gen.CreateAgentWorkflowRunResponseObject, error) {
	h.logger.Info("CreateAgentWorkflowRun called", "namespaceName", request.NamespaceName, "agentName", request.AgentName)

	wfRun, err := h.services.WorkflowRunService.TriggerAgentWorkflow(ctx, request.NamespaceName, request.AgentName)
	if err != nil {
		switch {
		case errors.Is(err, services.ErrForbidden):
			return gen.CreateAgentWorkflowRun403JSONResponse{ForbiddenJSONResponse: forbidden()}, nil
		case errors.Is(err, agentsvc.ErrAgentNotFound):
			return gen.CreateAgentWorkflowRun404JSONResponse{NotFoundJSONResponse: notFound("Agent")}, nil
		case errors.Is(err, workflowrunsvc.ErrWorkflowNotFound):
			return gen.CreateAgentWorkflowRun404JSONResponse{NotFoundJSONResponse: notFound("Workflow")}, nil
		}
		if validationErr, ok := errors.AsType[*services.ValidationError](err); ok {
			if validationErr.StatusCode == http.StatusUnprocessableEntity {
				return gen.CreateAgentWorkflowRun422JSONResponse{UnprocessableContentJSONResponse: unprocessableContent(validationErr.Msg)}, nil
			}
			return gen.CreateAgentWorkflowRun400JSONResponse{BadRequestJSONResponse: badRequest(validationErr.Msg)}, nil
		}
		h.logger.Error("Failed to trigger agent workflow run", "error", err)
		return gen.CreateAgentWorkflowRun500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	audit.SetResource(ctx, &audit.Resource{Namespace: request.NamespaceName, UID: string(wfRun.UID), Name: wfRun.Name})

	genWfRun, err := convert[openchoreov1alpha1.WorkflowRun, gen.WorkflowRun](*wfRun)
	if err != nil {
		h.logger.Error("Failed to convert workflow run", "error", err)
		return gen.CreateAgentWorkflowRun500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	h.logger.Info("Agent workflow run created successfully", "namespaceName", request.NamespaceName, "workflowRun", wfRun.Name)
	return gen.CreateAgentWorkflowRun201JSONResponse(genWfRun), nil
}
