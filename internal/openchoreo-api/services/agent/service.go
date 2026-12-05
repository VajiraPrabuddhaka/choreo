// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"fmt"
	"log/slog"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
	"github.com/openchoreo/openchoreo/internal/labels"
	"github.com/openchoreo/openchoreo/internal/openchoreo-api/services"
	projectsvc "github.com/openchoreo/openchoreo/internal/openchoreo-api/services/project"
)

var agentTypeMeta = metav1.TypeMeta{
	APIVersion: openchoreov1alpha1.GroupVersion.String(),
	Kind:       "Agent",
}

// agentService handles agent business logic without authorization checks.
// Other services within this layer should use this directly to avoid double authz.
type agentService struct {
	k8sClient      client.Client
	projectService projectsvc.Service
	logger         *slog.Logger
}

var _ Service = (*agentService)(nil)

// NewService creates a new agent service without authorization.
// It internally creates an unwrapped project service for project validation,
// avoiding double authz when used within the authz-wrapped agent service.
func NewService(k8sClient client.Client, logger *slog.Logger) Service {
	return &agentService{
		k8sClient:      k8sClient,
		projectService: projectsvc.NewService(k8sClient, logger.With("component", "project-service-internal")),
		logger:         logger,
	}
}

func (s *agentService) CreateAgent(ctx context.Context, namespaceName string, agent *openchoreov1alpha1.Agent) (*openchoreov1alpha1.Agent, error) {
	if agent == nil {
		return nil, fmt.Errorf("agent cannot be nil")
	}

	s.logger.Debug("Creating agent", "namespace", namespaceName, "agent", agent.Name)

	// Checked here, as the lookups below would fail on an empty name with an
	// error that is not a validation error.
	if agent.Name == "" {
		return nil, &services.ValidationError{Msg: "metadata.name is required"}
	}
	if agent.Spec.Owner.ProjectName == "" {
		return nil, &services.ValidationError{Msg: "spec.owner.projectName is required"}
	}

	// Validate that the referenced project exists
	if _, err := s.projectService.GetProject(ctx, namespaceName, agent.Spec.Owner.ProjectName); err != nil {
		return nil, err
	}

	exists, err := s.agentExists(ctx, namespaceName, agent.Name)
	if err != nil {
		s.logger.Error("Failed to check agent existence", "error", err)
		return nil, fmt.Errorf("failed to check agent existence: %w", err)
	}
	if exists {
		s.logger.Warn("Agent already exists", "namespace", namespaceName, "agent", agent.Name)
		return nil, ErrAgentAlreadyExists
	}

	// Set defaults
	agent.Status = openchoreov1alpha1.AgentStatus{}
	agent.Namespace = namespaceName
	if agent.Labels == nil {
		agent.Labels = make(map[string]string)
	}
	agent.Labels[labels.LabelKeyProjectName] = agent.Spec.Owner.ProjectName

	if err := s.k8sClient.Create(ctx, agent); err != nil {
		if apierrors.IsAlreadyExists(err) {
			s.logger.Warn("Agent already exists", "namespace", namespaceName, "agent", agent.Name)
			return nil, ErrAgentAlreadyExists
		}
		if apierrors.IsInvalid(err) {
			return nil, &services.ValidationError{Msg: services.ExtractValidationMessage(err)}
		}
		s.logger.Error("Failed to create agent CR", "error", err)
		return nil, fmt.Errorf("failed to create agent: %w", err)
	}

	s.logger.Debug("Agent created successfully", "namespace", namespaceName, "agent", agent.Name)
	agent.TypeMeta = agentTypeMeta
	return agent, nil
}

func (s *agentService) UpdateAgent(ctx context.Context, namespaceName string, agent *openchoreov1alpha1.Agent) (*openchoreov1alpha1.Agent, error) {
	if agent == nil {
		return nil, fmt.Errorf("agent cannot be nil")
	}

	s.logger.Debug("Updating agent", "namespace", namespaceName, "agent", agent.Name)

	existing := &openchoreov1alpha1.Agent{}
	if err := s.k8sClient.Get(ctx, client.ObjectKey{Name: agent.Name, Namespace: namespaceName}, existing); err != nil {
		if client.IgnoreNotFound(err) == nil {
			s.logger.Warn("Agent not found", "namespace", namespaceName, "agent", agent.Name)
			return nil, ErrAgentNotFound
		}
		s.logger.Error("Failed to get agent", "error", err)
		return nil, fmt.Errorf("failed to get agent: %w", err)
	}

	// Prevent project reassignment: spec.owner is immutable per CRD CEL, but
	// check explicitly so we return a friendly validation error instead of a
	// server-side admission rejection. spec.agentType is left to CEL, which
	// compares it after the API server defaults its kind.
	if agent.Spec.Owner.ProjectName != existing.Spec.Owner.ProjectName {
		return nil, &services.ValidationError{Msg: "spec.owner.projectName is immutable"}
	}

	// Only apply user-mutable fields to the existing object, preserving server-managed fields
	existing.Spec = agent.Spec
	existing.Labels = agent.Labels
	existing.Annotations = agent.Annotations

	// Preserve special labels
	if existing.Labels == nil {
		existing.Labels = make(map[string]string)
	}
	existing.Labels[labels.LabelKeyProjectName] = existing.Spec.Owner.ProjectName

	if err := s.k8sClient.Update(ctx, existing); err != nil {
		if apierrors.IsInvalid(err) {
			return nil, &services.ValidationError{Msg: services.ExtractValidationMessage(err)}
		}
		s.logger.Error("Failed to update agent CR", "error", err)
		return nil, fmt.Errorf("failed to update agent: %w", err)
	}

	s.logger.Debug("Agent updated successfully", "namespace", namespaceName, "agent", agent.Name)
	existing.TypeMeta = agentTypeMeta
	return existing, nil
}

func (s *agentService) ListAgents(ctx context.Context, namespaceName, projectName string, opts services.ListOptions) (*services.ListResult[openchoreov1alpha1.Agent], error) {
	s.logger.Debug("Listing agents", "namespace", namespaceName, "project", projectName, "limit", opts.Limit, "cursor", opts.Cursor)

	// Validate that the referenced project exists when filtering by project
	if projectName != "" {
		if _, err := s.projectService.GetProject(ctx, namespaceName, projectName); err != nil {
			return nil, err
		}
	}

	// Filter on spec.owner rather than the project label, which an Agent applied
	// with kubectl does not carry. PreFilteredList handles over-fetching and
	// cursor tracking so pagination remains correct.
	var filters []services.ItemFilter[openchoreov1alpha1.Agent]
	if projectName != "" {
		filters = append(filters, func(a openchoreov1alpha1.Agent) bool {
			return a.Spec.Owner.ProjectName == projectName
		})
	}

	return services.PreFilteredList(s.listAgentsResource(namespaceName), filters...)(ctx, opts)
}

// listAgentsResource returns a ListResource that fetches agents from K8s for the given namespace.
func (s *agentService) listAgentsResource(namespaceName string) services.ListResource[openchoreov1alpha1.Agent] {
	return func(ctx context.Context, opts services.ListOptions) (*services.ListResult[openchoreov1alpha1.Agent], error) {
		commonOpts, err := services.BuildListOptions(opts)
		if err != nil {
			return nil, err
		}
		listOpts := append([]client.ListOption{client.InNamespace(namespaceName)}, commonOpts...)

		var agentList openchoreov1alpha1.AgentList
		if err := s.k8sClient.List(ctx, &agentList, listOpts...); err != nil {
			s.logger.Error("Failed to list agents", "error", err)
			return nil, fmt.Errorf("failed to list agents: %w", err)
		}

		for i := range agentList.Items {
			agentList.Items[i].TypeMeta = agentTypeMeta
		}

		result := &services.ListResult[openchoreov1alpha1.Agent]{
			Items:      agentList.Items,
			NextCursor: agentList.Continue,
		}
		if agentList.RemainingItemCount != nil {
			remaining := *agentList.RemainingItemCount
			result.RemainingCount = &remaining
		}

		return result, nil
	}
}

func (s *agentService) GetAgent(ctx context.Context, namespaceName, agentName string) (*openchoreov1alpha1.Agent, error) {
	s.logger.Debug("Getting agent", "namespace", namespaceName, "agent", agentName)

	agent := &openchoreov1alpha1.Agent{}
	key := client.ObjectKey{
		Name:      agentName,
		Namespace: namespaceName,
	}

	if err := s.k8sClient.Get(ctx, key, agent); err != nil {
		if client.IgnoreNotFound(err) == nil {
			s.logger.Warn("Agent not found", "namespace", namespaceName, "agent", agentName)
			return nil, ErrAgentNotFound
		}
		s.logger.Error("Failed to get agent", "error", err)
		return nil, fmt.Errorf("failed to get agent: %w", err)
	}

	agent.TypeMeta = agentTypeMeta
	return agent, nil
}

func (s *agentService) DeleteAgent(ctx context.Context, namespaceName, agentName string) error {
	s.logger.Debug("Deleting agent", "namespace", namespaceName, "agent", agentName)

	agent := &openchoreov1alpha1.Agent{}
	agent.Name = agentName
	agent.Namespace = namespaceName

	if err := s.k8sClient.Delete(ctx, agent); err != nil {
		if apierrors.IsNotFound(err) {
			return ErrAgentNotFound
		}
		s.logger.Error("Failed to delete agent CR", "error", err)
		return fmt.Errorf("failed to delete agent: %w", err)
	}

	s.logger.Debug("Agent deleted successfully", "namespace", namespaceName, "agent", agentName)
	return nil
}

func (s *agentService) agentExists(ctx context.Context, namespaceName, agentName string) (bool, error) {
	agent := &openchoreov1alpha1.Agent{}
	key := client.ObjectKey{
		Name:      agentName,
		Namespace: namespaceName,
	}

	err := s.k8sClient.Get(ctx, key, agent)
	if err != nil {
		if client.IgnoreNotFound(err) == nil {
			return false, nil
		}
		return false, fmt.Errorf("checking existence of agent %s/%s: %w", namespaceName, agentName, err)
	}
	return true, nil
}
