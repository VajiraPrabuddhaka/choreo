// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package handlers

import (
	"context"
	"errors"

	"github.com/openchoreo/openchoreo/internal/openchoreo-api/api/gen"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/models"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
	k8sresourcessvc "github.com/openchoreo/openchoreo/internal/openchoreo-api/services/k8sresources"
)

// GetAgentReleaseBindingK8sResourceTree returns the live Kubernetes resources deployed by the
// RenderedRelease of an agent release binding.
func (h *Handler) GetAgentReleaseBindingK8sResourceTree(
	ctx context.Context,
	request gen.GetAgentReleaseBindingK8sResourceTreeRequestObject,
) (gen.GetAgentReleaseBindingK8sResourceTreeResponseObject, error) {
	h.logger.Debug("GetAgentReleaseBindingK8sResourceTree called",
		"namespace", request.NamespaceName,
		"agentReleaseBinding", request.AgentReleaseBindingName)

	result, err := h.services.K8sResourcesService.GetAgentResourceTree(ctx, request.NamespaceName, request.AgentReleaseBindingName)
	if err != nil {
		switch {
		case errors.Is(err, services.ErrForbidden):
			return gen.GetAgentReleaseBindingK8sResourceTree403JSONResponse{ForbiddenJSONResponse: forbidden()}, nil
		case errors.Is(err, k8sresourcessvc.ErrAgentReleaseBindingNotFound):
			return gen.GetAgentReleaseBindingK8sResourceTree404JSONResponse{NotFoundJSONResponse: notFound("AgentReleaseBinding")}, nil
		case errors.Is(err, k8sresourcessvc.ErrEnvironmentNotFound):
			return gen.GetAgentReleaseBindingK8sResourceTree404JSONResponse{NotFoundJSONResponse: notFound("Environment")}, nil
		}
		h.logger.Error("Failed to get k8s resource tree of agent release binding", "error", err)
		return gen.GetAgentReleaseBindingK8sResourceTree500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	genReleases, err := toGenReleaseResourceTrees(result)
	if err != nil {
		h.logger.Error("Failed to convert resource tree", "error", err)
		return gen.GetAgentReleaseBindingK8sResourceTree500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	return gen.GetAgentReleaseBindingK8sResourceTree200JSONResponse{
		RenderedReleases: genReleases,
	}, nil
}

// GetAgentReleaseBindingK8sResourceEvents returns Kubernetes events for a resource in the
// resource tree of an agent release binding.
func (h *Handler) GetAgentReleaseBindingK8sResourceEvents(
	ctx context.Context,
	request gen.GetAgentReleaseBindingK8sResourceEventsRequestObject,
) (gen.GetAgentReleaseBindingK8sResourceEventsResponseObject, error) {
	h.logger.Debug("GetAgentReleaseBindingK8sResourceEvents called",
		"namespace", request.NamespaceName,
		"agentReleaseBinding", request.AgentReleaseBindingName,
		"kind", request.Params.Kind,
		"name", request.Params.Name)

	group := ""
	if request.Params.Group != nil {
		group = *request.Params.Group
	}

	resp, err := h.services.K8sResourcesService.GetAgentResourceEvents(
		ctx,
		request.NamespaceName,
		request.AgentReleaseBindingName,
		group,
		request.Params.Version,
		request.Params.Kind,
		request.Params.Name,
	)
	if err != nil {
		switch {
		case errors.Is(err, services.ErrForbidden):
			return gen.GetAgentReleaseBindingK8sResourceEvents403JSONResponse{ForbiddenJSONResponse: forbidden()}, nil
		case errors.Is(err, k8sresourcessvc.ErrAgentReleaseBindingNotFound):
			return gen.GetAgentReleaseBindingK8sResourceEvents404JSONResponse{NotFoundJSONResponse: notFound("AgentReleaseBinding")}, nil
		case errors.Is(err, k8sresourcessvc.ErrEnvironmentNotFound):
			return gen.GetAgentReleaseBindingK8sResourceEvents404JSONResponse{NotFoundJSONResponse: notFound("Environment")}, nil
		case errors.Is(err, k8sresourcessvc.ErrResourceNotFound):
			return gen.GetAgentReleaseBindingK8sResourceEvents404JSONResponse{NotFoundJSONResponse: notFound("Resource")}, nil
		}
		// An incomplete tree walk or an ambiguous identity is not a "resource does not
		// exist", so it is a server error, as for a release binding.
		h.logger.Error("Failed to get k8s resource events of agent release binding", "error", err)
		return gen.GetAgentReleaseBindingK8sResourceEvents500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	result, err := convert[models.ResourceEventsResponse, gen.ResourceEventsResponse](*resp)
	if err != nil {
		h.logger.Error("Failed to convert resource events response", "error", err)
		return gen.GetAgentReleaseBindingK8sResourceEvents500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	return gen.GetAgentReleaseBindingK8sResourceEvents200JSONResponse(result), nil
}

// GetAgentReleaseBindingK8sResourceLogs returns logs for a pod in the resource tree of an
// agent release binding.
func (h *Handler) GetAgentReleaseBindingK8sResourceLogs(
	ctx context.Context,
	request gen.GetAgentReleaseBindingK8sResourceLogsRequestObject,
) (gen.GetAgentReleaseBindingK8sResourceLogsResponseObject, error) {
	container := ""
	if request.Params.Container != nil {
		container = *request.Params.Container
	}

	h.logger.Debug("GetAgentReleaseBindingK8sResourceLogs called",
		"namespace", request.NamespaceName,
		"agentReleaseBinding", request.AgentReleaseBindingName,
		"podName", request.Params.PodName,
		"container", container)

	resp, err := h.services.K8sResourcesService.GetAgentResourceLogs(
		ctx,
		request.NamespaceName,
		request.AgentReleaseBindingName,
		request.Params.PodName,
		container,
		request.Params.SinceSeconds,
	)
	if err != nil {
		switch {
		case errors.Is(err, services.ErrForbidden):
			return gen.GetAgentReleaseBindingK8sResourceLogs403JSONResponse{ForbiddenJSONResponse: forbidden()}, nil
		case errors.Is(err, k8sresourcessvc.ErrAgentReleaseBindingNotFound):
			return gen.GetAgentReleaseBindingK8sResourceLogs404JSONResponse{NotFoundJSONResponse: notFound("AgentReleaseBinding")}, nil
		case errors.Is(err, k8sresourcessvc.ErrEnvironmentNotFound):
			return gen.GetAgentReleaseBindingK8sResourceLogs404JSONResponse{NotFoundJSONResponse: notFound("Environment")}, nil
		case errors.Is(err, k8sresourcessvc.ErrResourceNotFound):
			return gen.GetAgentReleaseBindingK8sResourceLogs404JSONResponse{NotFoundJSONResponse: notFound("Resource")}, nil
		case errors.Is(err, k8sresourcessvc.ErrInvalidContainer):
			return gen.GetAgentReleaseBindingK8sResourceLogs400JSONResponse{
				BadRequestJSONResponse: badRequest("Container not found in pod"),
			}, nil
		}
		h.logger.Error("Failed to get k8s resource logs of agent release binding", "error", err)
		return gen.GetAgentReleaseBindingK8sResourceLogs500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	result, err := convert[models.ResourcePodLogsResponse, gen.ResourcePodLogsResponse](*resp)
	if err != nil {
		h.logger.Error("Failed to convert resource pod logs response", "error", err)
		return gen.GetAgentReleaseBindingK8sResourceLogs500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	return gen.GetAgentReleaseBindingK8sResourceLogs200JSONResponse(result), nil
}
