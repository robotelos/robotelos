// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleet

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// FileCache keeps the last accepted snapshot in one file. Store syncs a temporary
// file before renaming it over the old snapshot. On Unix it also syncs the parent
// directory to make the rename durable.
type FileCache struct{ path string }

// NewFileCache keeps the snapshot in dir/snapshot.json.
func NewFileCache(dir string) (*FileCache, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create cache directory: %w", err)
	}
	return &FileCache{path: filepath.Join(dir, "snapshot.json")}, nil
}

// Load returns the cached snapshot, or ok=false if there is none.
func (c *FileCache) Load() (Snapshot, bool, error) {
	b, err := os.ReadFile(c.path)
	if errors.Is(err, os.ErrNotExist) {
		return Snapshot{}, false, nil
	}
	if err != nil {
		return Snapshot{}, false, fmt.Errorf("read cache: %w", err)
	}
	var snap Snapshot
	if err := json.Unmarshal(b, &snap); err != nil {
		return Snapshot{}, false, fmt.Errorf("decode cache: %w", err)
	}
	return snap, true, nil
}

// Store replaces the cached snapshot with a fully written file.
func (c *FileCache) Store(snap Snapshot) error {
	b, err := json.Marshal(snap)
	if err != nil {
		return fmt.Errorf("encode snapshot: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(c.path), "snapshot-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary cache file: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if err := os.Chmod(tmp.Name(), 0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("set cache file mode: %w", err)
	}
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write cache: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync cache: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := replaceFile(tmp.Name(), c.path); err != nil {
		return fmt.Errorf("replace cache: %w", err)
	}
	if err := syncDirectory(filepath.Dir(c.path)); err != nil {
		return fmt.Errorf("sync cache directory: %w", err)
	}
	return nil
}

// syncDirectory makes a rename in dir durable. Windows cannot open a directory to sync it (the
// call fails with "Access is denied"); there replaceFile moves the file with
// MOVEFILE_WRITE_THROUGH instead, and the file itself was synced before it.
func syncDirectory(path string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	dir, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open directory: %w", err)
	}
	defer func() { _ = dir.Close() }()
	if err := dir.Sync(); err != nil {
		return fmt.Errorf("sync directory: %w", err)
	}
	return nil
}
