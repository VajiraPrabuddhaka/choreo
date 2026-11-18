// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agentrelease

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseSystemPrompt(t *testing.T) {
	for _, tc := range []struct {
		name, text, want string
	}{
		{
			name: "no frontmatter",
			text: "\nTriage incoming support tickets.\n\nNever promise a refund.\n",
			want: "\nTriage incoming support tickets.\n\nNever promise a refund.\n",
		},
		{
			name: "a Markdown file that does not start with a block",
			text: "# Support triage\n\n---\nTriage incoming support tickets.\n---\n",
			want: "# Support triage\n\n---\nTriage incoming support tickets.\n---\n",
		},
		{
			name: "a longer rule on the first line",
			text: "----\nTriage incoming support tickets.\n",
			want: "----\nTriage incoming support tickets.\n",
		},
		{
			name: "frontmatter of a Claude Code subagent",
			text: "---\nname: support-triage\ndescription: Triages incoming support tickets.\ntools: Read, Grep\n---\n\nTriage incoming support tickets.\n\n---\n\nNever promise a refund.\n",
			want: "Triage incoming support tickets.\n\n---\n\nNever promise a refund.\n",
		},
		{
			name: "frontmatter with nested fields",
			text: "---\nname: support-triage\nmodel:\n  provider: anthropic\n  temperature: 0.2\n---\nTriage incoming support tickets.",
			want: "Triage incoming support tickets.",
		},
		{
			name: "empty frontmatter",
			text: "---\n---\nTriage incoming support tickets.\n",
			want: "Triage incoming support tickets.\n",
		},
		{
			name: "frontmatter with only a comment",
			text: "---\n# no settings yet\n---\nTriage incoming support tickets.\n",
			want: "Triage incoming support tickets.\n",
		},
		{
			name: "CRLF line endings and trailing spaces on the delimiters",
			text: "--- \r\nname: support-triage\r\n---\r\n\r\nTriage incoming support tickets.\r\n",
			want: "Triage incoming support tickets.\r\n",
		},
		{
			name: "the blank lines after the block go, the indentation of the first line stays",
			text: "---\nname: support-triage\n---\n \n\t\n    Triage incoming support tickets.\n",
			want: "    Triage incoming support tickets.\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseSystemPrompt(tc.text)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestParseSystemPrompt_Invalid(t *testing.T) {
	for _, tc := range []struct {
		name, text, wantErr string
	}{
		{
			name:    "a block that is not closed",
			text:    "---\nname: support-triage\nTriage incoming support tickets.\n",
			wantErr: `has no closing "---" line`,
		},
		{
			name:    "only an opening line",
			text:    "---",
			wantErr: `has no closing "---" line`,
		},
		{
			name:    "a block that is not valid YAML",
			text:    "---\nname: support-triage\ndescription: [unclosed\n---\nTriage incoming support tickets.\n",
			wantErr: "the frontmatter block is not valid YAML",
		},
		{
			name:    "a block that is prose, between two Markdown rules",
			text:    "---\nTriage incoming support tickets.\n---\nNever promise a refund.\n",
			wantErr: "the frontmatter block is not a YAML mapping",
		},
		{
			name:    "a block that is a list",
			text:    "---\n- support-triage\n---\nTriage incoming support tickets.\n",
			wantErr: "the frontmatter block is not a YAML mapping",
		},
		{
			name:    "an empty file",
			text:    "",
			wantErr: "the prompt is empty",
		},
		{
			name:    "a file of whitespace",
			text:    " \n\t\n",
			wantErr: "the prompt is empty",
		},
		{
			name:    "frontmatter without a body",
			text:    "---\nname: support-triage\n---\n",
			wantErr: "the prompt is empty",
		},
		{
			name:    "frontmatter with a blank body",
			text:    "---\nname: support-triage\n---\n\n  \n",
			wantErr: "the prompt is empty",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseSystemPrompt(tc.text)
			assert.ErrorContains(t, err, tc.wantErr)
		})
	}
}

func TestParseSystemPrompt_Size(t *testing.T) {
	atLimit := strings.Repeat("a", MaxSystemPromptBytes)
	got, err := ParseSystemPrompt(atLimit)
	require.NoError(t, err)
	assert.Len(t, got, MaxSystemPromptBytes)

	_, err = ParseSystemPrompt(atLimit + "a")
	assert.ErrorContains(t, err, "the prompt is 65537 bytes, larger than the limit of 65536 bytes")

	// The limit counts bytes, so a prompt of multibyte characters reaches it sooner.
	_, err = ParseSystemPrompt(strings.Repeat("é", MaxSystemPromptBytes/2+1))
	assert.ErrorContains(t, err, "larger than the limit")

	// The frontmatter does not count, only the prompt after it.
	got, err = ParseSystemPrompt("---\ndescription: " + strings.Repeat("b", 100) + "\n---\n" + atLimit)
	require.NoError(t, err)
	assert.Equal(t, atLimit, got)

	_, err = ParseSystemPrompt("---\nname: support-triage\n---\n" + atLimit + "a")
	assert.ErrorContains(t, err, "larger than the limit")
}
