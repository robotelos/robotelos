// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/robotelos/robotelos/internal/repo"
)

const mainsFile = "mains.yaml"

type toolingMain struct {
	Path   string `yaml:"path"`
	Reason string `yaml:"reason"`
}

type mainsConfig struct {
	Tooling []toolingMain `yaml:"tooling"`
}

func loadMainsConfig(path string) (*mainsConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var cfg mainsConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return &cfg, nil
}

var mainsSkipDirs = map[string]bool{
	"node_modules": true, ".git": true, "vendor": true, ".worktrees": true, "testdata": true,
}

// skipMainsDir reports whether the walk leaves a directory out: dot and
// underscore directories (other worktrees, caches), listed names, and any
// directory that is its own Go module.
func skipMainsDir(path, name string) bool {
	if mainsSkipDirs[name] || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
		return true
	}
	_, err := os.Stat(filepath.Join(path, "go.mod"))
	return err == nil
}

// checkMains walks root and returns one problem per violation of the placement
// rules: a main belongs in cmd/<name> or in the tooling list.
func checkMains(root string, cfg *mainsConfig) ([]string, error) {
	mainDirs := map[string]bool{}
	cmdDirs := map[string]bool{}
	var problems []string
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if p != root && skipMainsDir(p, d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if rel == "cmd/README.md" {
			return nil
		}
		inCmd := strings.HasPrefix(rel, "cmd/")
		if !strings.HasSuffix(rel, ".go") {
			if inCmd && strings.Count(rel, "/") == 1 {
				problems = append(problems, "cmd/ holds a loose file: "+rel)
			}
			return nil
		}
		dir := filepath.ToSlash(filepath.Dir(rel))
		if inCmd && strings.Count(rel, "/") == 1 {
			problems = append(problems, "cmd/ holds a loose file: "+rel)
			return nil
		}
		isTest := strings.HasSuffix(rel, "_test.go")
		f, err := parser.ParseFile(fset, p, nil, parser.PackageClauseOnly)
		if err != nil {
			return fmt.Errorf("parse %s: %w", rel, err)
		}
		name := f.Name.Name
		if isTest && strings.HasSuffix(name, "_test") {
			name = strings.TrimSuffix(name, "_test")
		}
		if inCmd {
			cmdDirs[dir] = true
			if name != "main" {
				problems = append(problems, fmt.Sprintf("cmd/ holds a non-main Go file: %s (package %s)", rel, f.Name.Name))
			}
			if strings.Count(rel, "/") > 2 {
				problems = append(problems, "cmd/ nests deeper than cmd/<name>: "+rel)
			}
		}
		if name == "main" && !isTest {
			mainDirs[dir] = true
		}
		if !isTest {
			imps, err := parser.ParseFile(fset, p, nil, parser.ImportsOnly)
			if err != nil {
				return fmt.Errorf("parse imports %s: %w", rel, err)
			}
			for _, imp := range imps.Imports {
				path, _ := strconv.Unquote(imp.Path.Value)
				if rest, ok := strings.CutPrefix(path, modulePath+"/"); ok &&
					(strings.HasPrefix(rest, "cmd/") || strings.Contains(rest, "/cmd/")) {
					problems = append(problems, fmt.Sprintf("%s imports a cmd package: %s", rel, path))
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walk %s: %w", root, err)
	}
	tooling := map[string]bool{}
	for _, t := range cfg.Tooling {
		tooling[t.Path] = true
		if t.Reason == "" {
			problems = append(problems, "mains.yaml entry has no reason: "+t.Path)
		}
		if strings.HasPrefix(t.Path, "cmd/") {
			problems = append(problems, "mains.yaml lists a path under cmd/: "+t.Path)
		}
		if !mainDirs[t.Path] {
			problems = append(problems, "stale mains.yaml entry (no package main there): "+t.Path)
		}
	}
	for dir := range mainDirs {
		parts := strings.Split(dir, "/")
		if len(parts) == 2 && parts[0] == "cmd" {
			continue
		}
		if !tooling[dir] {
			problems = append(problems, "package main outside cmd/<name> and not in mains.yaml: "+dir)
		}
	}
	slices.Sort(problems)
	return slices.Compact(problems), nil
}

func TestMainsLiveInCmdOrAreListedAsTooling(t *testing.T) {
	root, err := repo.Root()
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := loadMainsConfig(mainsFile)
	if err != nil {
		t.Fatal(err)
	}
	problems, err := checkMains(root, cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		t.Error(p)
	}
}

func mainsFixture(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for rel, src := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func requireProblem(t *testing.T, problems []string, want string) {
	t.Helper()
	for _, p := range problems {
		if strings.Contains(p, want) {
			return
		}
	}
	t.Fatalf("no problem mentions %q; got %v", want, problems)
}

func TestCheckMainsReportsAMisplacedMain(t *testing.T) {
	root := mainsFixture(t, map[string]string{"runtime/cmd/tool/main.go": "package main\n"})
	problems, err := checkMains(root, &mainsConfig{})
	if err != nil {
		t.Fatal(err)
	}
	requireProblem(t, problems, "runtime/cmd/tool")
}

func TestCheckMainsReportsAStaleEntry(t *testing.T) {
	root := mainsFixture(t, map[string]string{"cmd/a/main.go": "package main\n"})
	cfg := &mainsConfig{Tooling: []toolingMain{{Path: "scripts/gone", Reason: "x"}}}
	problems, err := checkMains(root, cfg)
	if err != nil {
		t.Fatal(err)
	}
	requireProblem(t, problems, "stale mains.yaml entry")
}

func TestCheckMainsReportsNonMainAndLooseFilesInCmd(t *testing.T) {
	root := mainsFixture(t, map[string]string{
		"cmd/a/main.go": "package main\n",
		"cmd/b/lib.go":  "package b\n",
		"cmd/loose.go":  "package main\n",
		"cmd/notes.txt": "x",
		"cmd/README.md": "ok",
		"cmd/a/x/y.go":  "package main\n",
	})
	problems, err := checkMains(root, &mainsConfig{})
	if err != nil {
		t.Fatal(err)
	}
	requireProblem(t, problems, "cmd/b/lib.go")
	requireProblem(t, problems, "cmd/loose.go")
	requireProblem(t, problems, "cmd/notes.txt")
	requireProblem(t, problems, "cmd/a/x/y.go")
}

func TestCheckMainsReportsAnImportOfACmdPackage(t *testing.T) {
	root := mainsFixture(t, map[string]string{
		"cmd/a/main.go": "package main\n",
		"lib/lib.go":    "package lib\nimport _ \"" + modulePath + "/cmd/a\"\n",
	})
	problems, err := checkMains(root, &mainsConfig{})
	if err != nil {
		t.Fatal(err)
	}
	requireProblem(t, problems, "imports a cmd package")
}

func TestCheckMainsPassesACleanTree(t *testing.T) {
	root := mainsFixture(t, map[string]string{
		"cmd/a/main.go":        "package main\n",
		"cmd/a/main_test.go":   "package main_test\n",
		"cmd/README.md":        "ok",
		"scripts/tool/main.go": "package main\n",
		"lib/lib.go":           "package lib\n",
		"node_modules/x/m.go":  "package main\n",
		"lib/testdata/m.go":    "package main\n",
		// another worktree, an underscore directory and a nested module are not this tree
		".claude/worktrees/w1/tool/main.go": "package main\n",
		"_scratch/m/main.go":                "package main\n",
		"nested/go.mod":                     "module nested\n",
		"nested/x/main.go":                  "package main\n",
	})
	cfg := &mainsConfig{Tooling: []toolingMain{{Path: "scripts/tool", Reason: "build tool"}}}
	problems, err := checkMains(root, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) != 0 {
		t.Fatalf("clean tree reported %v", problems)
	}
}
