// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package handlers

import (
	"context"
	"errors"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/api/gen"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
	clusteragenttypesvc "github.com/openchoreo/openchoreo/internal/openchoreo-api/services/clusteragenttype"
)

// ListClusterAgentTypes returns a paginated list of cluster-scoped agent types.
func (h *Handler) ListClusterAgentTypes(
	ctx context.Context,
	request gen.ListClusterAgentTypesRequestObject,
) (gen.ListClusterAgentTypesResponseObject, error) {
	h.logger.Debug("ListClusterAgentTypes called")

	opts := NormalizeListOptions(request.Params.Limit, request.Params.Cursor, request.Params.LabelSelector)

	result, err := h.services.ClusterAgentTypeService.ListClusterAgentTypes(ctx, opts)
	if err != nil {
		var validationErr *services.ValidationError
		if errors.As(err, &validationErr) {
			return gen.ListClusterAgentTypes400JSONResponse{BadRequestJSONResponse: badRequest(validationErr.Msg)}, nil
		}
		h.logger.Error("Failed to list cluster agent types", "error", err)
		return gen.ListClusterAgentTypes500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	items, err := convertList[openchoreov1alpha1.ClusterAgentType, gen.ClusterAgentType](result.Items)
	if err != nil {
		h.logger.Error("Failed to convert cluster agent types", "error", err)
		return gen.ListClusterAgentTypes500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	return gen.ListClusterAgentTypes200JSONResponse{
		Items:      items,
		Pagination: ToPagination(result),
	}, nil
}

// GetClusterAgentType returns details of a specific cluster-scoped agent type.
func (h *Handler) GetClusterAgentType(
	ctx context.Context,
	request gen.GetClusterAgentTypeRequestObject,
) (gen.GetClusterAgentTypeResponseObject, error) {
	h.logger.Debug("GetClusterAgentType called", "clusterAgentTypeName", request.ClusterAgentTypeName)

	cat, err := h.services.ClusterAgentTypeService.GetClusterAgentType(ctx, request.ClusterAgentTypeName)
	if err != nil {
		if errors.Is(err, services.ErrForbidden) {
			return gen.GetClusterAgentType403JSONResponse{ForbiddenJSONResponse: forbidden()}, nil
		}
		if errors.Is(err, clusteragenttypesvc.ErrClusterAgentTypeNotFound) {
			return gen.GetClusterAgentType404JSONResponse{NotFoundJSONResponse: notFound("Cluster agent type")}, nil
		}
		h.logger.Error("Failed to get cluster agent type", "error", err)
		return gen.GetClusterAgentType500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	genCAT, err := convert[openchoreov1alpha1.ClusterAgentType, gen.ClusterAgentType](*cat)
	if err != nil {
		h.logger.Error("Failed to convert cluster agent type", "error", err)
		return gen.GetClusterAgentType500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	return gen.GetClusterAgentType200JSONResponse(genCAT), nil
}
