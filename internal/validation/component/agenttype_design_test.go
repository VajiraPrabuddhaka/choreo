// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package component

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"k8s.io/apimachinery/pkg/util/validation/field"
	utilyaml "k8s.io/apimachinery/pkg/util/yaml"
	"sigs.k8s.io/yaml"

	"github.com/openchoreo/openchoreo/api/v1alpha1"
)

// TestDesignAgentTypesPassAdmission runs the ClusterAgentTypes of the AgentType design
// through admission. It needs the design's phase-4 folder, so it runs only when
// AGENT_DESIGN_DIR points at it. 05 is a sketch of its differences from 01 and has no
// Deployment, so admission refuses it.
func TestDesignAgentTypesPassAdmission(t *testing.T) {
	dir := os.Getenv("AGENT_DESIGN_DIR")
	if dir == "" {
		t.Skip("set AGENT_DESIGN_DIR to the phase-4 folder of the agent design")
	}
	for _, file := range []string{
		"01-clusteragenttype-agent-service.yaml",
		"04-clusteragenttype-agent-kagent.yaml",
		"06-clusteragenttype-agent-spiffe.yaml",
		"07-clusteragenttype-agent-sandbox.yaml",
	} {
		t.Run(file, func(t *testing.T) {
			found := false
			for _, doc := range readYAMLDocs(t, filepath.Join(dir, file)) {
				var meta struct {
					Kind string `json:"kind"`
				}
				if err := yaml.Unmarshal(doc, &meta); err != nil || meta.Kind != "ClusterAgentType" {
					continue
				}
				found = true
				var cat v1alpha1.ClusterAgentType
				if err := yaml.UnmarshalStrict(doc, &cat); err != nil {
					t.Fatalf("the type does not decode into ClusterAgentType: %v", err)
				}
				spec := cat.Spec.ToAgentTypeSpec()
				if errs := ValidateAgentTypeSpec(&spec, field.NewPath("spec")); len(errs) > 0 {
					t.Fatalf("admission refuses %s: %v", cat.Name, errs.ToAggregate())
				}
			}
			if !found {
				t.Fatalf("no ClusterAgentType in %s", file)
			}
		})
	}
}

func readYAMLDocs(t *testing.T, path string) [][]byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	r := utilyaml.NewYAMLReader(bufio.NewReader(bytes.NewReader(b)))
	var docs [][]byte
	for {
		doc, err := r.Read()
		if errors.Is(err, io.EOF) {
			return docs
		}
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		docs = append(docs, doc)
	}
}
