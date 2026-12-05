// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package handlers

import (
	"context"
	"errors"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/api/gen"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
	agentreleasesvc "github.com/openchoreo/openchoreo/internal/openchoreo-api/services/agentrelease"
)

// ListAgentReleases returns a paginated list of agent releases within a namespace.
func (h *Handler) ListAgentReleases(
	ctx context.Context,
	request gen.ListAgentReleasesRequestObject,
) (gen.ListAgentReleasesResponseObject, error) {
	h.logger.Debug("ListAgentReleases called", "namespaceName", request.NamespaceName)

	agentName := ""
	if request.Params.Agent != nil {
		agentName = *request.Params.Agent
	}

	opts := NormalizeListOptions(request.Params.Limit, request.Params.Cursor, request.Params.LabelSelector)

	result, err := h.services.AgentReleaseService.ListAgentReleases(ctx, request.NamespaceName, agentName, opts)
	if err != nil {
		var validationErr *services.ValidationError
		if errors.As(err, &validationErr) {
			return gen.ListAgentReleases400JSONResponse{BadRequestJSONResponse: badRequest(validationErr.Msg)}, nil
		}
		h.logger.Error("Failed to list agent releases", "error", err)
		return gen.ListAgentReleases500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	items, err := convertList[openchoreov1alpha1.AgentRelease, gen.AgentRelease](result.Items)
	if err != nil {
		h.logger.Error("Failed to convert agent releases", "error", err)
		return gen.ListAgentReleases500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	return gen.ListAgentReleases200JSONResponse{
		Items:      items,
		Pagination: ToPagination(result),
	}, nil
}

// GetAgentRelease returns details of a specific agent release.
func (h *Handler) GetAgentRelease(
	ctx context.Context,
	request gen.GetAgentReleaseRequestObject,
) (gen.GetAgentReleaseResponseObject, error) {
	h.logger.Debug("GetAgentRelease called", "namespaceName", request.NamespaceName, "agentReleaseName", request.AgentReleaseName)

	ar, err := h.services.AgentReleaseService.GetAgentRelease(ctx, request.NamespaceName, request.AgentReleaseName)
	if err != nil {
		if errors.Is(err, services.ErrForbidden) {
			return gen.GetAgentRelease403JSONResponse{ForbiddenJSONResponse: forbidden()}, nil
		}
		if errors.Is(err, agentreleasesvc.ErrAgentReleaseNotFound) {
			return gen.GetAgentRelease404JSONResponse{NotFoundJSONResponse: notFound("AgentRelease")}, nil
		}
		h.logger.Error("Failed to get agent release", "error", err)
		return gen.GetAgentRelease500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	genAR, err := convert[openchoreov1alpha1.AgentRelease, gen.AgentRelease](*ar)
	if err != nil {
		h.logger.Error("Failed to convert agent release", "error", err)
		return gen.GetAgentRelease500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	return gen.GetAgentRelease200JSONResponse(genAR), nil
}
