// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agentrelease

import (
	"errors"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
)

// MaxSystemPromptBytes is the size limit of a system prompt that a release reads from
// a workload file. It is the limit of an inline spec.systemPrompt.value.
const MaxSystemPromptBytes = 65536

var errFrontmatterNotClosed = errors.New(`the frontmatter block that starts on line 1 has no closing "---" line`)

// ResolveSystemPrompt returns the system prompt of an Agent: the inline value as it
// is, or the prompt that the workload file of valueFrom holds, read with
// ParseSystemPrompt. The file is one of the workload that WorkloadOf returns, so a
// prompt from a built Workload reads like one from spec.workload. An Agent without a
// system prompt has an empty one.
func ResolveSystemPrompt(agent *openchoreov1alpha1.Agent, built *openchoreov1alpha1.Workload) (string, error) {
	prompt := agent.Spec.SystemPrompt
	if prompt == nil {
		return "", nil
	}
	if prompt.ValueFrom == nil {
		return prompt.Value, nil
	}
	key := prompt.ValueFrom.WorkloadFile
	file := workloadFile(WorkloadOf(agent, built), key)
	if file == nil {
		where := "spec.workload.container.files"
		if agent.Spec.Workload == nil && built != nil {
			where = fmt.Sprintf("Workload %q", built.Name)
		}
		return "", fmt.Errorf("%s has no file %q", where, key)
	}
	if file.Value == "" {
		if file.ValueFrom != nil {
			return "", fmt.Errorf("workload file %q has no inline value, and a file from secretKeyRef cannot be read", key)
		}
		return "", fmt.Errorf("workload file %q has no inline value", key)
	}
	text, err := ParseSystemPrompt(file.Value)
	if err != nil {
		return "", fmt.Errorf("workload file %q: %w", key, err)
	}
	return text, nil
}

// workloadFile returns the first file of the workload with the given key, or nil.
func workloadFile(workload *openchoreov1alpha1.WorkloadTemplateSpec, key string) *openchoreov1alpha1.FileVar {
	if workload == nil {
		return nil
	}
	for i := range workload.Container.Files {
		if workload.Container.Files[i].Key == key {
			return &workload.Container.Files[i]
		}
	}
	return nil
}

// ParseSystemPrompt returns the system prompt that a prompt file holds. When the file
// starts with a YAML frontmatter block, a first line of "---" up to the next "---"
// line, the prompt is the text after the block, from its first non-blank line, and
// the fields of the block are ignored. A file without frontmatter is the prompt as it
// is. It fails when the block is not closed or is not a YAML mapping, and when the
// prompt is empty or larger than MaxSystemPromptBytes.
func ParseSystemPrompt(text string) (string, error) {
	prompt, err := stripFrontmatter(text)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(prompt) == "" {
		return "", errors.New("the prompt is empty")
	}
	if len(prompt) > MaxSystemPromptBytes {
		return "", fmt.Errorf("the prompt is %d bytes, larger than the limit of %d bytes", len(prompt), MaxSystemPromptBytes)
	}
	return prompt, nil
}

// stripFrontmatter returns the text after the frontmatter block, from its first
// non-blank line, or the text as it is when it does not start with a block.
func stripFrontmatter(text string) (string, error) {
	first, _, found := strings.Cut(text, "\n")
	if !isFrontmatterDelimiter(first) {
		return text, nil
	}
	if !found {
		return "", errFrontmatterNotClosed
	}
	// end is the offset of the line after the block read so far.
	for end := len(first) + 1; ; {
		line, after, found := strings.Cut(text[end:], "\n")
		if isFrontmatterDelimiter(line) {
			// The opening "---" is a YAML document start, so it is parsed with the
			// block, and the line numbers of a YAML error count from the top of the file.
			if err := checkFrontmatter(text[:end]); err != nil {
				return "", err
			}
			return trimLeadingBlankLines(after), nil
		}
		if !found {
			return "", errFrontmatterNotClosed
		}
		end += len(line) + 1
	}
}

// isFrontmatterDelimiter reports whether a line opens or closes a frontmatter block.
// It allows trailing spaces and the carriage return of a CRLF line ending.
func isFrontmatterDelimiter(line string) bool {
	return strings.TrimRight(line, " \t\r") == "---"
}

// checkFrontmatter checks that a frontmatter block, read with its opening line, is a
// YAML mapping. An empty block passes.
func checkFrontmatter(block string) error {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(block), &doc); err != nil {
		return fmt.Errorf("the frontmatter block is not valid YAML: %w", err)
	}
	if len(doc.Content) == 0 {
		return nil
	}
	node := doc.Content[0]
	if node.Kind == yaml.MappingNode || (node.Kind == yaml.ScalarNode && node.ShortTag() == "!!null") {
		return nil
	}
	return errors.New("the frontmatter block is not a YAML mapping")
}

// trimLeadingBlankLines removes the blank lines that separate a prompt from its
// frontmatter block.
func trimLeadingBlankLines(s string) string {
	for {
		line, rest, found := strings.Cut(s, "\n")
		if !found || strings.TrimSpace(line) != "" {
			return s
		}
		s = rest
	}
}
