// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package agentskill

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/go-containerregistry/pkg/crane"
	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/registry"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
)

// pushSkill pushes an image with the given files to the registry and returns the
// reference with its tag.
func pushSkill(t *testing.T, host, repoTag string, files map[string][]byte) string {
	t.Helper()
	img, err := crane.Image(files)
	require.NoError(t, err)
	ref, err := name.ParseReference(host+"/"+repoTag, name.Insecure)
	require.NoError(t, err)
	require.NoError(t, remote.Write(ref, img))
	return host + "/" + repoTag
}

func TestRegistryResolver_Pin(t *testing.T) {
	srv := httptest.NewServer(registry.New())
	defer srv.Close()
	u, err := url.Parse(srv.URL)
	require.NoError(t, err)
	host := u.Host

	textOnly := pushSkill(t, host, "skills/revenue-metrics:v2.3.0", map[string][]byte{
		"SKILL.md": []byte("How ARR, churn and net retention are defined."),
	})
	withScripts := pushSkill(t, host, "skills/revenue-report:1.4.0", map[string][]byte{
		"SKILL.md":           []byte("Profile a CSV file."),
		"scripts/profile.py": []byte("print('profile')"),
	})
	nested := pushSkill(t, host, "skills/nested:1", map[string][]byte{
		"SKILL.md":                []byte("A skill with a folder named scripts below its root."),
		"docs/scripts/example.sh": []byte("echo"),
	})

	r := NewRegistryResolver([]string{host})

	pin, err := r.Pin(t.Context(), openchoreov1alpha1.AgentSkillSource{OCI: textOnly})
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(pin.Ref, host+"/skills/revenue-metrics@sha256:"), pin.Ref)
	assert.False(t, pin.HasScripts)

	pin, err = r.Pin(t.Context(), openchoreov1alpha1.AgentSkillSource{OCI: withScripts})
	require.NoError(t, err)
	assert.True(t, pin.HasScripts)

	// A reference that is already pinned keeps its digest, and the cached answer is used.
	again, err := r.Pin(t.Context(), openchoreov1alpha1.AgentSkillSource{OCI: pin.Ref})
	require.NoError(t, err)
	assert.Equal(t, pin, again)

	pin, err = r.Pin(t.Context(), openchoreov1alpha1.AgentSkillSource{OCI: nested})
	require.NoError(t, err)
	assert.False(t, pin.HasScripts, "only a scripts/ directory at the root counts")

	_, err = r.Pin(t.Context(), openchoreov1alpha1.AgentSkillSource{OCI: host + "/skills/missing:1"})
	assert.Error(t, err)
}

func TestRegistryResolver_GitIsNotSupported(t *testing.T) {
	_, err := NewRegistryResolver(nil).Pin(t.Context(), openchoreov1alpha1.AgentSkillSource{
		Git: &openchoreov1alpha1.AgentSkillGitSource{URL: "https://github.com/acme/skills", Path: "skills/x", Revision: "v1"},
	})
	assert.ErrorIs(t, err, ErrSourceNotSupported)
}

func TestLimitedReader(t *testing.T) {
	l := &limitedReader{r: strings.NewReader("abcdef"), remaining: 4}
	buf := make([]byte, 10)
	n, err := l.Read(buf)
	require.NoError(t, err)
	assert.Equal(t, 4, n)
	_, err = l.Read(buf)
	assert.ErrorIs(t, err, errSkillImageTooLarge)
}
