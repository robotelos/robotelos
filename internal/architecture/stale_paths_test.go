// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/internal/repo"
)

// The stale-path guard (robotelos/robotelos#690, step 0). Before packages move, a path that the build, CI or a test of this
// package names must fail a test when it points nowhere, instead of making a check pass silently.
//
// What is guarded:
//   - every modulePath + "..." literal (also internalPath, dataplanePath, controlplanePath + "...") and every string literal
//     that starts with the module path, in the tests of this package, new tests included: it must name a directory;
//   - guardedPaths below: the other paths of these tests that do not fail on their own when they are gone;
//   - the override and exclude patterns of .testcoverage.yml: each must match a package directory or a Go file;
//   - the Makefile and the workflows: package arguments (./a/b, ./x/...), module-qualified package paths, the patterns of
//     $(filter ...) over a list of the Makefile, and the paths filters of the workflows.
//
// What is not: a bare literal path that a later test adds outside these forms stays unguarded until it is added to
// guardedPaths; a new prefix constant (fooPath = modulePath + "foo/") that is not added to the prefixes map of
// goLiteralPathProblems, and the literals appended to it; file arguments such as ./scripts/x.ps1; steps that run in a
// checkout of another repository.

// guardedPath is one repository path that a test of this package names, and that test does not fail when the path is gone.
// path is a slash path relative to the repository root: "./x" names the package x, "./x/..." or "x/..." the packages below
// x, a trailing slash a directory, anything else a file or a directory. source, when set, is the test file that holds the
// same literal, so that the copy here cannot drift from it.
type guardedPath struct {
	path, source string
}

// guardedPaths are the inline literals that cannot take their value from here without restructuring a shared test.
var guardedPaths = []guardedPath{
	// go list -deps with a pattern that matches nothing only warns.
	{"./client/...", "release_test.go"},
}

// allGuardedPaths is guardedPaths together with the paths that tests of this package declare in variables and constants.
func allGuardedPaths() []guardedPath {
	out := slices.Clone(guardedPaths)
	for _, p := range controlPlaneAndCLIPatterns {
		out = append(out, guardedPath{path: p})
	}
	out = append(out, guardedPath{path: mockToolingMain + "/"})
	out = append(out, guardedPath{path: fleetSecretsTree})
	for _, p := range historicalRecords {
		out = append(out, guardedPath{path: p})
	}
	// The banned top-level directories of TestTopLevelPackagesRespectDependencyDirection: a banned name that is gone
	// bans nothing. (The keys are walked, so a missing key fails there.)
	seen := map[string]bool{}
	for _, banned := range forbidden {
		for _, b := range banned {
			if !seen[b] {
				seen[b] = true
				out = append(out, guardedPath{path: b + "/"})
			}
		}
	}
	return out
}

// guardSourceSizes is the number of entries of each source of the guarded table and of the other path lists this guard
// checks, each inner list of forbidden by its own key, so that an emptied source fails instead of guarding nothing.
func guardSourceSizes() map[string]int {
	sizes := map[string]int{
		"guardedPaths":               len(guardedPaths),
		"controlPlaneAndCLIPatterns": len(controlPlaneAndCLIPatterns),
		"mockToolingMain":            len(mockToolingMain),
		"historicalRecords":          len(historicalRecords),
		"forbidden":                  len(forbidden),
		"retiredDeployPaths":         len(retiredDeployPaths),
		"forbiddenInCLI":             len(forbiddenInCLI),
	}
	for k, banned := range forbidden {
		sizes["forbidden["+k+"]"] = len(banned)
	}
	return sizes
}

// minGoLiteralsChecked is the floor of the module-path literals that goLiteralPathProblems checks in this package.
// It checked 98 when it was set.
const minGoLiteralsChecked = 90

// deliberatelyAbsent are paths that must not exist; no guarded path may name one.
func deliberatelyAbsent() []string {
	return slices.Clone(retiredDeployPaths)
}

// TestPathsOfTheArchitectureTestsExist checks the module-path literals of every test of this package, new ones included.
func TestPathsOfTheArchitectureTestsExist(t *testing.T) {
	tree := repositoryTree(t)
	sources := architectureTestSources(t)
	files := map[string][]byte{}
	for name, src := range sources {
		files[name] = []byte(src)
	}
	problems, checked, unmatched, err := goLiteralPathProblems(files, tree)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		t.Error(p)
	}
	// The tests of this package name far more than this; a lower count means the reader no longer sees their literals.
	if checked < minGoLiteralsChecked {
		t.Errorf("only %d module-path literals of the tests of this package were checked, want at least %d", checked, minGoLiteralsChecked)
	}
	for _, k := range unmatched {
		t.Errorf("no test of this package appends a literal to %s: the guard of that prefix checks nothing; use it or drop it from the prefixes", k)
	}
	t.Logf("checked %d module-path literals", checked)
	for _, s := range emptyGuardSources(guardSourceSizes()) {
		t.Errorf("guard source %s is empty: it guards nothing", s)
	}
	for _, p := range guardedPathProblems(allGuardedPaths(), deliberatelyAbsent(), sources, tree) {
		t.Error(p)
	}
	// cli_server_link_test.go names the server trees the CLI must not link by their short names below runtime/internal or
	// runtime; a name that is in neither bans nothing.
	for _, f := range forbiddenInCLI {
		if !tree.dirs["runtime/internal/"+f] && !tree.dirs["runtime/"+f] {
			t.Errorf("forbiddenInCLI names %q, which is neither runtime/internal/%s nor runtime/%s", f, f, f)
		}
	}
}

func TestPathsOfTheCoverageConfigExist(t *testing.T) {
	tree := repositoryTree(t)
	data, err := os.ReadFile(repo.Path(t, ".testcoverage.yml"))
	if err != nil {
		t.Fatal(err)
	}
	problems, overrides, excludes, err := coverageConfigProblems(data, tree)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		t.Errorf(".testcoverage.yml: %s", p)
	}
	// .testcoverage.yml holds 25 overrides and 5 exclude paths; fewer means the reader no longer sees them. An override or
	// exclude that is removed on purpose lowers its floor here.
	if overrides < 25 {
		t.Errorf("only %d override entries of .testcoverage.yml were checked, want at least 25", overrides)
	}
	if excludes < 5 {
		t.Errorf("only %d exclude paths of .testcoverage.yml were checked, want at least 5", excludes)
	}
}

func TestPathsOfTheMakefileAndTheWorkflowsExist(t *testing.T) {
	tree := repositoryTree(t)
	data, err := os.ReadFile(repo.Path(t, "Makefile"))
	if err != nil {
		t.Fatal(err)
	}
	problems, checked := makefilePathProblems(string(data), tree)
	for _, p := range problems {
		t.Error(p)
	}
	// The Makefile names far more than this; a lower count means the reader no longer sees its arguments.
	if checked < 80 {
		t.Errorf("only %d package arguments and filter patterns of the Makefile were checked", checked)
	}
	workflows, err := filepath.Glob(repo.Path(t, ".github", "workflows", "*.y*ml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(workflows) < 5 {
		t.Fatalf("found %d workflows: the glob is not looking at .github/workflows", len(workflows))
	}
	total := 0
	for _, wf := range workflows {
		data, err := os.ReadFile(wf)
		if err != nil {
			t.Fatal(err)
		}
		problems, checked, err := workflowPathProblems(filepath.Base(wf), data, tree)
		if err != nil {
			t.Fatal(err)
		}
		total += checked
		for _, p := range problems {
			t.Error(p)
		}
	}
	if total < 50 {
		t.Errorf("only %d paths filters and package arguments of the workflows were checked", total)
	}
	t.Logf("checked %d entries of the Makefile and %d of the workflows", checked, total)
}

// architectureTestSources returns the Go test files of this package by name.
func architectureTestSources(t *testing.T) map[string]string {
	t.Helper()
	names, err := filepath.Glob(repo.Path(t, "internal", "architecture", "*_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, n := range names {
		data, err := os.ReadFile(n)
		if err != nil {
			t.Fatal(err)
		}
		out[filepath.Base(n)] = string(data)
	}
	if len(out) < 20 {
		t.Fatalf("found %d test files of this package", len(out))
	}
	return out
}

func TestStalePathCheckOfTheMakefile(t *testing.T) {
	tree := newRepoTree(stalePathFixture)
	for _, c := range []struct {
		name, text string
		want       []string
	}{
		{"package arguments", "test:\n\tgo test ./runtime/a ./runtime/gone\n", []string{"Makefile:2: ./runtime/gone"}},
		{"package patterns", "test:\n\tgo test ./runtime/... ./nothere/... ./...\n", []string{"Makefile:2: ./nothere/..."}},
		{"continued line", "test:\n\tgo test ./runtime/a \\\n\t\t./gone\n", []string{"Makefile:2: ./gone"}},
		{
			"strings that are no package argument", "X ?= npipe:////./pipe/docker_engine\nBENCHPKGS ?= ./protocol/server/\n" +
				"b-%:\n\tgo build ./cmd/$*\n\tpwsh ./scripts/x.ps1\n\tfor p in a; do go test \"./$$pkg\"; done\n", nil,
		},
		{"comments", "# go test ./gone\ntest: # ./gone2\n\ttrue\n", nil},
		{"cd moves the rest of the line", "e:\n\tcd operator && go test ./envtest ./gone\n", []string{"Makefile:2: ./gone"}},
		{"cd does not reach the next recipe line", "e:\n\tcd operator && true\n\tgo test ./envtest\n", []string{"Makefile:3: ./envtest"}},
		{"go -C", "v:\n\tgo -C voice test . ./agent/... ./x\n\t$(GO) -C \"$$mod\" test ./y\n", []string{"Makefile:2: ./x"}},
		{"-C ends with its command", "v:\n\tgo -C voice vet ./agent/...; go test ./agent/...\n", []string{"Makefile:2: ./agent/..."}},
		{
			"module-qualified package paths", "COVERAGE_ALONE ?= github.com/robotelos/robotelos/runtime/a\n" +
				"B ?= github.com/robotelos/robotelos/runtime/gone\nL = -X github.com/robotelos/robotelos/runtime/a.Version=1\n",
			[]string{"Makefile:2: github.com/robotelos/robotelos/runtime/gone"},
		},
		{
			"filter patterns", "T = .:runtime/a:F \\\n\t.:runtime/a/b:G\nx:\n\t$(call r,$(filter .:runtime/a% .:runtime/gone/%,$(T)))\n" +
				"y:\n\t$(call r,$(filter-out .:runtime/a/b:G,$(T)))\n",
			[]string{"Makefile:4: .:runtime/gone/%"},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, _ := makefilePathProblems(c.text, tree)
			requireProblemsStartWith(t, got, c.want)
		})
	}
}

func TestStalePathCheckOfAWorkflow(t *testing.T) {
	tree := newRepoTree(stalePathFixture)
	for _, c := range []struct {
		name, text string
		want       []string
	}{
		{
			"paths filters", "on:\n  pull_request:\n    paths: ['runtime/a/**', 'gone/**', '!scripts/*.ps1', 'voice/*.go']\n" +
				"  push:\n    paths-ignore: ['nothere.md']\njobs: {}\n",
			[]string{`w.yml: on.pull_request.paths: "gone/**"`, `w.yml: on.push.paths-ignore: "nothere.md"`},
		},
		{"event as a string", "on: push\njobs: {}\n", nil},
		{
			"run in the repository", "on: push\njobs:\n  j:\n    steps:\n      - uses: actions/checkout@v1\n" +
				"      - run: go test ./runtime/a ./gone\n", []string{`w.yml: job j, step 2: ./gone`},
		},
		{
			"cd lasts for the script", "on: push\njobs:\n  j:\n    steps:\n      - uses: actions/checkout@v1\n" +
				"      - name: s\n        run: |\n          cd voice\n          go test ./agent/...\n          go test ./gone\n",
			[]string{`w.yml: job j, step "s": ./gone`},
		},
		{
			"step working directory", "on: push\njobs:\n  j:\n    steps:\n      - uses: actions/checkout@v1\n" +
				"      - run: go test ./envtest ./gone\n        working-directory: operator\n",
			[]string{`w.yml: job j, step 2: ./gone`},
		},
		{
			"foreign checkout is skipped, own checkout is mapped",
			"on: push\njobs:\n  j:\n    defaults:\n      run:\n        working-directory: candidate\n    steps:\n" +
				"      - uses: actions/checkout@v1\n        with:\n          path: candidate\n          repository: other/repo\n" +
				"      - uses: actions/checkout@v1\n        with:\n          path: robotelos\n" +
				"      - run: go test ./sippy/...\n" +
				"      - run: go test ./runtime/a ./gone\n        working-directory: robotelos\n",
			[]string{`w.yml: job j, step 4: ./gone`},
		},
		{
			"a job without a checkout is skipped", "on: push\njobs:\n  j:\n    steps:\n      - run: go test ./gone\n", nil,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, _, err := workflowPathProblems("w.yml", []byte(c.text), tree)
			if err != nil {
				t.Fatal(err)
			}
			requireProblemsStartWith(t, got, c.want)
		})
	}
}

func TestStalePathCheckOfTheCoverageConfig(t *testing.T) {
	tree := newRepoTree(stalePathFixture)
	text := "override:\n  - path: ^runtime/a$\n    threshold: 1\n  - path: ^runtime/gone$\n    threshold: 1\n" +
		"exclude:\n  paths:\n    - \\.pb\\.go$\n    - (^|/)cmd(/|$)\n    - ^nothing/\n    - ^runtime/a/b(/|$)\n"
	got, overrides, excludes, err := coverageConfigProblems([]byte(text), tree)
	if err != nil {
		t.Fatal(err)
	}
	requireProblemsStartWith(t, got, []string{`override "^runtime/gone$"`, `exclude "^nothing/"`})
	if overrides != 2 || excludes != 4 {
		t.Errorf("counted %d overrides and %d excludes, want 2 and 4", overrides, excludes)
	}
	for _, c := range []struct {
		name, text string
		want       []string
	}{
		{"invalid pattern", "override:\n  - path: ^(a\n", []string{`override "^(a" is no valid pattern`}},
		// An empty pattern matches every candidate, so it would pass while checking nothing.
		{"empty override path", "override:\n  - path: ''\n    threshold: 1\n", []string{`override "" is empty`}},
		{"missing override path", "override:\n  - threshold: 1\n", []string{`override "" is empty`}},
		{"empty exclude path", "exclude:\n  paths:\n    - ''\n", []string{`exclude "" is empty`}},
		{"blank exclude path", "exclude:\n  paths:\n    - ' '\n", []string{`exclude " " is empty`}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, _, _, err := coverageConfigProblems([]byte(c.text), tree)
			if err != nil {
				t.Fatal(err)
			}
			requireProblemsStartWith(t, got, c.want)
		})
	}
}

func TestStalePathCheckOfGoLiterals(t *testing.T) {
	tree := newRepoTree(stalePathFixture)
	src := "package architecture\n" +
		"var a = modulePath + \"runtime/a\"\n" +
		"var b = modulePath + \"runtime/gone\"\n" +
		"const c = \"github.com/robotelos/robotelos/runtime/gone2\"\n" +
		"var d = []string{dataplanePath + \"x\", internalPath + \"y/\"}\n" +
		"var e = \"import _ \\\"\" + modulePath + \"/fixture\\\"\\n\"\n" +
		"var f = \"github.com/robotelos/robotelos/\"\n"
	other := "package architecture\nvar g = controlplanePath + \"c\"\n"
	got, checked, unmatched, err := goLiteralPathProblems(map[string][]byte{"x_test.go": []byte(src), "y_test.go": []byte(other)}, tree)
	if err != nil {
		t.Fatal(err)
	}
	requireProblemsStartWith(t, got, []string{
		`x_test.go:3: "runtime/gone"`, `x_test.go:4: "runtime/gone2"`, `x_test.go:5: "runtime/dataplane/x"`, `x_test.go:5: "runtime/internal/y"`,
		`y_test.go:2: "runtime/controlplane/c"`,
	})
	// a, b, c, d (two) and g; e appends to an expression, not to a prefix, and f names the root, so neither is counted.
	if checked != 6 {
		t.Errorf("checked %d literals, want 6", checked)
	}
	if len(unmatched) != 0 {
		t.Errorf("unmatched prefixes %q, want none: every prefix is used in one of the files", unmatched)
	}

	for _, c := range []struct {
		name string
		src  string
		want []string
	}{
		{"no prefix used", "package architecture\nvar f = \"github.com/robotelos/robotelos/\"\n", []string{"controlplanePath", "dataplanePath", "internalPath", "modulePath"}},
		{"one prefix used", "package architecture\nvar a = internalPath + \"i\"\n", []string{"controlplanePath", "dataplanePath", "modulePath"}},
		// A plain module-path literal does not use the modulePath prefix: only modulePath + "x" does.
		{"plain literal is no prefix use", "package architecture\nvar a = \"github.com/robotelos/robotelos/runtime/a\"\n", []string{"controlplanePath", "dataplanePath", "internalPath", "modulePath"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, _, unmatched, err := goLiteralPathProblems(map[string][]byte{"z_test.go": []byte(c.src)}, tree)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(unmatched, c.want) {
				t.Errorf("unmatched %q, want %q", unmatched, c.want)
			}
		})
	}
}

func TestStalePathCheckOfEmptyGuardSources(t *testing.T) {
	for _, c := range []struct {
		name  string
		sizes map[string]int
		want  []string
	}{
		{"none empty", map[string]int{"a": 1, "b": 2}, nil},
		{"one empty", map[string]int{"a": 1, "b": 0}, []string{"b"}},
		{"inner list empty", map[string]int{"forbidden": 2, "forbidden[x]": 0, "forbidden[y]": 3}, []string{"forbidden[x]"}},
		{"sorted", map[string]int{"z": 0, "a": 0}, []string{"a", "z"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := emptyGuardSources(c.sizes); !slices.Equal(got, c.want) {
				t.Errorf("empty sources %q, want %q", got, c.want)
			}
		})
	}
	// Every source the guard reads is in the sizes, each inner list of forbidden by its own key.
	sizes := guardSourceSizes()
	for _, k := range []string{"guardedPaths", "controlPlaneAndCLIPatterns", "mockToolingMain", "historicalRecords", "forbidden", "retiredDeployPaths", "forbiddenInCLI"} {
		if _, ok := sizes[k]; !ok {
			t.Errorf("guardSourceSizes has no %s", k)
		}
	}
	for k := range forbidden {
		if _, ok := sizes["forbidden["+k+"]"]; !ok {
			t.Errorf("guardSourceSizes has no forbidden[%s]", k)
		}
	}
}

func TestStalePathCheckOfTheGuardedTable(t *testing.T) {
	tree := newRepoTree(stalePathFixture)
	entries := []guardedPath{
		{path: "runtime/a"},
		{path: "./runtime/a"},
		{path: "./runtime/..."},
		{path: "scripts/x.ps1"},
		{path: "voice/"},
		{path: "./gone/..."},
		{path: "./scripts"},
		{path: "gone.md"},
		{path: "scripts/x.ps1/"},
		{path: "./runtime/a/b", source: "s_test.go"},
		{path: "./runtime/a", source: "missing_test.go"},
		{path: "deploy/old"},
	}
	sources := map[string]string{"s_test.go": `x := "./runtime/a/b"`}
	got := guardedPathProblems(entries, []string{"deploy/old", "runtime/a/b/b.go"}, sources, tree)
	requireProblemsStartWith(t, got, []string{
		`"./gone/..."`, `"./scripts"`, `"gone.md"`, `"scripts/x.ps1/"`, `"./runtime/a": missing_test.go`, `"deploy/old"`, `"runtime/a/b/b.go"`,
	})
}

var stalePathFixture = []string{
	"go.mod", "runtime/a/a.go", "runtime/a/b/b.go", "runtime/dataplane/d.go", "runtime/internal/i.go", "protocol/server/s.go",
	"scripts/x.ps1", "operator/envtest/e_test.go", "voice/agent/a.go", "voice/v.go", "cmd/robotelos/main.go", "api/x.pb.go",
	"runtime/a/testdata/t.go", "nested/go.mod", "nested/n/n.go",
}

// requireProblemsStartWith requires one problem per want, in order, each starting with its want.
func requireProblemsStartWith(t *testing.T, got, want []string) {
	t.Helper()
	ok := len(got) == len(want)
	for i := 0; ok && i < len(want); i++ {
		ok = strings.HasPrefix(got[i], want[i])
	}
	if !ok {
		t.Errorf("problems\n  %q\nwant ones starting with\n  %q", got, want)
	}
}
