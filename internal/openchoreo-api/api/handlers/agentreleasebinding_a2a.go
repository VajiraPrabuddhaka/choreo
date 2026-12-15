// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package handlers

import (
	"context"
	"errors"

	"github.com/openchoreo/openchoreo/internal/openchoreo-api/api/gen"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
	agenta2asvc "github.com/openchoreo/openchoreo/internal/openchoreo-api/services/agenta2a"
)

// GetAgentReleaseBindingAgentCard returns the A2A agent card that the agent of a binding serves.
func (h *Handler) GetAgentReleaseBindingAgentCard(
	ctx context.Context,
	request gen.GetAgentReleaseBindingAgentCardRequestObject,
) (gen.GetAgentReleaseBindingAgentCardResponseObject, error) {
	h.logger.Debug("GetAgentReleaseBindingAgentCard called",
		"namespace", request.NamespaceName,
		"agentReleaseBinding", request.AgentReleaseBindingName)

	card, err := h.services.AgentA2AService.GetAgentCard(ctx, request.NamespaceName, request.AgentReleaseBindingName)
	if err != nil {
		switch {
		case errors.Is(err, services.ErrForbidden):
			return gen.GetAgentReleaseBindingAgentCard403JSONResponse{ForbiddenJSONResponse: forbidden()}, nil
		case errors.Is(err, agenta2asvc.ErrAgentReleaseBindingNotFound):
			return gen.GetAgentReleaseBindingAgentCard404JSONResponse{NotFoundJSONResponse: notFound("AgentReleaseBinding")}, nil
		case errors.Is(err, agenta2asvc.ErrA2AEndpointNotFound):
			return gen.GetAgentReleaseBindingAgentCard404JSONResponse{NotFoundJSONResponse: notFound("A2A endpoint")}, nil
		case errors.Is(err, agenta2asvc.ErrEnvironmentNotFound):
			return gen.GetAgentReleaseBindingAgentCard404JSONResponse{NotFoundJSONResponse: notFound("Environment")}, nil
		}
		if upstreamErr, ok := errors.AsType[*agenta2asvc.UpstreamError](err); ok {
			h.logger.Warn("Failed to read the agent card", "error", err)
			return gen.GetAgentReleaseBindingAgentCard502JSONResponse{BadGatewayJSONResponse: badGateway(upstreamErr.Message)}, nil
		}
		h.logger.Error("Failed to get the agent card", "error", err)
		return gen.GetAgentReleaseBindingAgentCard500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	return gen.GetAgentReleaseBindingAgentCard200JSONResponse(card), nil
}

// InvokeAgentReleaseBinding forwards one A2A JSON-RPC request to the agent of a binding and
// returns its JSON-RPC response.
func (h *Handler) InvokeAgentReleaseBinding(
	ctx context.Context,
	request gen.InvokeAgentReleaseBindingRequestObject,
) (gen.InvokeAgentReleaseBindingResponseObject, error) {
	h.logger.Debug("InvokeAgentReleaseBinding called",
		"namespace", request.NamespaceName,
		"agentReleaseBinding", request.AgentReleaseBindingName)

	if request.Body == nil {
		return gen.InvokeAgentReleaseBinding400JSONResponse{BadRequestJSONResponse: badRequest("Request body is required")}, nil
	}

	ctx = agenta2asvc.WithCallerTrace(ctx, request.Params.Traceparent, request.Params.Tracestate)
	resp, err := h.services.AgentA2AService.Invoke(ctx, request.NamespaceName, request.AgentReleaseBindingName, *request.Body)
	if err != nil {
		switch {
		case errors.Is(err, services.ErrForbidden):
			return gen.InvokeAgentReleaseBinding403JSONResponse{ForbiddenJSONResponse: forbidden()}, nil
		case errors.Is(err, agenta2asvc.ErrAgentReleaseBindingNotFound):
			return gen.InvokeAgentReleaseBinding404JSONResponse{NotFoundJSONResponse: notFound("AgentReleaseBinding")}, nil
		case errors.Is(err, agenta2asvc.ErrA2AEndpointNotFound):
			return gen.InvokeAgentReleaseBinding404JSONResponse{NotFoundJSONResponse: notFound("A2A endpoint")}, nil
		case errors.Is(err, agenta2asvc.ErrEnvironmentNotFound):
			return gen.InvokeAgentReleaseBinding404JSONResponse{NotFoundJSONResponse: notFound("Environment")}, nil
		}
		if validationErr, ok := errors.AsType[*services.ValidationError](err); ok {
			return gen.InvokeAgentReleaseBinding400JSONResponse{BadRequestJSONResponse: badRequest(validationErr.Msg)}, nil
		}
		if upstreamErr, ok := errors.AsType[*agenta2asvc.UpstreamError](err); ok {
			h.logger.Warn("Failed to invoke the agent", "error", err)
			return gen.InvokeAgentReleaseBinding502JSONResponse{BadGatewayJSONResponse: badGateway(upstreamErr.Message)}, nil
		}
		h.logger.Error("Failed to invoke the agent", "error", err)
		return gen.InvokeAgentReleaseBinding500JSONResponse{InternalErrorJSONResponse: internalError()}, nil
	}

	return gen.InvokeAgentReleaseBinding200JSONResponse(resp), nil
}
