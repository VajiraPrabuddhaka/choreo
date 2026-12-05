// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package handlers

import (
	"context"
	"errors"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/api/gen"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
	agentsvc "github.com/openchoreo/openchoreo/internal/openchoreo-api/services/agent"
	projectsvc "github.com/openchoreo/openchoreo/internal/openchoreo-api/services/project"
	"github.com/openchoreo/openchoreo/internal/server/middleware/audit"
)

// ListAgents returns a paginated list of agents within a namespace.
func (h *Handler) ListAgents(
	ctx context.Context,
	request gen.ListAgentsRequestObject,
) (gen.ListAgentsResponseObject, error) {
	h.logger.Debug("ListAgents called", "namespaceName", request.NamespaceName)

	projectName := ""
	if request.Params.Project != nil {
		projectName = *request.Params.Project
	}

	opts := NormalizeListOptions(request.Params.Limit, request.Params.Cursor, request.Params.LabelSelector)

	result, err := h.services.AgentService.ListAgents(ctx, request.NamespaceName, projectName, opts)
	if err != nil {
		if errors.Is(err, projectsvc.ErrProjectNotFound) {
			return gen.ListAgents404JSONResponse{NotFoundJSONResponse: notFound("Project")}, nil
		}
		var validationErr *services.ValidationError
		if errors.As(err, &validationErr) {
			return gen.ListAgents400JSONResponse{BadRequestJSONResponse: badRequest(validationErr.Msg)}, nil
		}
		h.logger.Error("Failed to list agents", "error", err)
		return gen.ListAgents500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	items, err := convertList[openchoreov1alpha1.Agent, gen.Agent](result.Items)
	if err != nil {
		h.logger.Error("Failed to convert agents", "error", err)
		return gen.ListAgents500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	return gen.ListAgents200JSONResponse{
		Items:      items,
		Pagination: ToPagination(result),
	}, nil
}

// CreateAgent creates a new agent within a namespace.
func (h *Handler) CreateAgent(
	ctx context.Context,
	request gen.CreateAgentRequestObject,
) (gen.CreateAgentResponseObject, error) {
	h.logger.Info("CreateAgent called", "namespaceName", request.NamespaceName)

	if request.Body == nil {
		return gen.CreateAgent400JSONResponse{BadRequestJSONResponse: badRequest("Request body is required")}, nil
	}

	agentCR, err := convert[gen.Agent, openchoreov1alpha1.Agent](*request.Body)
	if err != nil {
		h.logger.Error("Failed to convert create request", "error", err)
		return gen.CreateAgent400JSONResponse{BadRequestJSONResponse: badRequest("Invalid request body")}, nil
	}

	created, err := h.services.AgentService.CreateAgent(ctx, request.NamespaceName, &agentCR)
	if err != nil {
		if errors.Is(err, services.ErrForbidden) {
			return gen.CreateAgent403JSONResponse{ForbiddenJSONResponse: forbidden()}, nil
		}
		if errors.Is(err, projectsvc.ErrProjectNotFound) {
			return gen.CreateAgent400JSONResponse{BadRequestJSONResponse: badRequest("Referenced project not found")}, nil
		}
		if errors.Is(err, agentsvc.ErrAgentAlreadyExists) {
			return gen.CreateAgent409JSONResponse{ConflictJSONResponse: conflict("Agent already exists")}, nil
		}
		var validationErr *services.ValidationError
		if errors.As(err, &validationErr) {
			return gen.CreateAgent400JSONResponse{BadRequestJSONResponse: badRequest(validationErr.Msg)}, nil
		}
		h.logger.Error("Failed to create agent", "error", err)
		return gen.CreateAgent500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	audit.SetResource(ctx, &audit.Resource{Namespace: request.NamespaceName, UID: string(created.UID), Name: created.Name})

	genAgent, err := convert[openchoreov1alpha1.Agent, gen.Agent](*created)
	if err != nil {
		h.logger.Error("Failed to convert created agent", "error", err)
		return gen.CreateAgent500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	h.logger.Info("Agent created successfully", "namespaceName", request.NamespaceName, "agent", created.Name)
	return gen.CreateAgent201JSONResponse(genAgent), nil
}

// GetAgent returns details of a specific agent.
func (h *Handler) GetAgent(
	ctx context.Context,
	request gen.GetAgentRequestObject,
) (gen.GetAgentResponseObject, error) {
	h.logger.Debug("GetAgent called", "namespaceName", request.NamespaceName, "agentName", request.AgentName)

	agent, err := h.services.AgentService.GetAgent(ctx, request.NamespaceName, request.AgentName)
	if err != nil {
		if errors.Is(err, services.ErrForbidden) {
			return gen.GetAgent403JSONResponse{ForbiddenJSONResponse: forbidden()}, nil
		}
		if errors.Is(err, agentsvc.ErrAgentNotFound) {
			return gen.GetAgent404JSONResponse{NotFoundJSONResponse: notFound("Agent")}, nil
		}
		h.logger.Error("Failed to get agent", "error", err)
		return gen.GetAgent500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	genAgent, err := convert[openchoreov1alpha1.Agent, gen.Agent](*agent)
	if err != nil {
		h.logger.Error("Failed to convert agent", "error", err)
		return gen.GetAgent500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	return gen.GetAgent200JSONResponse(genAgent), nil
}

// UpdateAgent replaces an existing agent (full update).
func (h *Handler) UpdateAgent(
	ctx context.Context,
	request gen.UpdateAgentRequestObject,
) (gen.UpdateAgentResponseObject, error) {
	h.logger.Info("UpdateAgent called", "namespaceName", request.NamespaceName, "agentName", request.AgentName)

	if request.Body == nil {
		return gen.UpdateAgent400JSONResponse{BadRequestJSONResponse: badRequest("Request body is required")}, nil
	}

	agentCR, err := convert[gen.Agent, openchoreov1alpha1.Agent](*request.Body)
	if err != nil {
		h.logger.Error("Failed to convert update request", "error", err)
		return gen.UpdateAgent400JSONResponse{BadRequestJSONResponse: badRequest("Invalid request body")}, nil
	}

	agentCR.Name = request.AgentName

	updated, err := h.services.AgentService.UpdateAgent(ctx, request.NamespaceName, &agentCR)
	if err != nil {
		if errors.Is(err, services.ErrForbidden) {
			return gen.UpdateAgent403JSONResponse{ForbiddenJSONResponse: forbidden()}, nil
		}
		if errors.Is(err, agentsvc.ErrAgentNotFound) {
			return gen.UpdateAgent404JSONResponse{NotFoundJSONResponse: notFound("Agent")}, nil
		}
		var validationErr *services.ValidationError
		if errors.As(err, &validationErr) {
			return gen.UpdateAgent400JSONResponse{BadRequestJSONResponse: badRequest(validationErr.Msg)}, nil
		}
		h.logger.Error("Failed to update agent", "error", err)
		return gen.UpdateAgent500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	audit.SetResource(ctx, &audit.Resource{Namespace: request.NamespaceName, UID: string(updated.UID), Name: updated.Name})

	genAgent, err := convert[openchoreov1alpha1.Agent, gen.Agent](*updated)
	if err != nil {
		h.logger.Error("Failed to convert updated agent", "error", err)
		return gen.UpdateAgent500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	h.logger.Info("Agent updated successfully", "namespaceName", request.NamespaceName, "agent", updated.Name)
	return gen.UpdateAgent200JSONResponse(genAgent), nil
}

// DeleteAgent deletes an agent by name.
func (h *Handler) DeleteAgent(
	ctx context.Context,
	request gen.DeleteAgentRequestObject,
) (gen.DeleteAgentResponseObject, error) {
	h.logger.Info("DeleteAgent called", "namespaceName", request.NamespaceName, "agentName", request.AgentName)

	err := h.services.AgentService.DeleteAgent(ctx, request.NamespaceName, request.AgentName)
	if err != nil {
		if errors.Is(err, services.ErrForbidden) {
			return gen.DeleteAgent403JSONResponse{ForbiddenJSONResponse: forbidden()}, nil
		}
		if errors.Is(err, agentsvc.ErrAgentNotFound) {
			return gen.DeleteAgent404JSONResponse{NotFoundJSONResponse: notFound("Agent")}, nil
		}
		h.logger.Error("Failed to delete agent", "error", err)
		return gen.DeleteAgent500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	h.logger.Info("Agent deleted successfully", "namespaceName", request.NamespaceName, "agent", request.AgentName)
	return gen.DeleteAgent204Response{}, nil
}
