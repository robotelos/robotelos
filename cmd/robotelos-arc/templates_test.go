// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTemplatesListShowAndExport(t *testing.T) {
	root := t.TempDir()
	run := func(args ...string) (string, error) {
		return runRoot(t, append(args, "--root", root)...)
	}
	list, err := run("templates", "list")
	for _, want := range []string{"issues\tstandard", "issue/epic\tstandard", "page/goal.vision\tstandard"} {
		if err != nil || !strings.Contains(list, want) {
			t.Fatalf("list misses %q: %v\n%s", want, err, list)
		}
	}
	if out, err := run("templates", "show", "issue/story"); err != nil || !strings.Contains(out, "userStory") || !strings.Contains(out, "source: standard") {
		t.Fatalf("show a kind: %v %s", err, out)
	}
	if _, err := run("templates", "show", "page/nothing"); err == nil {
		t.Fatal("an unknown name was accepted")
	}
	if _, err := run("templates", "export", "issue/epic"); err == nil || !strings.Contains(err.Error(), `export "issues"`) {
		t.Fatalf("one kind cannot be exported alone: %v", err)
	}
	for _, name := range []string{"issues", "page/goal.vision", "page/goal.objective"} {
		if out, err := run("templates", "export", name); err != nil {
			t.Fatalf("export %s: %v %s", name, err, out)
		}
	}
	for _, file := range []string{"backlog/v1/template-catalog.yaml", "arc/custom/templates/en/template.goal.vision.md", "arc/custom/templates/NOTICE.md", "arc/custom/templates/LICENSE-CC-BY-SA-4.0.txt"} {
		if _, err := os.Stat(filepath.Join(root, "architecture", filepath.FromSlash(file))); err != nil {
			t.Fatalf("exported file: %v", err)
		}
	}
	list, err = run("templates", "list")
	if err != nil || !strings.Contains(list, "issue/epic\tarchitecture/backlog/v1/template-catalog.yaml") || !strings.Contains(list, "page/goal.vision\tarchitecture/arc/custom/templates/en/") {
		t.Fatalf("the repository's files do not apply: %v\n%s", err, list)
	}
	for _, name := range []string{"issues", "page/goal.vision"} {
		if _, err := run("templates", "export", name); err == nil || !strings.Contains(err.Error(), "never overwrites") {
			t.Fatalf("export %s again: %v", name, err)
		}
	}
}
