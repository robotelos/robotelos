// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package devstack

import (
	"os"
	"path/filepath"
	"testing"
)

// The files with secrets are 0600 and the directories that hold them 0700, also when a directory existed with a wider mode.
func TestTheSecretFilesAndDirectoriesAreOwnerOnly(t *testing.T) {
	dir := t.TempDir()
	record := fakeServer(t, dir)
	o := testOptions(t, dir)
	if err := os.MkdirAll(filepath.Join(o.StateDir, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	r := startUp(t, o)
	waitStack(t, record)
	for _, f := range []string{"config/control-plane.env", "config/data-plane.env", "credentials/credential-key", "state.json", "token"} {
		info, err := os.Stat(filepath.Join(o.StateDir, filepath.FromSlash(f)))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("%s has mode %v, want 0600", f, info.Mode().Perm())
		}
	}
	for _, d := range []string{"config", "credentials", "secret-store"} {
		info, err := os.Stat(filepath.Join(o.StateDir, d))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o700 {
			t.Errorf("%s/ has mode %v, want 0700", d, info.Mode().Perm())
		}
	}
	r.cancel()
	if err := r.wait(t); err != nil {
		t.Fatal(err)
	}
}

func TestWriteSecretTightensAFileThatWasReadableByOthers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeSecret(path, []byte("new")); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v, %v; want 0600", info.Mode().Perm(), err)
	}
}

// assertOwnerOnly checks that only the owner may read or write the file.
func assertOwnerOnly(t *testing.T, path string) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("%s has mode %v, want owner-only", path, info.Mode().Perm())
	}
}
