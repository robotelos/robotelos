// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleet_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/fleet"
)

func item(artifact string) fleet.Item {
	return fleet.Item{
		AccountID: "acct-1", AgentID: "agent-1", Environment: "dev", Generation: 3, State: "ACTIVE", ReleaseID: "rel-1",
		SchemaVersion: 1, Artifact: artifact, Digest: fleet.ReleaseDigest([]byte(artifact)),
	}
}

func TestDirRuntimeActivatesProbesAndUnloads(t *testing.T) {
	dir := t.TempDir()
	rt, err := fleet.NewDirRuntime(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	it := item(`{"kind":"AgentRelease"}`)
	if err := rt.Load(ctx, it); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "acct-1", "agent-1", "dev.release.json"))
	if err != nil || string(got) != it.Artifact {
		t.Fatalf("release file = %q, %v", got, err)
	}
	if err := rt.Probe(ctx, it.Key()); err != nil {
		t.Fatalf("Probe of a fresh release: %v", err)
	}
	// A newer release replaces the older one in place.
	next := item(`{"kind":"AgentRelease","v":2}`)
	if err := rt.Load(ctx, next); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "acct-1", "agent-1", "dev.release.json")); string(got) != next.Artifact {
		t.Fatalf("release file after a second load = %q", got)
	}
	// Tampering on disk is noticed by the probe.
	if err := os.WriteFile(filepath.Join(dir, "acct-1", "agent-1", "dev.release.json"), []byte("evil"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := rt.Probe(ctx, it.Key()); err == nil {
		t.Fatal("a release changed on disk passed its probe")
	}
	if err := rt.Unload(ctx, it.Key()); err != nil {
		t.Fatal(err)
	}
	if err := rt.Unload(ctx, it.Key()); err != nil {
		t.Fatalf("unloading what is not loaded must not fail: %v", err)
	}
	if entries, _ := os.ReadDir(filepath.Join(dir, "acct-1", "agent-1")); len(entries) != 0 {
		t.Fatalf("%d files remain after unload", len(entries))
	}
}

func TestDirRuntimeRefusesADigestMismatchAndNeverEscapesItsDirectory(t *testing.T) {
	dir := t.TempDir()
	rt, _ := fleet.NewDirRuntime(dir)
	ctx := context.Background()
	bad := item(`{"a":1}`)
	bad.Artifact = `{"a":2}`
	if err := rt.Load(ctx, bad); err == nil {
		t.Fatal("a release that does not match its digest was activated")
	}
	for _, key := range []string{"../etc/passwd/x", "a/../b/c", "a/b", "a/b/c/d", "/abs/b/c", "a//c", ".hidden/b/c"} {
		it := item(`{"a":1}`)
		parts := strings.Split(key, "/")
		if len(parts) == 3 {
			it.AccountID, it.AgentID, it.Environment = parts[0], parts[1], parts[2]
		}
		if err := rt.Probe(ctx, key); err == nil {
			t.Errorf("Probe accepted the key %q", key)
		}
		if err := rt.Unload(ctx, key); err == nil {
			t.Errorf("Unload accepted the key %q", key)
		}
		if len(parts) == 3 {
			if err := rt.Load(ctx, it); err == nil {
				t.Errorf("Load accepted the key %q", key)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "etc")); err == nil {
		t.Fatal("a key reached outside the release directory")
	}
}

func FuzzDirRuntimeKeysStayInsideTheDirectory(f *testing.F) {
	for _, s := range []string{"a/b/c", "../x/y/z", "a/b/..", "a/b/c\x00", "ä/ö/ü", strings.Repeat("a", 300) + "/b/c"} {
		f.Add(s)
	}
	dir := f.TempDir()
	rt, _ := fleet.NewDirRuntime(dir)
	f.Fuzz(func(t *testing.T, key string) {
		_ = rt.Unload(context.Background(), key)
		_ = rt.Probe(context.Background(), key)
		parent := filepath.Dir(dir)
		before, _ := os.ReadDir(parent)
		parts := strings.Split(key, "/")
		if len(parts) == 3 {
			it := item(`{"a":1}`)
			it.AccountID, it.AgentID, it.Environment = parts[0], parts[1], parts[2]
			_ = rt.Load(context.Background(), it)
		}
		after, _ := os.ReadDir(parent)
		if len(after) != len(before) {
			t.Fatalf("key %q created something outside the release directory", key)
		}
	})
}
