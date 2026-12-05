// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agentreleasebinding

import "errors"

var (
	ErrAgentReleaseBindingNotFound      = errors.New("agent release binding not found")
	ErrAgentReleaseBindingAlreadyExists = errors.New("agent release binding already exists")
	ErrAgentNotFound                    = errors.New("referenced agent not found")
	// ErrEnvironmentAlreadyBound means that the agent already has a binding in the
	// environment. An agent has at most one binding per environment, as two would
	// render the same RenderedRelease.
	ErrEnvironmentAlreadyBound = errors.New("agent already has a binding in the environment")
)
