// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agentrelease

import (
	"errors"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// MaxSystemPromptBytes is the size limit of a system prompt that a release reads from
// spec.systemPromptFrom. It is the limit of an inline spec.systemPrompt.
const MaxSystemPromptBytes = 65536

var errFrontmatterNotClosed = errors.New(`the frontmatter block that starts on line 1 has no closing "---" line`)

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
