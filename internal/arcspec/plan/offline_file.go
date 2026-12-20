// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package plan

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const MaxOfflineCacheBytes = 4 << 20

// LockOfflineCache serializes cache read-modify-write cycles across processes.
// If a process crashes while holding the lock, remove the sibling .lock
// directory after confirming no writer is active, then retry.
func LockOfflineCache(root, path string) (func(), error) {
	abs, _, err := safeOfflinePath(root, path)
	if err != nil {
		return nil, err
	}
	lockPath := abs + ".lock"
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve workspace root: %w", err)
	}
	if err := rejectSymlinkComponents(rootAbs, abs, false); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o700); err != nil {
		return nil, fmt.Errorf("create offline cache directory: %w", err)
	}
	if err := rejectSymlinkComponents(rootAbs, abs, false); err != nil {
		return nil, err
	}
	for range 500 {
		err := os.Mkdir(lockPath, 0o700)
		if err == nil {
			return func() { _ = os.Remove(lockPath) }, nil
		}
		if !os.IsExist(err) {
			return nil, fmt.Errorf("lock offline cache: %w", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	return nil, fmt.Errorf("offline cache is locked by another writer: %s", path)
}

// DefaultOfflineCachePath returns a workspace-local ignored cache path.
func DefaultOfflineCachePath(_ string, repository string, issueNumber int) (string, error) {
	if err := validateRepository(repository); err != nil {
		return "", err
	}
	if issueNumber < 1 {
		return "", errors.New("issue number must be positive")
	}
	parts := strings.Split(strings.ToLower(strings.TrimSpace(repository)), "/")
	name := parts[0] + "--" + parts[1] + "-" + strconv.Itoa(issueNumber) + ".json"
	return filepath.Join(".cache", "robotelos-arc", "plans", name), nil
}

// ResolveOfflineCachePath keeps the canonical lower-case path stable while
// finding a legacy mixed-case default cache created by earlier CLI versions.
func ResolveOfflineCachePath(root, repository string, issueNumber int) (string, error) {
	canonical, err := DefaultOfflineCachePath(root, repository, issueNumber)
	if err != nil {
		return "", err
	}
	directory := filepath.Join(root, filepath.Dir(canonical))
	entries, err := os.ReadDir(directory)
	if errors.Is(err, os.ErrNotExist) {
		return canonical, nil
	}
	if err != nil {
		return "", fmt.Errorf("inspect offline cache directory: %w", err)
	}
	base := filepath.Base(canonical)
	var match string
	for _, entry := range entries {
		if !strings.EqualFold(entry.Name(), base) {
			continue
		}
		if match != "" {
			return "", fmt.Errorf("multiple case-variant offline caches exist for %s#%d; pass --cache to select one explicitly", repository, issueNumber)
		}
		match = entry.Name()
	}
	if match == "" {
		return canonical, nil
	}
	return filepath.Join(filepath.Dir(canonical), match), nil
}

// WriteOfflineCache atomically persists an explicit unpublished cache under
// .cache/robotelos-arc/plans/ in the selected workspace with mode 0600.
func WriteOfflineCache(root, path string, cache OfflineCache) error {
	if err := ValidateOfflineCache(cache); err != nil {
		return err
	}
	abs, _, err := safeOfflinePath(root, path)
	if err != nil {
		return err
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return fmt.Errorf("resolve workspace root: %w", err)
	}
	if err := rejectSymlinkComponents(rootAbs, abs, false); err != nil {
		return err
	}
	parent := filepath.Dir(abs)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return fmt.Errorf("create offline cache directory: %w", err)
	}
	if err := rejectSymlinkComponents(rootAbs, abs, false); err != nil {
		return err
	}
	if info, err := os.Lstat(abs); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return errors.New("offline cache target is a symlink")
		}
		if !info.Mode().IsRegular() {
			return errors.New("offline cache target is not a regular file")
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("inspect offline cache target: %w", err)
	}
	data, err := json.MarshalIndent(cache, "", "  ")
	if err != nil {
		return fmt.Errorf("encode offline cache: %w", err)
	}
	if len(data) > MaxOfflineCacheBytes {
		return fmt.Errorf("offline cache is %d bytes; maximum is %d", len(data), MaxOfflineCacheBytes)
	}
	temp, err := os.CreateTemp(parent, ".robotelos-plan-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary offline cache: %w", err)
	}
	tempPath := temp.Name()
	defer func() { _ = os.Remove(tempPath) }()
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return fmt.Errorf("restrict offline cache permissions: %w", err)
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return fmt.Errorf("write offline cache: %w", err)
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return fmt.Errorf("sync offline cache: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close offline cache: %w", err)
	}
	if err := os.Rename(tempPath, abs); err != nil {
		return fmt.Errorf("replace offline cache: %w", err)
	}
	if runtime.GOOS == "windows" {
		return nil
	}
	directory, err := os.Open(parent)
	if err != nil {
		return fmt.Errorf("open offline cache directory: %w", err)
	}
	if err := directory.Sync(); err != nil {
		_ = directory.Close()
		return fmt.Errorf("sync offline cache directory: %w", err)
	}
	if err := directory.Close(); err != nil {
		return fmt.Errorf("close offline cache directory: %w", err)
	}
	return nil
}

// ReadOfflineCache rejects symlinked paths, oversized files and unknown fields.
func ReadOfflineCache(root, path string) (OfflineCache, error) {
	abs, relative, err := safeOfflinePath(root, path)
	if err != nil {
		return OfflineCache{}, err
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return OfflineCache{}, fmt.Errorf("resolve offline cache path: %w", err)
	}
	if err := rejectSymlinkComponents(rootAbs, abs, true); err != nil {
		return OfflineCache{}, err
	}
	info, err := os.Lstat(abs)
	if err != nil {
		return OfflineCache{}, fmt.Errorf("inspect offline cache %s: %w", relative, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return OfflineCache{}, errors.New("offline cache path contains a symlink")
	}
	if !info.Mode().IsRegular() {
		return OfflineCache{}, errors.New("offline cache is not a regular file")
	}
	if info.Size() > MaxOfflineCacheBytes {
		return OfflineCache{}, fmt.Errorf("offline cache exceeds the %d byte limit", MaxOfflineCacheBytes)
	}
	file, err := os.Open(abs)
	if err != nil {
		return OfflineCache{}, fmt.Errorf("open offline cache: %w", err)
	}
	data, err := io.ReadAll(io.LimitReader(file, MaxOfflineCacheBytes+1))
	if err != nil {
		_ = file.Close()
		return OfflineCache{}, fmt.Errorf("read offline cache: %w", err)
	}
	if err := file.Close(); err != nil {
		return OfflineCache{}, fmt.Errorf("close offline cache: %w", err)
	}
	if len(data) > MaxOfflineCacheBytes {
		return OfflineCache{}, fmt.Errorf("offline cache exceeds the %d byte limit", MaxOfflineCacheBytes)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var cache OfflineCache
	if err := decoder.Decode(&cache); err != nil {
		return OfflineCache{}, fmt.Errorf("decode offline cache: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return OfflineCache{}, errors.New("offline cache must contain one JSON value")
	}
	if err := ValidateOfflineCache(cache); err != nil {
		return OfflineCache{}, err
	}
	return cache, nil
}

func safeOfflinePath(root, path string) (absolute, relative string, err error) {
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", "", fmt.Errorf("resolve workspace root: %w", err)
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(rootAbs, path)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", "", fmt.Errorf("resolve offline cache path: %w", err)
	}
	rel, err := filepath.Rel(rootAbs, abs)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", "", errors.New("offline cache must be stored under .cache/robotelos-arc/plans/ in the workspace")
	}
	base := filepath.Join(".cache", "robotelos-arc", "plans")
	if rel != base && !strings.HasPrefix(rel, base+string(filepath.Separator)) {
		return "", "", errors.New("offline cache must be stored under .cache/robotelos-arc/plans/ in the workspace")
	}
	return abs, rel, nil
}

func rejectSymlinkComponents(root, path string, includeFile bool) error {
	relative, err := filepath.Rel(root, path)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return errors.New("offline cache path escapes the workspace")
	}
	parts := strings.Split(relative, string(filepath.Separator))
	if !includeFile && len(parts) > 0 {
		parts = parts[:len(parts)-1]
	}
	current := root
	for _, part := range parts {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return fmt.Errorf("inspect offline cache path: %w", err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return errors.New("offline cache path contains a symlink")
		}
	}
	return nil
}
