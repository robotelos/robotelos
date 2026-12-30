// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runRoot(t *testing.T, args ...string) (string, error) {
	t.Helper()
	command := newRootCommand()
	var output bytes.Buffer
	command.SetOut(&output)
	command.SetErr(&output)
	command.SetArgs(args)
	err := command.Execute()
	return output.String(), err
}

func TestSpecInitThenFirstPageInAnEmptyRepository(t *testing.T) {
	root := t.TempDir()
	if out, err := runRoot(t, "spec", "init", "--root", root, "--name", "Order service"); err != nil || !strings.Contains(out, "preview") {
		t.Fatalf("preview: %v %s", err, out)
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
		t.Fatalf("the preview wrote something: %v %v", entries, err)
	}
	if out, err := runRoot(t, "spec", "init", "--root", root, "--name", "Order service", "--write"); err != nil {
		t.Fatalf("init: %v %s", err, out)
	}
	for _, name := range []string{"_system/NOTICE.md", "_system/LICENSE-CC-BY-SA-4.0.txt"} {
		if _, err := os.Stat(filepath.Join(root, "architecture", "arc", filepath.FromSlash(name))); err != nil {
			t.Fatalf("licence file: %v", err)
		}
	}
	configuration, err := os.ReadFile(filepath.Join(root, "architecture", "arc", "_system", "wiki.yaml"))
	if err != nil || strings.Contains(string(configuration), "Robotelos") || !strings.Contains(string(configuration), "Order service") {
		t.Fatalf("configuration: %v %s", err, configuration)
	}
	if out, err := runRoot(t, "lint", "--root", root); err != nil {
		t.Fatalf("lint of the new specification: %v %s", err, out)
	}
	out, err := runRoot(t, "spec", "draft", "--root", root, "--type", "goal", "--stereotype", "vision", "--title", "Ship orders", "--write")
	if err != nil || !strings.Contains(out, "GOAL-001") {
		t.Fatalf("first page: %v %s", err, out)
	}
	if out, err := runRoot(t, "lint", "--root", root); err != nil {
		t.Fatalf("lint with the first page: %v %s", err, out)
	}
	if _, err := runRoot(t, "spec", "init", "--root", root, "--name", "Order service", "--write"); err == nil || !strings.Contains(err.Error(), "never overwrites") {
		t.Fatalf("a second init: %v", err)
	}
}

func TestSpecInitRefusesASymlinkedFolder(t *testing.T) {
	root, elsewhere := t.TempDir(), t.TempDir()
	if err := os.Symlink(elsewhere, filepath.Join(root, "architecture")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := runRoot(t, "spec", "init", "--root", root, "--name", "x", "--write"); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("symlinked folder: %v", err)
	}
	if entries, err := os.ReadDir(elsewhere); err != nil || len(entries) != 0 {
		t.Fatalf("wrote through the symlink: %v %v", entries, err)
	}
}
