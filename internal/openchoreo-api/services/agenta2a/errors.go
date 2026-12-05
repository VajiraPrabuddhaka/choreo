// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agenta2a

import (
	"errors"
	"fmt"
)

var (
	ErrAgentReleaseBindingNotFound = errors.New("agent release binding not found")
	ErrEnvironmentNotFound         = errors.New("environment not found")
	// ErrA2AEndpointNotFound means the binding has no A2A endpoint with the address of a
	// Service yet, for example because its release is not rendered.
	ErrA2AEndpointNotFound = errors.New("the agent has no A2A endpoint with a service address")
)

// UpstreamError means the agent could not be reached through the cluster gateway and the
// data plane, or answered with an HTTP error. Message is safe to return to the caller.
type UpstreamError struct {
	Message string
	Err     error
}

func (e *UpstreamError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %v", e.Message, e.Err)
	}
	return e.Message
}

func (e *UpstreamError) Unwrap() error {
	return e.Err
}
