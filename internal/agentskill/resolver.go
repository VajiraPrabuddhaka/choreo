// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

// Package agentskill pins the skills of an Agent. A release runs a skill as an image
// pinned by digest, so the runtime fetches it and the agent fetches nothing. Pinning
// also reads whether the skill has a scripts/ directory, which a type's rules read as
// skills.items[].hasScripts.
package agentskill

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"sync"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	ggcrv1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/remote"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
)

// ErrSourceNotSupported is returned for a skill source that cannot be pinned yet. A
// skill from Git has to be packed into an image first, which is not implemented.
var ErrSourceNotSupported = errors.New("skill source not supported")

// maxSkillImageBytes bounds how much of a skill image is read to find its scripts. A
// skill is a folder of text files, so a larger image is refused.
const maxSkillImageBytes = 256 << 20

// Pin is a skill pinned as an image with a digest.
type Pin struct {
	// Ref is the image reference with a digest, e.g. registry/skills/x@sha256:...
	Ref string

	// HasScripts is true when the skill has a scripts/ directory at its root.
	HasScripts bool
}

// Resolver pins the source of a skill.
type Resolver interface {
	Pin(ctx context.Context, source openchoreov1alpha1.AgentSkillSource) (Pin, error)
}

// RegistryResolver pins skills that are images in an OCI registry. It resolves a tag
// to the digest it points at, and reads the image's layers to find a scripts/
// directory. What it reads per digest is cached, as an image with a digest does not
// change.
type RegistryResolver struct {
	insecure map[string]bool
	keychain authn.Keychain

	mu         sync.Mutex
	hasScripts map[string]bool
}

// NewRegistryResolver returns a resolver that reaches the given registries
// (host[:port]) over plain HTTP as well as HTTPS, which local registries need.
// Credentials come from the default keychain, so a private registry needs a Docker
// config in the controller's home.
func NewRegistryResolver(insecureRegistries []string) *RegistryResolver {
	insecure := make(map[string]bool, len(insecureRegistries))
	for _, r := range insecureRegistries {
		if r = strings.TrimSpace(r); r != "" {
			insecure[r] = true
		}
	}
	return &RegistryResolver{
		insecure:   insecure,
		keychain:   authn.DefaultKeychain,
		hasScripts: map[string]bool{},
	}
}

// Pin resolves an OCI source to an image reference with a digest.
func (r *RegistryResolver) Pin(ctx context.Context, source openchoreov1alpha1.AgentSkillSource) (Pin, error) {
	if source.Git != nil {
		return Pin{}, fmt.Errorf("%w: pinning a skill from Git is not implemented yet; publish the skill as an image and use source.oci", ErrSourceNotSupported)
	}
	if source.OCI == "" {
		return Pin{}, fmt.Errorf("%w: the source names neither git nor oci", ErrSourceNotSupported)
	}

	ref, err := name.ParseReference(source.OCI, r.nameOptions(source.OCI)...)
	if err != nil {
		return Pin{}, fmt.Errorf("invalid image reference %q: %w", source.OCI, err)
	}
	opts := []remote.Option{remote.WithContext(ctx), remote.WithAuthFromKeychain(r.keychain)}
	desc, err := remote.Get(ref, opts...)
	if err != nil {
		return Pin{}, fmt.Errorf("failed to resolve %q: %w", source.OCI, err)
	}
	pinned := ref.Context().Digest(desc.Digest.String()).Name()

	r.mu.Lock()
	cached, ok := r.hasScripts[pinned]
	r.mu.Unlock()
	if ok {
		return Pin{Ref: pinned, HasScripts: cached}, nil
	}

	img, err := imageOf(desc)
	if err != nil {
		return Pin{}, fmt.Errorf("failed to read %q: %w", pinned, err)
	}
	hasScripts, err := HasScriptsDir(img)
	if err != nil {
		return Pin{}, fmt.Errorf("failed to read the files of %q: %w", pinned, err)
	}

	r.mu.Lock()
	r.hasScripts[pinned] = hasScripts
	r.mu.Unlock()
	return Pin{Ref: pinned, HasScripts: hasScripts}, nil
}

// nameOptions allows plain HTTP for a reference on one of the insecure registries.
func (r *RegistryResolver) nameOptions(reference string) []name.Option {
	registry, _, _ := strings.Cut(reference, "/")
	if r.insecure[registry] {
		return []name.Option{name.Insecure}
	}
	return nil
}

// imageOf returns the image of a descriptor. For an index, it is the image for
// linux/amd64, or the first image when the index has none for that platform. A skill
// is files only, so the platforms of an index hold the same files.
func imageOf(desc *remote.Descriptor) (ggcrv1.Image, error) {
	if !desc.MediaType.IsIndex() {
		return desc.Image()
	}
	idx, err := desc.ImageIndex()
	if err != nil {
		return nil, err
	}
	manifest, err := idx.IndexManifest()
	if err != nil {
		return nil, err
	}
	if len(manifest.Manifests) == 0 {
		return nil, errors.New("the image index has no images")
	}
	chosen := manifest.Manifests[0].Digest
	for _, m := range manifest.Manifests {
		if m.Platform != nil && m.Platform.OS == "linux" && m.Platform.Architecture == "amd64" {
			chosen = m.Digest
			break
		}
	}
	return idx.Image(chosen)
}

// HasScriptsDir reports whether the filesystem of img has a scripts/ directory at its
// root. It reads the image's layers flattened, so a scripts/ directory that a later
// layer deletes does not count.
func HasScriptsDir(img ggcrv1.Image) (bool, error) {
	rc := mutate.Extract(img)
	defer func() { _ = rc.Close() }()

	tr := tar.NewReader(&limitedReader{r: rc, remaining: maxSkillImageBytes})
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		entry := path.Clean("/" + hdr.Name)
		if entry == "/scripts" || strings.HasPrefix(entry, "/scripts/") {
			return true, nil
		}
	}
}

// errSkillImageTooLarge is returned when a skill image holds more than
// maxSkillImageBytes.
var errSkillImageTooLarge = fmt.Errorf("the skill image holds more than %d bytes", maxSkillImageBytes)

// limitedReader reads at most remaining bytes, and fails after that rather than
// ending the stream, so a large image is refused instead of read in part.
type limitedReader struct {
	r         io.Reader
	remaining int64
}

func (l *limitedReader) Read(p []byte) (int, error) {
	if l.remaining <= 0 {
		return 0, errSkillImageTooLarge
	}
	if int64(len(p)) > l.remaining {
		p = p[:l.remaining]
	}
	n, err := l.r.Read(p)
	l.remaining -= int64(n)
	return n, err
}
