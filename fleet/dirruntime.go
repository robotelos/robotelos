// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// DirRuntime is the simplest real Runtime: it activates a release by writing its compiled
// document to a directory that the data plane reads, replacing the previous one atomically, and
// it unloads by removing it. Layout: <dir>/<account>/<agent>/<environment>.release.json, next
// to <environment>.meta.json with the digest and generation that were activated. The data plane
// is expected to read the release, verify its digest, and pin it per execution.
type DirRuntime struct{ dir string }

var _ Runtime = (*DirRuntime)(nil)

// NewDirRuntime activates releases under dir.
func NewDirRuntime(dir string) (*DirRuntime, error) {
	if dir == "" {
		return nil, errors.New("a directory is required")
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("create release directory: %w", err)
	}
	return &DirRuntime{dir: dir}, nil
}

var safeName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// paths turns a key (account/agent/environment) into the files of a release. Every component
// must be a plain name: a key can never reach outside the directory.
func (d *DirRuntime) paths(key string) (release, meta string, err error) {
	parts := strings.Split(key, "/")
	if len(parts) != 3 {
		return "", "", fmt.Errorf("invalid release key %q", key)
	}
	for _, p := range parts {
		if !safeName.MatchString(p) || strings.Contains(p, "..") {
			return "", "", fmt.Errorf("invalid release key %q", key)
		}
	}
	base := filepath.Join(d.dir, parts[0], parts[1], parts[2])
	return base + ".release.json", base + ".meta.json", nil
}

// Load implements Runtime.
func (d *DirRuntime) Load(_ context.Context, item Item) error {
	release, meta, err := d.paths(item.Key())
	if err != nil {
		return err
	}
	if err := VerifyDigest([]byte(item.Artifact), item.Digest); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(release), 0o750); err != nil {
		return fmt.Errorf("create release directory: %w", err)
	}
	m, _ := json.Marshal(map[string]any{"digest": item.Digest, "generation": item.Generation, "releaseId": item.ReleaseID, "schemaVersion": item.SchemaVersion})
	// The release first, then its metadata: a reader that sees the metadata sees the release.
	if err := writeAtomic(release, []byte(item.Artifact)); err != nil {
		return err
	}
	return writeAtomic(meta, m)
}

// Probe implements Runtime: the stored release must still have the digest it was activated with.
func (d *DirRuntime) Probe(_ context.Context, key string) error {
	release, meta, err := d.paths(key)
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(meta)
	if err != nil {
		return fmt.Errorf("read release metadata: %w", err)
	}
	var m struct {
		Digest string `json:"digest"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return fmt.Errorf("decode release metadata: %w", err)
	}
	artifact, err := os.ReadFile(release)
	if err != nil {
		return fmt.Errorf("read release: %w", err)
	}
	return VerifyDigest(artifact, m.Digest)
}

// Unload implements Runtime. Unloading what is not loaded is not an error.
func (d *DirRuntime) Unload(_ context.Context, key string) error {
	release, meta, err := d.paths(key)
	if err != nil {
		return err
	}
	for _, p := range []string{meta, release} { // the metadata first, so a reader never sees it without its release
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove release: %w", err)
		}
	}
	return nil
}

func writeAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return fmt.Errorf("create temporary file: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write release: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync release: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o640); err != nil {
		return fmt.Errorf("set release file mode: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("replace release file: %w", err)
	}
	return nil
}
