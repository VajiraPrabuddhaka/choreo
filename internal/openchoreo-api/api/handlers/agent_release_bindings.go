// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package handlers

import (
	"context"
	"errors"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/api/gen"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
	agentreleasebindingsvc "github.com/openchoreo/openchoreo/internal/openchoreo-api/services/agentreleasebinding"
	"github.com/openchoreo/openchoreo/internal/server/middleware/audit"
)

// ListAgentReleaseBindings returns a paginated list of agent release bindings within a namespace.
func (h *Handler) ListAgentReleaseBindings(
	ctx context.Context,
	request gen.ListAgentReleaseBindingsRequestObject,
) (gen.ListAgentReleaseBindingsResponseObject, error) {
	h.logger.Debug("ListAgentReleaseBindings called", "namespaceName", request.NamespaceName)

	agentName := ""
	if request.Params.Agent != nil {
		agentName = *request.Params.Agent
	}

	opts := NormalizeListOptions(request.Params.Limit, request.Params.Cursor, request.Params.LabelSelector)

	result, err := h.services.AgentReleaseBindingService.ListAgentReleaseBindings(ctx, request.NamespaceName, agentName, opts)
	if err != nil {
		var validationErr *services.ValidationError
		if errors.As(err, &validationErr) {
			return gen.ListAgentReleaseBindings400JSONResponse{BadRequestJSONResponse: badRequest(validationErr.Msg)}, nil
		}
		h.logger.Error("Failed to list agent release bindings", "error", err)
		return gen.ListAgentReleaseBindings500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	items, err := convertList[openchoreov1alpha1.AgentReleaseBinding, gen.AgentReleaseBinding](result.Items)
	if err != nil {
		h.logger.Error("Failed to convert agent release bindings", "error", err)
		return gen.ListAgentReleaseBindings500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	return gen.ListAgentReleaseBindings200JSONResponse{
		Items:      items,
		Pagination: ToPagination(result),
	}, nil
}

// CreateAgentReleaseBinding creates a new agent release binding within a namespace.
func (h *Handler) CreateAgentReleaseBinding(
	ctx context.Context,
	request gen.CreateAgentReleaseBindingRequestObject,
) (gen.CreateAgentReleaseBindingResponseObject, error) {
	h.logger.Info("CreateAgentReleaseBinding called", "namespaceName", request.NamespaceName)

	if request.Body == nil {
		return gen.CreateAgentReleaseBinding400JSONResponse{BadRequestJSONResponse: badRequest("Request body is required")}, nil
	}

	rbCR, err := convert[gen.AgentReleaseBinding, openchoreov1alpha1.AgentReleaseBinding](*request.Body)
	if err != nil {
		h.logger.Error("Failed to convert create request", "error", err)
		return gen.CreateAgentReleaseBinding400JSONResponse{BadRequestJSONResponse: badRequest("Invalid request body")}, nil
	}

	created, err := h.services.AgentReleaseBindingService.CreateAgentReleaseBinding(ctx, request.NamespaceName, &rbCR)
	if err != nil {
		if errors.Is(err, services.ErrForbidden) {
			return gen.CreateAgentReleaseBinding403JSONResponse{ForbiddenJSONResponse: forbidden()}, nil
		}
		if errors.Is(err, agentreleasebindingsvc.ErrAgentNotFound) {
			return gen.CreateAgentReleaseBinding400JSONResponse{BadRequestJSONResponse: badRequest("Referenced agent not found")}, nil
		}
		if errors.Is(err, agentreleasebindingsvc.ErrAgentReleaseBindingAlreadyExists) {
			return gen.CreateAgentReleaseBinding409JSONResponse{ConflictJSONResponse: conflict("AgentReleaseBinding already exists")}, nil
		}
		if errors.Is(err, agentreleasebindingsvc.ErrEnvironmentAlreadyBound) {
			return gen.CreateAgentReleaseBinding409JSONResponse{ConflictJSONResponse: conflict("Agent already has an AgentReleaseBinding in this environment")}, nil
		}
		var validationErr *services.ValidationError
		if errors.As(err, &validationErr) {
			return gen.CreateAgentReleaseBinding400JSONResponse{BadRequestJSONResponse: badRequest(validationErr.Msg)}, nil
		}
		h.logger.Error("Failed to create agent release binding", "error", err)
		return gen.CreateAgentReleaseBinding500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	audit.SetResource(ctx, &audit.Resource{Namespace: request.NamespaceName, UID: string(created.UID), Name: created.Name})

	genRB, err := convert[openchoreov1alpha1.AgentReleaseBinding, gen.AgentReleaseBinding](*created)
	if err != nil {
		h.logger.Error("Failed to convert created agent release binding", "error", err)
		return gen.CreateAgentReleaseBinding500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	h.logger.Info("AgentReleaseBinding created successfully", "namespaceName", request.NamespaceName, "agentReleaseBinding", created.Name)
	return gen.CreateAgentReleaseBinding201JSONResponse(genRB), nil
}

// GetAgentReleaseBinding returns details of a specific agent release binding.
func (h *Handler) GetAgentReleaseBinding(
	ctx context.Context,
	request gen.GetAgentReleaseBindingRequestObject,
) (gen.GetAgentReleaseBindingResponseObject, error) {
	h.logger.Debug("GetAgentReleaseBinding called", "namespaceName", request.NamespaceName, "agentReleaseBindingName", request.AgentReleaseBindingName)

	rb, err := h.services.AgentReleaseBindingService.GetAgentReleaseBinding(ctx, request.NamespaceName, request.AgentReleaseBindingName)
	if err != nil {
		if errors.Is(err, services.ErrForbidden) {
			return gen.GetAgentReleaseBinding403JSONResponse{ForbiddenJSONResponse: forbidden()}, nil
		}
		if errors.Is(err, agentreleasebindingsvc.ErrAgentReleaseBindingNotFound) {
			return gen.GetAgentReleaseBinding404JSONResponse{NotFoundJSONResponse: notFound("AgentReleaseBinding")}, nil
		}
		h.logger.Error("Failed to get agent release binding", "error", err)
		return gen.GetAgentReleaseBinding500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	genRB, err := convert[openchoreov1alpha1.AgentReleaseBinding, gen.AgentReleaseBinding](*rb)
	if err != nil {
		h.logger.Error("Failed to convert agent release binding", "error", err)
		return gen.GetAgentReleaseBinding500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	return gen.GetAgentReleaseBinding200JSONResponse(genRB), nil
}

// UpdateAgentReleaseBinding replaces an existing agent release binding (full update).
func (h *Handler) UpdateAgentReleaseBinding(
	ctx context.Context,
	request gen.UpdateAgentReleaseBindingRequestObject,
) (gen.UpdateAgentReleaseBindingResponseObject, error) {
	h.logger.Info("UpdateAgentReleaseBinding called", "namespaceName", request.NamespaceName, "agentReleaseBindingName", request.AgentReleaseBindingName)

	if request.Body == nil {
		return gen.UpdateAgentReleaseBinding400JSONResponse{BadRequestJSONResponse: badRequest("Request body is required")}, nil
	}

	rbCR, err := convert[gen.AgentReleaseBinding, openchoreov1alpha1.AgentReleaseBinding](*request.Body)
	if err != nil {
		h.logger.Error("Failed to convert update request", "error", err)
		return gen.UpdateAgentReleaseBinding400JSONResponse{BadRequestJSONResponse: badRequest("Invalid request body")}, nil
	}

	rbCR.Name = request.AgentReleaseBindingName

	updated, err := h.services.AgentReleaseBindingService.UpdateAgentReleaseBinding(ctx, request.NamespaceName, &rbCR)
	if err != nil {
		if errors.Is(err, services.ErrForbidden) {
			return gen.UpdateAgentReleaseBinding403JSONResponse{ForbiddenJSONResponse: forbidden()}, nil
		}
		if errors.Is(err, agentreleasebindingsvc.ErrAgentReleaseBindingNotFound) {
			return gen.UpdateAgentReleaseBinding404JSONResponse{NotFoundJSONResponse: notFound("AgentReleaseBinding")}, nil
		}
		var validationErr *services.ValidationError
		if errors.As(err, &validationErr) {
			return gen.UpdateAgentReleaseBinding400JSONResponse{BadRequestJSONResponse: badRequest(validationErr.Msg)}, nil
		}
		h.logger.Error("Failed to update agent release binding", "error", err)
		return gen.UpdateAgentReleaseBinding500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	audit.SetResource(ctx, &audit.Resource{Namespace: request.NamespaceName, UID: string(updated.UID), Name: updated.Name})

	genRB, err := convert[openchoreov1alpha1.AgentReleaseBinding, gen.AgentReleaseBinding](*updated)
	if err != nil {
		h.logger.Error("Failed to convert updated agent release binding", "error", err)
		return gen.UpdateAgentReleaseBinding500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	h.logger.Info("AgentReleaseBinding updated successfully", "namespaceName", request.NamespaceName, "agentReleaseBinding", updated.Name)
	return gen.UpdateAgentReleaseBinding200JSONResponse(genRB), nil
}

// DeleteAgentReleaseBinding deletes an agent release binding by name.
func (h *Handler) DeleteAgentReleaseBinding(
	ctx context.Context,
	request gen.DeleteAgentReleaseBindingRequestObject,
) (gen.DeleteAgentReleaseBindingResponseObject, error) {
	h.logger.Info("DeleteAgentReleaseBinding called", "namespaceName", request.NamespaceName, "agentReleaseBindingName", request.AgentReleaseBindingName)

	err := h.services.AgentReleaseBindingService.DeleteAgentReleaseBinding(ctx, request.NamespaceName, request.AgentReleaseBindingName)
	if err != nil {
		if errors.Is(err, services.ErrForbidden) {
			return gen.DeleteAgentReleaseBinding403JSONResponse{ForbiddenJSONResponse: forbidden()}, nil
		}
		if errors.Is(err, agentreleasebindingsvc.ErrAgentReleaseBindingNotFound) {
			return gen.DeleteAgentReleaseBinding404JSONResponse{NotFoundJSONResponse: notFound("AgentReleaseBinding")}, nil
		}
		h.logger.Error("Failed to delete agent release binding", "error", err)
		return gen.DeleteAgentReleaseBinding500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	h.logger.Info("AgentReleaseBinding deleted successfully", "namespaceName", request.NamespaceName, "agentReleaseBinding", request.AgentReleaseBindingName)
	return gen.DeleteAgentReleaseBinding204Response{}, nil
}
