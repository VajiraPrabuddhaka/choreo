// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"reflect"
	"strings"
	"testing"

	"k8s.io/utils/ptr"

	"github.com/openchoreo/openchoreo/internal/openchoreo-api/api/gen"
)

func TestToEndpointSpecVisibility(t *testing.T) {
	got, err := toEndpointSpecVisibility([]string{"project", "namespace", "internal", "external"})
	if err != nil {
		t.Fatalf("expected every Endpoint visibility to be accepted, got %v", err)
	}
	want := []gen.EndpointSpecVisibility{
		gen.EndpointSpecVisibilityProject, gen.EndpointSpecVisibilityNamespace,
		gen.EndpointSpecVisibilityInternal, gen.EndpointSpecVisibilityExternal,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}

	_, err = toEndpointSpecVisibility([]string{"external", "public"})
	const wantErr = `visibility "public" must be one of: project, namespace, internal, external`
	if err == nil || !strings.Contains(err.Error(), wantErr) {
		t.Errorf("expected an unknown visibility to be rejected, got %v", err)
	}
}

func TestEndpointVisibilityPropertyListsProject(t *testing.T) {
	items := endpointVisibilityProperty("scopes")["items"].(map[string]any)
	if got := items["enum"]; !reflect.DeepEqual(got, []string{"project", "namespace", "internal", "external"}) {
		t.Errorf("visibility enum = %v", got)
	}
}

func TestToEndpointBackendRefs(t *testing.T) {
	got, err := toEndpointBackendRefs([]endpointBackendArg{
		{Name: "stable", Component: "orders", Endpoint: "http", Weight: ptr.To[int32](90)},
		{Name: "canary", Component: "orders", Endpoint: "http", ReleaseLine: "next", Weight: ptr.To[int32](10)},
		{Name: "agent", Agent: "billing-agent", Endpoint: "a2a"},
	})
	if err != nil {
		t.Fatalf("expected component and agent backends to be accepted, got %v", err)
	}
	want := []gen.EndpointBackendRef{
		{
			Name:      "stable",
			Kind:      ptr.To(gen.EndpointBackendRefKindComponent),
			Component: &gen.EndpointComponentBackend{Name: "orders", Endpoint: "http"},
			Weight:    ptr.To[int32](90),
		},
		{
			Name:      "canary",
			Kind:      ptr.To(gen.EndpointBackendRefKindComponent),
			Component: &gen.EndpointComponentBackend{Name: "orders", Endpoint: "http", ReleaseLine: ptr.To("next")},
			Weight:    ptr.To[int32](10),
		},
		{
			Name:  "agent",
			Kind:  ptr.To(gen.EndpointBackendRefKindAgent),
			Agent: &gen.EndpointAgentBackend{Name: "billing-agent", Endpoint: "a2a"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}

	rejected := []struct {
		name    string
		arg     endpointBackendArg
		wantErr string
	}{
		{
			"neither a component nor an agent",
			endpointBackendArg{Name: "stable", Endpoint: "http"},
			`backend "stable": set exactly one of component and agent`,
		},
		{
			"both a component and an agent",
			endpointBackendArg{Name: "stable", Component: "orders", Agent: "billing-agent", Endpoint: "http"},
			`backend "stable": set exactly one of component and agent`,
		},
		{
			"a release line on an agent",
			endpointBackendArg{Name: "agent", Agent: "billing-agent", Endpoint: "a2a", ReleaseLine: "next"},
			`backend "agent": release_line goes with component`,
		},
	}
	for _, tt := range rejected {
		t.Run(tt.name, func(t *testing.T) {
			_, err := toEndpointBackendRefs([]endpointBackendArg{tt.arg})
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("expected %q, got %v", tt.wantErr, err)
			}
		})
	}
}

func TestEndpointBackendRefsPropertyTakesAComponentOrAnAgent(t *testing.T) {
	items := endpointBackendRefsProperty("backends")["items"].(map[string]any)
	properties := items["properties"].(map[string]any)
	for _, name := range []string{"component", "agent", "endpoint", "release_line", "weight"} {
		if _, ok := properties[name]; !ok {
			t.Errorf("backend_refs items have no %q property", name)
		}
	}
	if got := items["required"]; !reflect.DeepEqual(got, []string{"name", "endpoint"}) {
		t.Errorf("required = %v; neither component nor agent can be required, as a backend names one of them", got)
	}
}
