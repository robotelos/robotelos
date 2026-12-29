// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitFixture(t *testing.T, files map[string][]byte) string {
	t.Helper()
	root := t.TempDir()
	gitInit(t, root)
	for name, data := range files {
		writeFixture(t, filepath.Join(root, filepath.FromSlash(name)), data)
	}
	gitCommitAll(t, root)
	return root
}

func gitInit(t *testing.T, root string) {
	t.Helper()
	runGitFixture(t, root, "init", "-q")
	runGitFixture(t, root, "config", "user.name", "Fixture")
	runGitFixture(t, root, "config", "user.email", "fixture@example.test")
}

func gitCommitAll(t *testing.T, root string) {
	t.Helper()
	runGitFixture(t, root, "add", "--all")
	runGitFixture(t, root, "commit", "-q", "-m", "fixture")
}

func runGitFixture(t *testing.T, root string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = root
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, output)
	}
	return strings.TrimSpace(string(output))
}

func writeFixture(t *testing.T, name string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, data, 0o644); err != nil {
		t.Fatal(err)
	}
}
