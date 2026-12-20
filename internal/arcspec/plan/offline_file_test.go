// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package plan

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOfflineCacheFileRoundTripAndWorkspaceScope(t *testing.T) {
	root := t.TempDir()
	cache, err := NewOfflineCache(validPayload(), time.Date(2026, 12, 19, 16, 20, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	path, err := DefaultOfflineCachePath(root, cache.Repository, cache.IssueNumber)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteOfflineCache(root, path, cache); err != nil {
		t.Fatal(err)
	}
	got, err := ReadOfflineCache(root, path)
	if err != nil {
		t.Fatal(err)
	}
	if got.BaseDigest != cache.BaseDigest || got.Repository != cache.Repository || got.BaseRevision != cache.BaseRevision {
		t.Fatalf("round-trip cache = %+v", got)
	}
	info, err := os.Stat(filepath.Join(root, path))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("offline cache mode = %o, want 600", info.Mode().Perm())
	}
	if _, err := ReadOfflineCache(root, "../plan.json"); err == nil || !strings.Contains(err.Error(), "must be stored under") {
		t.Fatalf("outside-workspace cache path error = %v", err)
	}
}

func TestDefaultOfflineCachePathIsRepositoryCaseStable(t *testing.T) {
	root := t.TempDir()
	upper, err := DefaultOfflineCachePath(root, "Robotelos/Robotelos", 794)
	if err != nil {
		t.Fatal(err)
	}
	lower, err := DefaultOfflineCachePath(root, "robotelos/robotelos", 794)
	if err != nil {
		t.Fatal(err)
	}
	if upper != lower || !strings.Contains(upper, "robotelos--robotelos-794.json") {
		t.Fatalf("default cache paths depend on repository case: upper=%q lower=%q", upper, lower)
	}
	legacy := filepath.Join(root, ".cache", "robotelos-arc", "plans", "Robotelos--Robotelos-794.json")
	if err := os.MkdirAll(filepath.Dir(legacy), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacy, []byte("legacy"), 0o600); err != nil {
		t.Fatal(err)
	}
	resolved, err := ResolveOfflineCachePath(root, "robotelos/robotelos", 794)
	if err != nil || resolved != filepath.Join(filepath.Dir(upper), filepath.Base(legacy)) {
		t.Fatalf("legacy mixed-case cache path was not resolved: path=%q err=%v", resolved, err)
	}
}

func TestOfflineCacheWriteRejectsSymlinkedParentBeforeCreatingOutsideFiles(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".cache", "robotelos-arc"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, ".cache", "robotelos-arc", "plans")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	cache, err := NewOfflineCache(validPayload(), time.Date(2026, 12, 19, 16, 20, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	path, err := DefaultOfflineCachePath(root, cache.Repository, cache.IssueNumber)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteOfflineCache(root, path, cache); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("symlink parent write error = %v", err)
	}
	entries, err := os.ReadDir(outside)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("write created %d file(s) outside workspace", len(entries))
	}
}

func TestOfflineCacheFileRejectsSymlink(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.json")
	if err := os.WriteFile(outside, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	path, err := DefaultOfflineCachePath(root, "robotelos/robotelos", 794)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(filepath.Join(root, path)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, path)); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := ReadOfflineCache(root, path); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("symlink cache error = %v", err)
	}
}

func TestOfflineCacheFileRejectsTamperedPayload(t *testing.T) {
	root := t.TempDir()
	cache, err := NewOfflineCache(validPayload(), time.Date(2026, 12, 19, 16, 20, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	path, err := DefaultOfflineCachePath(root, cache.Repository, cache.IssueNumber)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteOfflineCache(root, path, cache); err != nil {
		t.Fatal(err)
	}
	cache.BasePayload.Objective = "tampered"
	data, err := json.Marshal(cache)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, path), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadOfflineCache(root, path); err == nil || !strings.Contains(err.Error(), "base digest") {
		t.Fatalf("tampered cache error = %v", err)
	}
}

func TestOfflineCacheLockSerializesConcurrentWriters(t *testing.T) {
	root := t.TempDir()
	path, err := DefaultOfflineCachePath(root, "robotelos/robotelos", 794)
	if err != nil {
		t.Fatal(err)
	}
	releaseFirst, err := LockOfflineCache(root, path)
	if err != nil {
		t.Fatal(err)
	}
	acquired := make(chan func(), 1)
	errs := make(chan error, 1)
	go func() {
		release, err := LockOfflineCache(root, path)
		if err != nil {
			errs <- err
			return
		}
		acquired <- release
	}()
	time.Sleep(50 * time.Millisecond)
	select {
	case release := <-acquired:
		release()
		releaseFirst()
		t.Fatal("second writer acquired the cache lock before the first released it")
	case err := <-errs:
		releaseFirst()
		t.Fatal(err)
	default:
	}
	releaseFirst()
	select {
	case release := <-acquired:
		release()
	case err := <-errs:
		t.Fatal(err)
	case <-time.After(time.Second):
		t.Fatal("second writer did not acquire the cache lock after release")
	}
}
