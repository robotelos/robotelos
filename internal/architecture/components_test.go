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
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/robotelos/robotelos/internal/repo"
)

// componentsFile is the declarative description of the package layout.
const componentsFile = "components.yaml"

// minComponentFiles is a floor (about 80 % of today's count) on the non-test Go
// files the component check parses, so a broken walk cannot pass silently.
const minComponentFiles = 520

type component struct {
	Name      string   `yaml:"name"`
	Paths     []string `yaml:"paths"`
	MayImport []string `yaml:"mayImport"`
}

type exception struct {
	From   string `yaml:"from"`
	To     string `yaml:"to"`
	Reason string `yaml:"reason"`
	Since  string `yaml:"since"`
}

type componentConfig struct {
	Components []component `yaml:"components"`
	Exceptions []exception `yaml:"exceptions"`
}

func loadComponentConfig(path string) (*componentConfig, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer func() { _ = f.Close() }()
	dec := yaml.NewDecoder(f)
	dec.KnownFields(true)
	var cfg componentConfig
	if err := dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}
	return &cfg, nil
}

// componentReport is the result of checking a tree against a config.
type componentReport struct {
	Files            int
	Packages         []string // module-relative directories with at least one non-test Go file
	Violations       []string
	Unassigned       []string
	UnusedPaths      []string
	ConfigErrors     []string
	UnusedExceptions []string
	UnusedMayImport  []string
}

// matchComponent returns the component with the longest path prefix that
// contains the module-relative directory rel, or "" if there is none.
func matchComponent(cfg *componentConfig, rel string) string {
	best, bestLen := "", -1
	for _, c := range cfg.Components {
		for _, p := range c.Paths {
			if (rel == p || strings.HasPrefix(rel, p+"/")) && len(p) > bestLen {
				best, bestLen = c.Name, len(p)
			}
		}
	}
	return best
}

// listPackages returns the module-relative directories under root that hold a
// non-test Go file, with those files (slash paths relative to root).
func listPackages(root string) (map[string][]string, error) {
	pkgs := map[string][]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if path != root && (strings.HasPrefix(name, ".") || name == "testdata" || name == "node_modules") {
				return filepath.SkipDir
			}
			// A directory with its own go.mod is a nested module, outside this graph.
			if _, statErr := os.Stat(filepath.Join(path, "go.mod")); path != root && statErr == nil {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return fmt.Errorf("relative path of %s: %w", path, err)
		}
		rel = filepath.ToSlash(rel)
		dir := "."
		if i := strings.LastIndex(rel, "/"); i >= 0 {
			dir = rel[:i]
		}
		pkgs[dir] = append(pkgs[dir], rel)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walk %s: %w", root, err)
	}
	return pkgs, nil
}

func sortedMapKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// checkComponents parses the non-test Go files under root and checks their
// module imports against cfg. Parse and walk failures are returned as errors.
func checkComponents(root string, cfg *componentConfig) (*componentReport, error) {
	pkgs, err := listPackages(root)
	if err != nil {
		return nil, fmt.Errorf("walk %s: %w", root, err)
	}
	rep := &componentReport{Packages: sortedMapKeys(pkgs)}

	names := map[string]bool{}
	pathOwner := map[string]string{}
	for _, c := range cfg.Components {
		if c.Name == "" {
			rep.ConfigErrors = append(rep.ConfigErrors, "a component has no name")
		}
		if names[c.Name] {
			rep.ConfigErrors = append(rep.ConfigErrors, fmt.Sprintf("component %q is declared twice", c.Name))
		}
		names[c.Name] = true
		for _, p := range c.Paths {
			if other, ok := pathOwner[p]; ok {
				rep.ConfigErrors = append(rep.ConfigErrors, fmt.Sprintf("path %q is claimed by components %q and %q", p, other, c.Name))
			}
			pathOwner[p] = c.Name
		}
	}
	for _, c := range cfg.Components {
		for _, m := range c.MayImport {
			if !names[m] {
				rep.ConfigErrors = append(rep.ConfigErrors, fmt.Sprintf("component %q: mayImport names unknown component %q", c.Name, m))
			}
		}
	}
	for _, e := range cfg.Exceptions {
		if !names[e.From] {
			rep.ConfigErrors = append(rep.ConfigErrors, fmt.Sprintf("exception %s -> %s: unknown component %q in from", e.From, e.To, e.From))
		}
		if !names[e.To] {
			if _, ok := pkgs[e.To]; !ok {
				rep.ConfigErrors = append(rep.ConfigErrors, fmt.Sprintf("exception %s -> %s: to is neither a component nor an existing package", e.From, e.To))
			}
		}
		if e.Reason == "" || e.Since == "" {
			rep.ConfigErrors = append(rep.ConfigErrors, fmt.Sprintf("exception %s -> %s: reason and since are required", e.From, e.To))
		}
	}

	// Every package directory belongs to a component; every component path matches one.
	for _, dir := range rep.Packages {
		if matchComponent(cfg, dir) == "" {
			rep.Unassigned = append(rep.Unassigned, dir)
		}
	}
	for _, c := range cfg.Components {
		for _, p := range c.Paths {
			found := false
			for _, dir := range rep.Packages {
				if dir == p || strings.HasPrefix(dir, p+"/") {
					found = true
					break
				}
			}
			if !found {
				rep.UnusedPaths = append(rep.UnusedPaths, fmt.Sprintf("%s (component %s)", p, c.Name))
			}
		}
	}

	mayImport := map[string]map[string]bool{}
	for _, c := range cfg.Components {
		set := map[string]bool{}
		for _, m := range c.MayImport {
			set[m] = true
		}
		mayImport[c.Name] = set
	}
	usedMay := map[string]bool{}
	usedExc := make([]bool, len(cfg.Exceptions))

	fset := token.NewFileSet()
	for _, dir := range rep.Packages {
		from := matchComponent(cfg, dir)
		for _, file := range pkgs[dir] {
			f, err := parser.ParseFile(fset, filepath.Join(root, filepath.FromSlash(file)), nil, parser.ImportsOnly)
			if err != nil {
				return nil, fmt.Errorf("parse %s: %w", file, err)
			}
			rep.Files++
			for _, imp := range f.Imports {
				p, err := strconv.Unquote(imp.Path.Value)
				if err != nil || !strings.HasPrefix(p, modulePath) {
					continue
				}
				rel := strings.TrimPrefix(p, modulePath)
				to := matchComponent(cfg, rel)
				if to == "" {
					rep.Unassigned = append(rep.Unassigned, fmt.Sprintf("%s (imported by %s)", rel, file))
					continue
				}
				if from == "" || to == from {
					continue
				}
				if mayImport[from][to] {
					usedMay[from+" -> "+to] = true
					continue
				}
				covered := false
				for i, e := range cfg.Exceptions {
					if e.From == from && (e.To == to || e.To == rel) {
						usedExc[i] = true
						covered = true
					}
				}
				if !covered {
					rep.Violations = append(rep.Violations, fmt.Sprintf("%s imports %s: component %s must not depend on %s", file, p, from, to))
				}
			}
		}
	}

	for i, e := range cfg.Exceptions {
		if !usedExc[i] {
			rep.UnusedExceptions = append(rep.UnusedExceptions, fmt.Sprintf("%s -> %s (since %s)", e.From, e.To, e.Since))
		}
	}
	for _, c := range cfg.Components {
		for _, m := range c.MayImport {
			if !usedMay[c.Name+" -> "+m] {
				rep.UnusedMayImport = append(rep.UnusedMayImport, c.Name+" -> "+m)
			}
		}
	}
	sort.Strings(rep.Violations)
	return rep, nil
}

func reportList(t *testing.T, what string, items []string) {
	t.Helper()
	for _, it := range items {
		t.Errorf("%s: %s", what, it)
	}
}

func TestComponentsDeclareTheDependencyGraph(t *testing.T) {
	root := repo.Path(t)
	cfg, err := loadComponentConfig(componentsFile)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := checkComponents(root, cfg)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("imports follow mayImport and exceptions", func(t *testing.T) {
		reportList(t, "violation", rep.Violations)
	})
	t.Run("every package belongs to a component", func(t *testing.T) {
		reportList(t, "no component owns", rep.Unassigned)
	})
	t.Run("every component path matches a package", func(t *testing.T) {
		reportList(t, "path matches no package", rep.UnusedPaths)
	})
	t.Run("names and exceptions are well formed", func(t *testing.T) {
		reportList(t, "config", rep.ConfigErrors)
	})
	t.Run("no unused exception or mayImport entry", func(t *testing.T) {
		reportList(t, "exception no import needs (remove it)", rep.UnusedExceptions)
		reportList(t, "mayImport entry no import uses (remove it)", rep.UnusedMayImport)
	})
	t.Run("enough files were checked", func(t *testing.T) {
		if rep.Files < minComponentFiles {
			t.Errorf("only %d non-test Go files were checked, want at least %d; the walk is not looking at the repository", rep.Files, minComponentFiles)
		}
	})
	t.Run("depguard rules refer to existing code", func(t *testing.T) {
		reportList(t, "depguard", checkDepguardTargets(t, root, rep.Packages))
	})
	t.Run("release test refers to existing directories", func(t *testing.T) {
		reportList(t, "release_test.go", checkReleaseTestPaths(t, root))
	})
}

type depguardConfig struct {
	Linters struct {
		Settings struct {
			Depguard struct {
				Rules map[string]struct {
					Files []string `yaml:"files"`
					Allow []string `yaml:"allow"`
					Deny  []struct {
						Pkg string `yaml:"pkg"`
					} `yaml:"deny"`
				} `yaml:"rules"`
			} `yaml:"depguard"`
		} `yaml:"settings"`
	} `yaml:"linters"`
}

// hasPackageUnder reports whether a package directory equals prefix or lies below it.
func hasPackageUnder(pkgs []string, prefix string, exact bool) bool {
	prefix = strings.TrimSuffix(prefix, "/")
	for _, d := range pkgs {
		if d == prefix || (!exact && strings.HasPrefix(d, prefix+"/")) {
			return true
		}
	}
	return false
}

// checkDepguardTargets verifies that every file glob and module package in the
// Depguard rules still matches code, so a rename cannot leave a rule dead.
func checkDepguardTargets(t *testing.T, root string, pkgs []string) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, ".golangci.yml"))
	if err != nil {
		t.Fatalf("read .golangci.yml: %v", err)
	}
	var cfg depguardConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("decode .golangci.yml: %v", err)
	}
	rules := cfg.Linters.Settings.Depguard.Rules
	if len(rules) == 0 {
		return []string{"no depguard rules found in .golangci.yml"}
	}
	var problems []string
	for _, name := range sortedMapKeys(rules) {
		r := rules[name]
		for _, g := range r.Files {
			if g == "$all" || g == "$test" || strings.HasPrefix(g, "!") {
				continue
			}
			dir := strings.TrimSuffix(strings.TrimPrefix(g, "**/"), "/**.go")
			if dir == g || strings.ContainsAny(dir, "*") {
				problems = append(problems, fmt.Sprintf("rule %s: glob %q has an unsupported shape", name, g))
				continue
			}
			if !hasPackageUnder(pkgs, dir, false) {
				problems = append(problems, fmt.Sprintf("rule %s: glob %q matches no package", name, g))
			}
		}
		var entries []string
		entries = append(entries, r.Allow...)
		for _, d := range r.Deny {
			entries = append(entries, d.Pkg)
		}
		for _, e := range entries {
			if !strings.HasPrefix(e, modulePath) {
				continue
			}
			rel := strings.TrimPrefix(e, modulePath)
			exact := strings.HasSuffix(rel, "$")
			rel = strings.TrimSuffix(rel, "$")
			if !hasPackageUnder(pkgs, rel, exact) {
				problems = append(problems, fmt.Sprintf("rule %s: package %q matches no package", name, e))
			}
		}
	}
	return problems
}

var releaseTestPath = regexp.MustCompile(`modulePath\s*\+\s*"([^"]+)"`)

// checkReleaseTestPaths verifies that every modulePath+"..." literal in
// release_test.go names an existing directory.
func checkReleaseTestPaths(t *testing.T, root string) []string {
	t.Helper()
	src, err := os.ReadFile(filepath.Join(root, "internal", "architecture", "release_test.go"))
	if err != nil {
		t.Fatalf("read release_test.go: %v", err)
	}
	matches := releaseTestPath.FindAllStringSubmatch(string(src), -1)
	if len(matches) == 0 {
		return []string{"no modulePath literals found; the pattern no longer matches the file"}
	}
	var problems []string
	for _, m := range matches {
		dir := filepath.Join(root, filepath.FromSlash(strings.TrimSuffix(m[1], "/")))
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			problems = append(problems, fmt.Sprintf("%q is not a directory", m[1]))
		}
	}
	return problems
}

// fixture writes a tiny module tree into a temporary directory.
func fixture(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for rel, imports := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		var src strings.Builder
		src.WriteString("package x\n")
		for imp := range strings.FieldsSeq(imports) {
			src.WriteString("import _ \"" + modulePath + imp + "\"\n")
		}
		if err := os.WriteFile(path, []byte(src.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestCheckComponentsReportsAForbiddenImport(t *testing.T) {
	root := fixture(t, map[string]string{"a/a.go": "b", "b/b.go": ""})
	cfg := &componentConfig{Components: []component{
		{Name: "A", Paths: []string{"a"}},
		{Name: "B", Paths: []string{"b"}},
	}}
	rep, err := checkComponents(root, cfg)
	if err != nil {
		t.Fatal(err)
	}
	want := "a/a.go imports " + modulePath + "b: component A must not depend on B"
	if len(rep.Violations) != 1 || rep.Violations[0] != want {
		t.Fatalf("violations = %q, want [%q]", rep.Violations, want)
	}
	cfg.Components[0].MayImport = []string{"B"}
	rep, err = checkComponents(root, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Violations) != 0 || len(rep.UnusedMayImport) != 0 {
		t.Fatalf("an allowed import must pass cleanly: %+v", rep)
	}
}

func TestCheckComponentsReportsAnUnassignedDirectory(t *testing.T) {
	root := fixture(t, map[string]string{"a/a.go": "", "orphan/o.go": ""})
	cfg := &componentConfig{Components: []component{{Name: "A", Paths: []string{"a"}}}}
	rep, err := checkComponents(root, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Unassigned) != 1 || rep.Unassigned[0] != "orphan" {
		t.Fatalf("unassigned = %q, want [orphan]", rep.Unassigned)
	}
}

func TestCheckComponentsReportsUnusedEntries(t *testing.T) {
	root := fixture(t, map[string]string{"a/a.go": "", "b/b.go": ""})
	cfg := &componentConfig{
		Components: []component{
			{Name: "A", Paths: []string{"a"}, MayImport: []string{"B"}},
			{Name: "B", Paths: []string{"b", "gone"}},
		},
		Exceptions: []exception{{From: "A", To: "B", Reason: "r", Since: "2026-12-04"}},
	}
	rep, err := checkComponents(root, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.UnusedExceptions) != 1 {
		t.Errorf("unused exceptions = %q, want one", rep.UnusedExceptions)
	}
	if len(rep.UnusedMayImport) != 1 || rep.UnusedMayImport[0] != "A -> B" {
		t.Errorf("unused mayImport = %q, want [A -> B]", rep.UnusedMayImport)
	}
	if len(rep.UnusedPaths) != 1 || !strings.HasPrefix(rep.UnusedPaths[0], "gone") {
		t.Errorf("unused paths = %q, want [gone ...]", rep.UnusedPaths)
	}
}

func TestCheckComponentsExceptionByPackagePathIsExact(t *testing.T) {
	root := fixture(t, map[string]string{
		"a/a.go":       "b/x b/x/sub",
		"b/x/x.go":     "",
		"b/x/sub/s.go": "",
	})
	cfg := &componentConfig{
		Components: []component{
			{Name: "A", Paths: []string{"a"}},
			{Name: "B", Paths: []string{"b"}},
		},
		Exceptions: []exception{{From: "A", To: "b/x", Reason: "r", Since: "2026-12-04"}},
	}
	rep, err := checkComponents(root, cfg)
	if err != nil {
		t.Fatal(err)
	}
	want := "a/a.go imports " + modulePath + "b/x/sub: component A must not depend on B"
	if len(rep.Violations) != 1 || rep.Violations[0] != want {
		t.Fatalf("violations = %q, want only the subpackage [%q]", rep.Violations, want)
	}
	if len(rep.UnusedExceptions) != 0 || len(rep.ConfigErrors) != 0 {
		t.Fatalf("the exception is used and valid: %+v", rep)
	}
}

func TestCheckComponentsLongestPrefixWins(t *testing.T) {
	root := fixture(t, map[string]string{"r/r.go": "", "r/sub/s.go": "r"})
	cfg := &componentConfig{Components: []component{
		{Name: "R", Paths: []string{"r"}},
		{Name: "S", Paths: []string{"r/sub"}},
	}}
	rep, err := checkComponents(root, cfg)
	if err != nil {
		t.Fatal(err)
	}
	want := "r/sub/s.go imports " + modulePath + "r: component S must not depend on R"
	if len(rep.Violations) != 1 || rep.Violations[0] != want {
		t.Fatalf("violations = %q, want [%q]", rep.Violations, want)
	}
}

func TestCheckComponentsReportsConfigErrors(t *testing.T) {
	root := fixture(t, map[string]string{"a/a.go": "", "b/b.go": ""})
	cfg := &componentConfig{
		Components: []component{
			{Name: "A", Paths: []string{"a"}, MayImport: []string{"Ghost"}},
			{Name: "A", Paths: []string{"b"}},
		},
		Exceptions: []exception{
			{From: "Nobody", To: "A", Reason: "r", Since: "2026-12-04"},
			{From: "A", To: "no/such/package", Reason: "r", Since: "2026-12-04"},
			{From: "A", To: "A", Reason: "only a reason"},
			{From: "A", To: "A", Since: "2026-12-04"},
		},
	}
	rep, err := checkComponents(root, cfg)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(rep.ConfigErrors, "\n")
	for _, want := range []string{
		`component "A" is declared twice`,
		`mayImport names unknown component "Ghost"`,
		`unknown component "Nobody" in from`,
		"to is neither a component nor an existing package",
		"reason and since are required",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("config errors do not mention %q:\n%s", want, joined)
		}
	}
}

func TestCheckDepguardTargetsReportsRulesThatMatchNothing(t *testing.T) {
	const golangci = `linters:
  settings:
    depguard:
      rules:
        r:
          files:
            - '**/gone/**.go'
            - '**/a/**.go'
            - '!$test'
          allow:
            - github.com/robotelos/robotelos/a/sub$
            - github.com/robotelos/robotelos/a/gone$
          deny:
            - pkg: github.com/robotelos/robotelos/vanished/
              desc: x
            - pkg: github.com/jackc/pgx/
              desc: third party entries are not checked
`
	root := fixture(t, map[string]string{"a/a.go": "", "a/sub/s.go": ""})
	if err := os.WriteFile(filepath.Join(root, ".golangci.yml"), []byte(golangci), 0o644); err != nil {
		t.Fatal(err)
	}
	rep, err := checkComponents(root, &componentConfig{Components: []component{{Name: "A", Paths: []string{"a"}}}})
	if err != nil {
		t.Fatal(err)
	}
	problems := checkDepguardTargets(t, root, rep.Packages)
	if len(problems) != 3 {
		t.Fatalf("problems = %q, want the dead glob, the dead allow entry and the dead deny entry only", problems)
	}
	if !strings.Contains(problems[0], `glob "**/gone/**.go" matches no package`) || !strings.Contains(problems[1], "a/gone") || !strings.Contains(problems[2], "vanished") {
		t.Fatalf("problems = %q", problems)
	}
}

func TestCheckReleaseTestPathsReportsAMissingDirectory(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "internal", "architecture"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "present"), 0o755); err != nil {
		t.Fatal(err)
	}
	src := "package architecture\nvar _ = []string{modulePath + \"present\", modulePath + \"absent/\"}\n"
	if err := os.WriteFile(filepath.Join(root, "internal", "architecture", "release_test.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	problems := checkReleaseTestPaths(t, root)
	if len(problems) != 1 || !strings.Contains(problems[0], "absent/") {
		t.Fatalf("problems = %q, want only absent/", problems)
	}
}

func TestListPackagesSkipsNestedModules(t *testing.T) {
	root := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/root\n")
	write("internal/a/a.go", "package a\n")
	write("spikes/s/go.mod", "module example.com/spike\n")
	write("spikes/s/main.go", "package main\n")
	write("spikes/s/sub/sub.go", "package sub\n")

	pkgs, err := listPackages(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := pkgs["internal/a"]; !ok {
		t.Errorf("root module package missing: %v", sortedMapKeys(pkgs))
	}
	for dir := range pkgs {
		if strings.HasPrefix(dir, "spikes") {
			t.Errorf("nested module package %q must be skipped", dir)
		}
	}
}
