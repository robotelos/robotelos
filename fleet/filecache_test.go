// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleet_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/robotelos/robotelos/fleet"
)

func snapshotOf(revision int64) fleet.Snapshot {
	s := fleet.Snapshot{FleetID: "f1", Revision: revision, Items: []fleet.Item{{AccountID: "a", AgentID: "x", Environment: "dev", Generation: revision, State: "ACTIVE", Digest: "sha256:d", Artifact: "{}"}}, Pools: []fleet.Pool{}}
	s.Digest = s.ComputeDigest()
	return s
}

func TestFileCacheRoundTripsAndReplacesSnapshot(t *testing.T) {
	dir := t.TempDir()
	cache, err := fleet.NewFileCache(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := cache.Load(); ok || err != nil {
		t.Fatalf("an empty cache = %v, %v", ok, err)
	}
	for _, rev := range []int64{1, 2, 3} {
		if err := cache.Store(snapshotOf(rev)); err != nil {
			t.Fatal(err)
		}
	}
	got, ok, err := cache.Load()
	if err != nil || !ok || got.Revision != 3 {
		t.Fatalf("Load = %+v, %v, %v", got, ok, err)
	}
	if err := got.Verify(); err != nil {
		t.Fatalf("a stored snapshot no longer verifies: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "snapshot.json" {
		t.Fatalf("cache directory entries = %v, want only snapshot.json", entries)
	}
	t.Run("unix_mode", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("Go file modes on Windows do not report ACL permissions")
		}
		info, err := entries[0].Info()
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("cache file mode = %04o, want 0600", info.Mode().Perm())
		}
	})
}

func TestFileCacheRefusesCorruptContent(t *testing.T) {
	dir := t.TempDir()
	cache, _ := fleet.NewFileCache(dir)
	if err := os.WriteFile(filepath.Join(dir, "snapshot.json"), []byte(`{"revision": 4, "items": [`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := cache.Load(); ok || err == nil {
		t.Fatalf("a truncated cache = %v, %v, want an error", ok, err)
	}
}
