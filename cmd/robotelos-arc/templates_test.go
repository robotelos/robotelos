// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/robotelos/robotelos/internal/arcspec"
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

func TestAnOwnPageTemplateReplacesTheStandardOne(t *testing.T) {
	root := t.TempDir()
	run := func(args ...string) (string, error) {
		return runRoot(t, append(args, "--root", root)...)
	}
	for _, args := range [][]string{{"spec", "init", "--name", "x", "--write"}, {"templates", "export", "page/goal.vision"}} {
		if out, err := run(args...); err != nil {
			t.Fatalf("%v: %v %s", args, err, out)
		}
	}
	own := filepath.Join(root, "architecture", "arc", "custom", "templates", "en", "template.goal.vision.md")
	content, err := os.ReadFile(own)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(own, append(content, "\n## Our own section\n"...), 0o600); err != nil {
		t.Fatal(err)
	}
	draft := []string{"spec", "draft", "--type", "goal", "--stereotype", "vision", "--title", "Ship"}
	if out, err := run(draft...); err != nil || !strings.Contains(out, "Our own section") {
		t.Fatalf("the own template did not apply: %v %s", err, out)
	}
	if out, err := run("lint"); err != nil {
		t.Fatalf("lint with a valid override: %v %s", err, out)
	}
	broken := strings.Replace(string(content), "---\n", "---\nundeclared: 1\n", 1)
	if err := os.WriteFile(own, []byte(broken), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := run(draft...); err == nil || !strings.Contains(err.Error(), "custom/templates/en/template.goal.vision.md") {
		t.Fatalf("an invalid override was used: %v %s", err, out)
	}
	if _, err := run("lint"); err == nil {
		t.Fatal("lint accepted an invalid override")
	}
}

func TestTheWebFormsOfThisRepositoryMatchItsCatalog(t *testing.T) {
	root := filepath.Join("..", "..")
	forms, err := arcspec.IssueForms(filepath.Join(root, "architecture", "backlog", "v1", "template-catalog.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(forms) != 5 {
		t.Fatalf("want five forms, got %d", len(forms))
	}
	for name, want := range forms {
		got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s is out of date; run `go run ./cmd/robotelos-arc templates forms --write`: %v", name, err)
		}
		var form struct {
			Name, Description string
			Body              []map[string]any
		}
		if err := yaml.Unmarshal(want, &form); err != nil || form.Name == "" || form.Description == "" || len(form.Body) < 2 {
			t.Errorf("%s is not a web form: %v", name, err)
		}
	}
}

func TestWebFormsNeverReplaceAHandWrittenFile(t *testing.T) {
	root := t.TempDir()
	if out, err := runRoot(t, "templates", "forms", "--root", root); err != nil || !strings.Contains(out, "would write .github/ISSUE_TEMPLATE/epic.yml") {
		t.Fatalf("preview: %v %s", err, out)
	}
	for range 2 {
		if out, err := runRoot(t, "templates", "forms", "--write", "--root", root); err != nil {
			t.Fatalf("write: %v %s", err, out)
		}
	}
	own := filepath.Join(root, ".github", "ISSUE_TEMPLATE", "task.yml")
	if err := os.WriteFile(own, []byte("name: ours\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runRoot(t, "templates", "forms", "--write", "--root", root); err == nil || !strings.Contains(err.Error(), "not overwritten") {
		t.Fatalf("a hand-written form: %v", err)
	}
}
