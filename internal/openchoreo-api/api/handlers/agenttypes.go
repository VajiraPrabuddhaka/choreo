// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package handlers

import (
	"context"
	"errors"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/api/gen"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
	agenttypesvc "github.com/openchoreo/openchoreo/internal/openchoreo-api/services/agenttype"
)

// ListAgentTypes returns a paginated list of agent types within a namespace.
func (h *Handler) ListAgentTypes(
	ctx context.Context,
	request gen.ListAgentTypesRequestObject,
) (gen.ListAgentTypesResponseObject, error) {
	h.logger.Debug("ListAgentTypes called", "namespaceName", request.NamespaceName)

	opts := NormalizeListOptions(request.Params.Limit, request.Params.Cursor, request.Params.LabelSelector)

	result, err := h.services.AgentTypeService.ListAgentTypes(ctx, request.NamespaceName, opts)
	if err != nil {
		var validationErr *services.ValidationError
		if errors.As(err, &validationErr) {
			return gen.ListAgentTypes400JSONResponse{BadRequestJSONResponse: badRequest(validationErr.Msg)}, nil
		}
		h.logger.Error("Failed to list agent types", "error", err)
		return gen.ListAgentTypes500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	items, err := convertList[openchoreov1alpha1.AgentType, gen.AgentType](result.Items)
	if err != nil {
		h.logger.Error("Failed to convert agent types", "error", err)
		return gen.ListAgentTypes500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	return gen.ListAgentTypes200JSONResponse{
		Items:      items,
		Pagination: ToPagination(result),
	}, nil
}

// GetAgentType returns details of a specific agent type.
func (h *Handler) GetAgentType(
	ctx context.Context,
	request gen.GetAgentTypeRequestObject,
) (gen.GetAgentTypeResponseObject, error) {
	h.logger.Debug("GetAgentType called", "namespaceName", request.NamespaceName, "agentTypeName", request.AgentTypeName)

	at, err := h.services.AgentTypeService.GetAgentType(ctx, request.NamespaceName, request.AgentTypeName)
	if err != nil {
		if errors.Is(err, services.ErrForbidden) {
			return gen.GetAgentType403JSONResponse{ForbiddenJSONResponse: forbidden()}, nil
		}
		if errors.Is(err, agenttypesvc.ErrAgentTypeNotFound) {
			return gen.GetAgentType404JSONResponse{NotFoundJSONResponse: notFound("Agent type")}, nil
		}
		h.logger.Error("Failed to get agent type", "error", err)
		return gen.GetAgentType500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	genAT, err := convert[openchoreov1alpha1.AgentType, gen.AgentType](*at)
	if err != nil {
		h.logger.Error("Failed to convert agent type", "error", err)
		return gen.GetAgentType500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	return gen.GetAgentType200JSONResponse(genAT), nil
}
