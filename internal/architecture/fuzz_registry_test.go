// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"fmt"
	"go/ast"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/internal/repo"
)

// fuzzTarget is one Fuzz function, or one Makefile entry, in the form moduleDir:pkg:Name[:tags].
type fuzzTarget struct {
	module, pkg, name, tags string
}

func (f fuzzTarget) String() string {
	s := f.module + ":" + f.pkg + ":" + f.name
	if f.tags != "" {
		s += ":" + f.tags
	}
	return s
}

// TestEveryFuzzTargetIsInAMakeTarget requires that every Fuzz function of the root module is
// listed in FUZZ_TARGETS of the Makefile, with the build tag of its file, and that no entry names a
// function that does not exist. A fuzz target in no list never runs beyond its seeds.
func TestEveryFuzzTargetIsInAMakeTarget(t *testing.T) {
	root := repo.Path(t)
	found := map[string]fuzzTarget{}
	for _, f := range fuzzFunctions(t, root, ".") {
		found[f.String()] = f
	}
	listed := map[string]fuzzTarget{}
	for _, e := range makeFuzzTargets(t, root) {
		if _, dup := listed[e.String()]; dup {
			t.Errorf("FUZZ_TARGETS lists %s twice", e)
		}
		listed[e.String()] = e
	}
	if len(found) == 0 {
		t.Fatal("no Fuzz function found: the walk is broken")
	}
	for _, k := range sortedKeys(found) {
		if _, ok := listed[k]; ok {
			continue
		}
		// A listed entry for the same function with other tags is a tag mismatch, not a missing entry.
		f := found[k]
		var other string
		for _, l := range listed {
			if l.module == f.module && l.pkg == f.pkg && l.name == f.name {
				other = l.String()
			}
		}
		if other != "" {
			t.Errorf("Makefile entry %s has other tags than its file; want %s", other, k)
		} else {
			t.Errorf("Fuzz function %s is in no entry of FUZZ_TARGETS in the Makefile", k)
		}
	}
	for _, k := range sortedKeys(listed) {
		if _, ok := found[k]; ok {
			continue
		}
		l := listed[k]
		stale := true
		for _, f := range found {
			if f.module == l.module && f.pkg == l.pkg && f.name == l.name {
				stale = false // reported above as a tag mismatch
			}
		}
		if stale {
			t.Errorf("FUZZ_TARGETS entry %s names no Fuzz function", k)
		}
	}
}

func sortedKeys(m map[string]fuzzTarget) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// fuzzFunctions parses the _test.go files of one module and returns its Fuzz functions that take a *testing.F.
func fuzzFunctions(t *testing.T, root, mod string) []fuzzTarget {
	t.Helper()
	modDir := filepath.Join(root, filepath.FromSlash(mod))
	fset := token.NewFileSet()
	var out []fuzzTarget
	err := filepath.WalkDir(modDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			n := d.Name()
			if path != modDir && (strings.HasPrefix(n, ".") || strings.HasPrefix(n, "_") || n == "testdata" || n == "node_modules") {
				return filepath.SkipDir
			}
			// Hugo can generate module files while building the standalone docs site.
			if _, statErr := os.Stat(filepath.Join(path, "go.mod")); path != modDir && statErr == nil {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			t.Errorf("parse %s: %v", filepath.ToSlash(path), err)
			return nil
		}
		rel, err := filepath.Rel(modDir, filepath.Dir(path))
		if err != nil {
			return fmt.Errorf("relative path of %s: %w", path, err)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || !strings.HasPrefix(fn.Name.Name, "Fuzz") || !takesTestingF(fn) {
				continue
			}
			tags, ok := fileTags(file)
			if !ok {
				t.Errorf("%s: %s has a build constraint of more than one tag; FUZZ_TARGETS supports one tag", filepath.ToSlash(path), fn.Name.Name)
			}
			out = append(out, fuzzTarget{module: mod, pkg: filepath.ToSlash(rel), name: fn.Name.Name, tags: tags})
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", mod, err)
	}
	return out
}

func takesTestingF(fn *ast.FuncDecl) bool {
	params := fn.Type.Params.List
	if len(params) != 1 {
		return false
	}
	star, ok := params[0].Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	sel, ok := star.X.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "testing" && sel.Sel.Name == "F"
}

// fileTags returns the build tag of a file: "" without a //go:build line, the tag name when the line is one tag.
// ok is false for any other constraint.
func fileTags(file *ast.File) (tag string, ok bool) {
	for _, cg := range file.Comments {
		if cg.Pos() >= file.Package {
			break
		}
		for _, c := range cg.List {
			if !constraint.IsGoBuild(c.Text) {
				continue
			}
			expr, err := constraint.Parse(c.Text)
			if err != nil {
				return "", false
			}
			if te, isTag := expr.(*constraint.TagExpr); isTag {
				return te.Tag, true
			}
			return expr.String(), false
		}
	}
	return "", true
}

// makeFuzzTargets reads the list FUZZ_TARGETS of the Makefile: entries moduleDir:pkg:Name[:tags],
// separated by blanks, continued with a trailing backslash.
func makeFuzzTargets(t *testing.T, root string) []fuzzTarget {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, "Makefile"))
	if err != nil {
		t.Fatalf("read Makefile: %v", err)
	}
	var body strings.Builder
	in := false
	for line := range strings.SplitSeq(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		if !in {
			rest, ok := strings.CutPrefix(line, "FUZZ_TARGETS")
			if !ok {
				continue
			}
			_, after, ok := strings.Cut(rest, "=")
			if !ok {
				continue
			}
			line = after
			in = true
		}
		cont := strings.HasSuffix(line, "\\")
		body.WriteString(strings.TrimSuffix(line, "\\") + " ")
		if !cont {
			break
		}
	}
	if !in {
		t.Fatal("the Makefile has no FUZZ_TARGETS list")
	}
	var out []fuzzTarget
	for field := range strings.FieldsSeq(body.String()) {
		parts := strings.Split(field, ":")
		if len(parts) < 3 || len(parts) > 4 {
			t.Errorf("FUZZ_TARGETS entry %q is not moduleDir:pkg:Name[:tags]", field)
			continue
		}
		e := fuzzTarget{module: parts[0], pkg: parts[1], name: parts[2]}
		if len(parts) == 4 {
			e.tags = parts[3]
		}
		out = append(out, e)
	}
	return out
}
