// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"go.yaml.in/yaml/v3"
)

// The checks of the stale-path guard (stale_paths_test.go). Each is a pure function of a text and a repoTree, so the
// fixtures in stale_paths_test.go can show what each one flags and what it leaves alone.

// repoTree is what the stale-path checks look a path up in: every file of the repository as a slash path relative to its
// root, the directories that hold them, and the directories that hold a Go package of the root module.
type repoTree struct {
	files []string
	dirs  map[string]bool
	pkgs  map[string]bool
}

func newRepoTree(files []string) *repoTree {
	t := &repoTree{files: files, dirs: map[string]bool{"": true}, pkgs: map[string]bool{}}
	var modules []string // directories of nested modules, with a trailing slash
	for _, f := range files {
		if path.Base(f) == "go.mod" && f != "go.mod" {
			modules = append(modules, path.Dir(f)+"/")
		}
	}
	for _, f := range files {
		dir := slashDir(f)
		for d := dir; d != ""; d = slashDir(d) {
			t.dirs[d] = true
		}
		if strings.HasSuffix(f, ".go") && inRootModule(dir, modules) {
			t.pkgs[dir] = true
		}
	}
	return t
}

// slashDir is path.Dir with "" for the root.
func slashDir(p string) string {
	if d := path.Dir(p); d != "." {
		return d
	}
	return ""
}

// inRootModule reports whether a directory can hold a package of the root module: the go tool ignores testdata,
// node_modules and directories that start with a dot or an underscore, and a nested go.mod starts another module.
func inRootModule(dir string, modules []string) bool {
	for _, m := range modules {
		if strings.HasPrefix(dir+"/", m) {
			return false
		}
	}
	for seg := range strings.SplitSeq(dir, "/") {
		if seg == "testdata" || seg == "node_modules" || strings.HasPrefix(seg, ".") || strings.HasPrefix(seg, "_") {
			return false
		}
	}
	return true
}

func (t *repoTree) isPackage(dir string) bool { return t.pkgs[dir] }

func (t *repoTree) hasPackagesBelow(dir string) bool {
	if dir == "" {
		return len(t.pkgs) > 0
	}
	if t.pkgs[dir] {
		return true
	}
	for p := range t.pkgs {
		if strings.HasPrefix(p, dir+"/") {
			return true
		}
	}
	return false
}

func (t *repoTree) isFile(p string) bool { return slices.Contains(t.files, p) }

// globMatches reports whether a pattern of a workflow paths filter matches a file: * matches within one path element,
// ** across elements, ? one character.
func (t *repoTree) globMatches(pattern string) bool {
	re := globRegexp(pattern)
	return slices.ContainsFunc(t.files, re.MatchString)
}

func globRegexp(p string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(p); i++ {
		switch c := p[i]; {
		case c == '*' && i+1 < len(p) && p[i+1] == '*':
			i++
			if i+1 < len(p) && p[i+1] == '/' {
				i++
				b.WriteString("(?:.*/)?")
			} else {
				b.WriteString(".*")
			}
		case c == '*':
			b.WriteString("[^/]*")
		case c == '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	return regexp.MustCompile(b.String())
}

var (
	realTreeOnce sync.Once
	realTree     *repoTree
	realTreeErr  error
)

// repositoryTree walks the repository once per test binary.
func repositoryTree(t *testing.T) *repoTree {
	t.Helper()
	root := repoRoot(t)
	realTreeOnce.Do(func() {
		var files []string
		realTreeErr = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if n := d.Name(); p != root && (n == ".git" || n == "node_modules" || n == ".worktrees" || strings.HasPrefix(n, ".cache")) {
					return filepath.SkipDir
				}
				return nil
			}
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return fmt.Errorf("relative path of %s: %w", p, err)
			}
			files = append(files, filepath.ToSlash(rel))
			return nil
		})
		realTree = newRepoTree(files)
	})
	if realTreeErr != nil {
		t.Fatalf("walk the repository: %v", realTreeErr)
	}
	if len(realTree.pkgs) < 100 {
		t.Fatalf("only %d packages found: the walk is not looking at the repository", len(realTree.pkgs))
	}
	return realTree
}

// pathRef is one package argument of a shell command: raw as written, dir the directory it names, below for x/...
type pathRef struct {
	raw, dir string
	below    bool
	line     int
}

// logicalLines joins lines continued with a trailing backslash and returns each with the number of its first line.
func logicalLines(text string) (lines []string, numbers []int) {
	var cur strings.Builder
	start := 0
	for i, l := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if cur.Len() == 0 {
			start = i + 1
		}
		if s, ok := strings.CutSuffix(l, "\\"); ok {
			cur.WriteString(s + " ")
			continue
		}
		cur.WriteString(l)
		lines, numbers = append(lines, cur.String()), append(numbers, start)
		cur.Reset()
	}
	if cur.Len() > 0 {
		lines, numbers = append(lines, cur.String()), append(numbers, start)
	}
	return lines, numbers
}

// shellRefs returns the package arguments of a shell script that starts in dir ("" is the repository root). A cd moves the
// directory for the rest of the script, or of the line when perLine is set (each line of a make recipe is its own shell);
// go -C moves it for its own command. A directory the script cannot know (a variable, an absolute path) hides what follows.
func shellRefs(script, dir string, perLine bool) []pathRef {
	var refs []pathRef
	cwd, cwdKnown := dir, true
	lines, numbers := logicalLines(script)
	for n, line := range lines {
		if perLine {
			cwd, cwdKnown = dir, true
		}
		cmdDir, cmdKnown := cwd, cwdKnown
		fields := strings.Fields(line)
		for i := 0; i < len(fields); i++ {
			tok := fields[i]
			if strings.HasPrefix(tok, "#") {
				break
			}
			if tok == "&&" || tok == "||" || tok == ";" || tok == "|" {
				cmdDir, cmdKnown = cwd, cwdKnown
				continue
			}
			tok, end := strings.CutSuffix(tok, ";")
			word := strings.Trim(tok, `"'`)
			switch {
			case word == "cd" && i+1 < len(fields):
				i++
				target, e := strings.CutSuffix(fields[i], ";")
				end = end || e
				cwd, cwdKnown = moveDir(cwd, cwdKnown, strings.Trim(target, `"'`))
				cmdDir, cmdKnown = cwd, cwdKnown
			case word == "-C" && i > 0 && isGoCommand(fields[i-1]) && i+1 < len(fields):
				i++
				cmdDir, cmdKnown = moveDir(cwd, cwdKnown, strings.Trim(fields[i], `"'`))
			default:
				if ref, ok := packageArg(word, cmdDir, cmdKnown); ok {
					ref.line = numbers[n]
					refs = append(refs, ref)
				}
				if ref, ok := moduleArg(word); ok {
					ref.line = numbers[n]
					refs = append(refs, ref)
				}
			}
			if end {
				cmdDir, cmdKnown = cwd, cwdKnown
			}
		}
	}
	return refs
}

func isGoCommand(tok string) bool { return tok == "go" || tok == "$(GO)" || tok == "${GO}" }

func moveDir(cur string, known bool, target string) (string, bool) {
	if !known || target == "" || strings.ContainsAny(target, "$`~") || strings.HasPrefix(target, "/") {
		return "", false
	}
	d := path.Join(cur, target)
	if d == ".." || strings.HasPrefix(d, "../") {
		return "", false
	}
	if d == "." {
		d = ""
	}
	return d, true
}

// packageArg reads "./a/b" as the package a/b and "./x/..." as the packages below x. Anything with a variable or a
// wildcard, a file name with an extension, and the root itself are left out.
func packageArg(word, dir string, known bool) (pathRef, bool) {
	rel, ok := strings.CutPrefix(word, "./")
	if !ok || !known || strings.ContainsAny(word, "$*`(){}[]") {
		return pathRef{}, false
	}
	rel = strings.TrimRight(rel, "/")
	rel, below := strings.CutSuffix(rel, "/...")
	if rel == "..." || rel == "" || path.Ext(path.Base(rel)) != "" {
		return pathRef{}, false
	}
	return pathRef{raw: word, dir: path.Join(dir, rel), below: below}, true
}

// moduleArg reads a module-qualified package path, also when a symbol follows it (-X module/pkg.Name=value).
func moduleArg(word string) (pathRef, bool) {
	rest, ok := strings.CutPrefix(word, modulePath)
	if !ok || strings.Contains(word, "$") {
		return pathRef{}, false
	}
	rest, _, _ = strings.Cut(rest, "=")
	rest, below := strings.CutSuffix(strings.TrimRight(rest, "/"), "/...")
	i := strings.LastIndex(rest, "/")
	if name, _, found := strings.Cut(rest[i+1:], "."); found {
		rest = rest[:i+1] + name
	}
	rest = strings.TrimRight(rest, "/")
	if rest == "" {
		return pathRef{}, false
	}
	return pathRef{raw: word, dir: rest, below: below}, true
}

func refProblem(ref pathRef, tree *repoTree) (string, bool) {
	if ref.below && !tree.hasPackagesBelow(ref.dir) {
		return fmt.Sprintf("%s matches no package (%s/...)", ref.raw, ref.dir), true
	}
	if !ref.below && !tree.isPackage(ref.dir) {
		return fmt.Sprintf("%s names no package directory (%s)", ref.raw, ref.dir), true
	}
	return "", false
}

var (
	makeVariable = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)\s*(?:\?|:|::|\+)?=(.*)$`)
	makeFilter   = regexp.MustCompile(`\$\((?:filter|filter-out) ([^,()]+),\$\(([A-Za-z_][A-Za-z0-9_]*)\)\)`)
)

// makefilePathProblems lists the package arguments and module-qualified package paths of a Makefile that name no package,
// and the patterns of $(filter ...) and $(filter-out ...) over a literal list of the Makefile that match none of its words.
func makefilePathProblems(text string, tree *repoTree) (problems []string, checked int) {
	lines, numbers := logicalLines(text)
	lists := map[string][]string{}
	for _, l := range lines {
		if m := makeVariable.FindStringSubmatch(l); len(m) == 3 && !strings.Contains(m[2], "$") {
			lists[m[1]] = strings.Fields(m[2])
		}
	}
	var out []string
	for n, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "#") {
			continue
		}
		for _, ref := range shellRefs(l, "", true) {
			checked++
			if p, bad := refProblem(ref, tree); bad {
				out = append(out, fmt.Sprintf("Makefile:%d: %s", numbers[n], p))
			}
		}
		for _, m := range makeFilter.FindAllStringSubmatch(l, -1) {
			words, ok := lists[m[2]]
			if !ok {
				continue
			}
			for pat := range strings.FieldsSeq(m[1]) {
				checked++
				if !strings.Contains(pat, "$") && !slices.ContainsFunc(words, func(w string) bool { return makePatternMatches(pat, w) }) {
					out = append(out, fmt.Sprintf("Makefile:%d: %s matches no word of %s", numbers[n], pat, m[2]))
				}
			}
		}
	}
	return out, checked
}

func makePatternMatches(pattern, word string) bool {
	pre, suf, ok := strings.Cut(pattern, "%")
	if !ok {
		return pattern == word
	}
	return len(word) >= len(pre)+len(suf) && strings.HasPrefix(word, pre) && strings.HasSuffix(word, suf)
}

type ghDefaults struct {
	Run struct {
		WorkingDirectory string `yaml:"working-directory"`
	} `yaml:"run"`
}

type ghStep struct {
	Name             string         `yaml:"name"`
	Uses             string         `yaml:"uses"`
	Run              string         `yaml:"run"`
	WorkingDirectory string         `yaml:"working-directory"`
	With             map[string]any `yaml:"with"`
}

type ghWorkflow struct {
	On       any        `yaml:"on"`
	Defaults ghDefaults `yaml:"defaults"`
	Jobs     map[string]struct {
		Defaults ghDefaults `yaml:"defaults"`
		Steps    []ghStep   `yaml:"steps"`
	} `yaml:"jobs"`
}

type ghCheckout struct {
	path    string
	foreign bool
}

// workflowPathProblems lists the patterns of the paths filters of a workflow that match no file, and the package arguments
// of its run steps that name no package. A step runs in its working-directory, else the job's, else the workflow's default,
// read against the checkouts of its job; a step in the checkout of another repository, or in a job without a checkout, is
// skipped.
func workflowPathProblems(name string, data []byte, tree *repoTree) (problems []string, checked int, err error) {
	var wf ghWorkflow
	if err = yaml.Unmarshal(data, &wf); err != nil {
		return nil, 0, fmt.Errorf("parse %s: %w", name, err)
	}
	var out []string
	if events, ok := wf.On.(map[string]any); ok {
		for _, event := range slices.Sorted(mapKeys(events)) {
			filters, _ := events[event].(map[string]any)
			for _, key := range []string{"paths", "paths-ignore"} {
				list, _ := filters[key].([]any)
				for _, v := range list {
					p, _ := v.(string)
					checked++
					if p != "" && !tree.globMatches(strings.TrimPrefix(p, "!")) {
						out = append(out, fmt.Sprintf("%s: on.%s.%s: %q matches no file", name, event, key, p))
					}
				}
			}
		}
	}
	for _, jobName := range slices.Sorted(mapKeys(wf.Jobs)) {
		job := wf.Jobs[jobName]
		var checkouts []ghCheckout
		for _, s := range job.Steps {
			if strings.HasPrefix(s.Uses, "actions/checkout") {
				p, _ := s.With["path"].(string)
				repoName, _ := s.With["repository"].(string)
				checkouts = append(checkouts, ghCheckout{path: cleanSlash(p), foreign: repoName != "" && repoName != "${{ github.repository }}"})
			}
		}
		for i, s := range job.Steps {
			if s.Run == "" {
				continue
			}
			wd := cmp(s.WorkingDirectory, job.Defaults.Run.WorkingDirectory, wf.Defaults.Run.WorkingDirectory)
			dir, ok := stepDir(wd, checkouts)
			if !ok {
				continue
			}
			label := fmt.Sprintf("step %d", i+1)
			if s.Name != "" {
				label = fmt.Sprintf("step %q", s.Name)
			}
			for _, ref := range shellRefs(s.Run, dir, false) {
				checked++
				if p, bad := refProblem(ref, tree); bad {
					out = append(out, fmt.Sprintf("%s: job %s, %s: %s", name, jobName, label, p))
				}
			}
		}
	}
	return out, checked, nil
}

func mapKeys[V any](m map[string]V) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

func cmp(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func cleanSlash(p string) string {
	if p = path.Clean(strings.TrimPrefix(p, "./")); p == "." {
		return ""
	}
	return p
}

// stepDir maps a working directory to a directory of this repository through the checkout it lies in.
func stepDir(wd string, checkouts []ghCheckout) (string, bool) {
	if strings.Contains(wd, "$") {
		return "", false
	}
	wd = cleanSlash(wd)
	best := -1
	for i, c := range checkouts {
		if (c.path == "" || wd == c.path || strings.HasPrefix(wd, c.path+"/")) && (best < 0 || len(c.path) > len(checkouts[best].path)) {
			best = i
		}
	}
	if best < 0 || checkouts[best].foreign {
		return "", false
	}
	return strings.TrimPrefix(strings.TrimPrefix(wd, checkouts[best].path), "/"), true
}

// coverageConfigProblems lists the override patterns of .testcoverage.yml that match no package directory and the exclude
// patterns that match neither a package directory nor a Go file of one, and counts the override and exclude entries it
// checked, so that a caller can tell a config that the reader no longer sees from one without problems.
func coverageConfigProblems(data []byte, tree *repoTree) (problems []string, overrides, excludes int, err error) {
	var cfg struct {
		Override []struct {
			Path string `yaml:"path"`
		} `yaml:"override"`
		Exclude struct {
			Paths []string `yaml:"paths"`
		} `yaml:"exclude"`
	}
	if err = yaml.Unmarshal(data, &cfg); err != nil {
		return nil, 0, 0, fmt.Errorf("parse the coverage config: %w", err)
	}
	pkgs := slices.Sorted(mapKeys(tree.pkgs))
	var goFiles []string
	for _, f := range tree.files {
		if strings.HasSuffix(f, ".go") && tree.pkgs[slashDir(f)] {
			goFiles = append(goFiles, f)
		}
	}
	var out []string
	check := func(kind, pattern string, candidates ...[]string) {
		// An empty pattern matches every candidate, so it would pass while checking nothing.
		if strings.TrimSpace(pattern) == "" {
			out = append(out, fmt.Sprintf("%s %q is empty: it matches everything and checks nothing", kind, pattern))
			return
		}
		re, cerr := regexp.Compile(pattern)
		if cerr != nil {
			out = append(out, fmt.Sprintf("%s %q is no valid pattern: %v", kind, pattern, cerr))
			return
		}
		for _, c := range candidates {
			if slices.ContainsFunc(c, re.MatchString) {
				return
			}
		}
		out = append(out, fmt.Sprintf("%s %q matches no package directory or Go file", kind, pattern))
	}
	for _, o := range cfg.Override {
		overrides++
		check("override", o.Path, pkgs)
	}
	for _, p := range cfg.Exclude.Paths {
		excludes++
		check("exclude", p, pkgs, goFiles)
	}
	return out, overrides, excludes, nil
}

var cleanModuleRest = regexp.MustCompile(`^[A-Za-z0-9_./-]*$`)

// goLiteralPathProblems lists, in Go sources of this package, every modulePath + "x" (or internalPath, dataplanePath,
// controlplanePath + "x") and every string literal that starts with the module path, that names no directory. checked
// counts the literals it looked up; unmatched lists, sorted, the prefix keys that no file of the set used, so that a prefix
// whose literals the reader no longer sees cannot pass as one without problems.
//
// Only the prefixes in the map below are read: a new prefix constant (say fooPath = modulePath + "foo/") that is not added
// to it stays unguarded, and so do the literals appended to it.
func goLiteralPathProblems(files map[string][]byte, tree *repoTree) (problems []string, checked int, unmatched []string, err error) {
	prefixes := map[string]string{
		"modulePath":       "",
		"internalPath":     strings.TrimPrefix(internalPath, modulePath),
		"dataplanePath":    strings.TrimPrefix(dataplanePath, modulePath),
		"controlplanePath": strings.TrimPrefix(controlplanePath, modulePath),
	}
	var out []string
	used := map[string]bool{}
	for _, name := range slices.Sorted(mapKeys(files)) {
		fset := token.NewFileSet()
		f, perr := parser.ParseFile(fset, name, files[name], 0)
		if perr != nil {
			return nil, 0, nil, fmt.Errorf("parse %s: %w", name, perr)
		}
		report := func(pos token.Pos, rel string) {
			rel = strings.TrimRight(rel, "/")
			if rel == "" {
				return
			}
			checked++
			if !tree.dirs[rel] {
				out = append(out, fmt.Sprintf("%s:%d: %q names no directory", name, fset.Position(pos).Line, rel))
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.BinaryExpr:
				x, okX := n.X.(*ast.Ident)
				y, okY := n.Y.(*ast.BasicLit)
				if prefix, known := prefixes[nameOf(x, okX)]; n.Op == token.ADD && okY && known && y.Kind == token.STRING {
					if v, uerr := strconv.Unquote(y.Value); uerr == nil {
						used[x.Name] = true
						report(y.Pos(), prefix+v)
					}
				}
			case *ast.BasicLit:
				if v, uerr := strconv.Unquote(n.Value); n.Kind == token.STRING && uerr == nil {
					if rest, ok := strings.CutPrefix(v, modulePath); ok && cleanModuleRest.MatchString(rest) {
						report(n.Pos(), rest)
					}
				}
			}
			return true
		})
	}
	for _, k := range slices.Sorted(mapKeys(prefixes)) {
		if !used[k] {
			unmatched = append(unmatched, k)
		}
	}
	return out, checked, unmatched, nil
}

// emptyGuardSources lists, sorted, the sources of the guarded table that hold no entry: an emptied source guards nothing
// and would let the table pass.
func emptyGuardSources(sizes map[string]int) []string {
	var out []string
	for _, k := range slices.Sorted(mapKeys(sizes)) {
		if sizes[k] == 0 {
			out = append(out, k)
		}
	}
	return out
}

func nameOf(id *ast.Ident, ok bool) string {
	if !ok {
		return ""
	}
	return id.Name
}

// guardedPathProblems lists the guarded paths that are gone or deliberately absent, the guarded literals that are no
// longer in the test file they were copied from, and the deliberately absent paths that exist.
func guardedPathProblems(entries []guardedPath, absent []string, sources map[string]string, tree *repoTree) []string {
	var out []string
	for _, e := range entries {
		if e.source != "" && !strings.Contains(sources[e.source], strconv.Quote(e.path)) {
			out = append(out, fmt.Sprintf("%q: %s does not hold this literal; update guardedPaths", e.path, e.source))
			continue
		}
		if slices.Contains(absent, strings.TrimRight(e.path, "/")) {
			out = append(out, fmt.Sprintf("%q is guarded and deliberately absent at once", e.path))
			continue
		}
		if p, bad := guardedProblem(e.path, tree); bad {
			out = append(out, p)
		}
	}
	for _, a := range absent {
		if tree.dirs[a] || tree.isFile(a) {
			out = append(out, fmt.Sprintf("%q exists but is deliberately absent", a))
		}
	}
	return out
}

func guardedProblem(p string, tree *repoTree) (string, bool) {
	rel, pkgForm := strings.CutPrefix(p, "./")
	if dir, below := strings.CutSuffix(rel, "/..."); below {
		if !tree.hasPackagesBelow(dir) {
			return fmt.Sprintf("%q matches no package", p), true
		}
		return "", false
	}
	switch {
	case pkgForm:
		if !tree.isPackage(strings.TrimRight(rel, "/")) {
			return fmt.Sprintf("%q names no package directory", p), true
		}
	case strings.HasSuffix(rel, "/"):
		if !tree.dirs[strings.TrimRight(rel, "/")] {
			return fmt.Sprintf("%q names no directory", p), true
		}
	default:
		if !tree.dirs[rel] && !tree.isFile(rel) {
			return fmt.Sprintf("%q names no file or directory", p), true
		}
	}
	return "", false
}
