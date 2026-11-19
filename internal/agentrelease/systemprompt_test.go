// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agentrelease

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
)

// agentWithPrompt returns an Agent with the given system prompt and workload files.
func agentWithPrompt(prompt *openchoreov1alpha1.AgentSystemPrompt, files ...openchoreov1alpha1.FileVar) *openchoreov1alpha1.Agent {
	return &openchoreov1alpha1.Agent{Spec: openchoreov1alpha1.AgentSpec{
		SystemPrompt: prompt,
		Workload: &openchoreov1alpha1.WorkloadTemplateSpec{
			Container: openchoreov1alpha1.Container{Image: "acmecr.azurecr.io/agents/support-triage@sha256:0123", Files: files},
		},
	}}
}

// builtWorkload returns the Workload that the build of support-triage wrote, with the
// given files.
func builtWorkload(files ...openchoreov1alpha1.FileVar) *openchoreov1alpha1.Workload {
	w := &openchoreov1alpha1.Workload{Spec: openchoreov1alpha1.WorkloadSpec{
		Owner: openchoreov1alpha1.WorkloadOwner{ProjectName: "customer-support", AgentName: "support-triage"},
		WorkloadTemplateSpec: openchoreov1alpha1.WorkloadTemplateSpec{
			Container: openchoreov1alpha1.Container{Image: "acmecr.azurecr.io/agents/support-triage:v1-abc123", Files: files},
		},
	}}
	w.Name = "support-triage-workload"
	return w
}

// agentThatBuilds returns an Agent with the given system prompt that takes its
// workload from its build.
func agentThatBuilds(prompt *openchoreov1alpha1.AgentSystemPrompt) *openchoreov1alpha1.Agent {
	a := agentWithPrompt(prompt)
	a.Spec.Workload = nil
	a.Spec.Workflow = &openchoreov1alpha1.ComponentWorkflowConfig{
		Kind: openchoreov1alpha1.WorkflowRefKindClusterWorkflow, Name: "dockerfile-builder",
	}
	return a
}

func fromFile(key string) *openchoreov1alpha1.AgentSystemPrompt {
	return &openchoreov1alpha1.AgentSystemPrompt{
		ValueFrom: &openchoreov1alpha1.AgentSystemPromptValueFrom{WorkloadFile: key},
	}
}

func TestResolveSystemPrompt(t *testing.T) {
	const withFrontmatter = "---\nname: support-triage\n---\n\nTriage incoming support tickets.\n"
	config := openchoreov1alpha1.FileVar{Key: "config.yaml", MountPath: "/etc/agent", Value: "maxTurns: 15\n"}

	for _, tc := range []struct {
		name  string
		agent *openchoreov1alpha1.Agent
		built *openchoreov1alpha1.Workload
		want  string
	}{
		{
			name:  "no system prompt",
			agent: agentWithPrompt(nil),
			want:  "",
		},
		{
			name:  "an inline value, as it is",
			agent: agentWithPrompt(&openchoreov1alpha1.AgentSystemPrompt{Value: withFrontmatter}),
			want:  withFrontmatter,
		},
		{
			name: "a workload file, without its frontmatter",
			agent: agentWithPrompt(fromFile("prompt.md"), config,
				openchoreov1alpha1.FileVar{Key: "prompt.md", MountPath: "/etc/agent", Value: withFrontmatter}),
			want: "Triage incoming support tickets.\n",
		},
		{
			name:  "a file of the Workload that a build wrote, without its frontmatter",
			agent: agentThatBuilds(fromFile("prompt.md")),
			built: builtWorkload(config, openchoreov1alpha1.FileVar{Key: "prompt.md", MountPath: "/etc/agent", Value: withFrontmatter}),
			want:  "Triage incoming support tickets.\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ResolveSystemPrompt(tc.agent, tc.built)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestResolveSystemPrompt_Invalid(t *testing.T) {
	noWorkload := agentWithPrompt(fromFile("prompt.md"))
	noWorkload.Spec.Workload = nil

	for _, tc := range []struct {
		name    string
		agent   *openchoreov1alpha1.Agent
		built   *openchoreov1alpha1.Workload
		wantErr string
	}{
		{
			name: "a file that the workload does not have",
			agent: agentWithPrompt(fromFile("system-prompt.md"),
				openchoreov1alpha1.FileVar{Key: "prompt.md", MountPath: "/etc/agent", Value: "Triage incoming support tickets.\n"}),
			wantErr: `spec.workload.container.files has no file "system-prompt.md"`,
		},
		{
			name:    "an Agent without a workload",
			agent:   noWorkload,
			wantErr: `spec.workload.container.files has no file "prompt.md"`,
		},
		{
			name:    "a file that the Workload of a build does not have",
			agent:   agentThatBuilds(fromFile("prompt.md")),
			built:   builtWorkload(openchoreov1alpha1.FileVar{Key: "config.yaml", MountPath: "/etc/agent", Value: "a"}),
			wantErr: `Workload "support-triage-workload" has no file "prompt.md"`,
		},
		{
			name: "a file from secretKeyRef",
			agent: agentWithPrompt(fromFile("prompt.md"), openchoreov1alpha1.FileVar{
				Key: "prompt.md", MountPath: "/etc/agent",
				ValueFrom: &openchoreov1alpha1.EnvVarValueFrom{
					SecretKeyRef: &openchoreov1alpha1.SecretKeyRef{Name: "prompts", Key: "support-triage"},
				},
			}),
			wantErr: `workload file "prompt.md" has no inline value, and a file from secretKeyRef cannot be read`,
		},
		{
			name:    "a file without a value",
			agent:   agentWithPrompt(fromFile("prompt.md"), openchoreov1alpha1.FileVar{Key: "prompt.md", MountPath: "/etc/agent"}),
			wantErr: `workload file "prompt.md" has no inline value`,
		},
		{
			name: "a file with frontmatter that is not closed",
			agent: agentWithPrompt(fromFile("prompt.md"), openchoreov1alpha1.FileVar{
				Key: "prompt.md", MountPath: "/etc/agent", Value: "---\nname: support-triage\nTriage incoming support tickets.\n",
			}),
			wantErr: `workload file "prompt.md": the frontmatter block that starts on line 1 has no closing "---" line`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ResolveSystemPrompt(tc.agent, tc.built)
			assert.EqualError(t, err, tc.wantErr)
		})
	}
}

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
