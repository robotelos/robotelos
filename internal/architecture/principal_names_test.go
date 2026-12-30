// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/protocol/principalid"
)

// One verified identity has one name in the data plane, Principal, and one form of its id, protocol/principalid
// (robotelos/robotelos#1126, glossary in docs/architecture/README.md, section 2.3a). A subject is the claim of a token; person is a word
// of comments.
var principalNameRoots = []string{"protocol", "runtime/dataplane", "runtime/participation", "voice/participation", "fleet", "releasestore"}

// otherSubjects are the fields that are called so and name no identity.
var otherSubjects = []string{
	"runtime/dataplane/capabilities/research", // what a person wants to know about
}

// identityNameViolations lists the string fields of the structs of a file that are named after a subject or a person.
func identityNameViolations(file *ast.File) []string {
	var bad []string
	ast.Inspect(file, func(n ast.Node) bool {
		s, ok := n.(*ast.StructType)
		if !ok {
			return true
		}
		for _, f := range s.Fields.List {
			for _, name := range f.Names {
				word := strings.TrimSuffix(strings.TrimSuffix(strings.ToLower(name.Name), "id"), "_")
				if typ, ok := f.Type.(*ast.Ident); !ok || typ.Name != "string" {
					continue // a yes or no, or a count, that speaks of a person
				}
				if strings.HasSuffix(word, "subject") || strings.HasSuffix(word, "person") {
					bad = append(bad, "field "+name.Name+": call a verified identity Principal")
				}
			}
		}
		return true
	})
	return bad
}

// principalPrefixViolations lists the string literals of a file that build or cut the prefix of a principal's id. A whole id, as an
// example or a development token has it, is no such literal.
func principalPrefixViolations(file *ast.File) []string {
	var bad []string
	ast.Inspect(file, func(n ast.Node) bool {
		if l, ok := n.(*ast.BasicLit); ok && l.Kind == token.STRING {
			if v, err := strconv.Unquote(l.Value); err == nil && (v == principalid.Prefix || strings.Contains(v, principalid.Prefix+"%") || strings.Contains(v, "'"+principalid.Prefix+"'")) {
				bad = append(bad, l.Value+": use protocol/principalid")
			}
		}
		return true
	})
	return bad
}

func TestAPrincipalHasOneNameAndOneForm(t *testing.T) {
	root := repoRoot(t)
	seen := 0
	check := func(path string, names bool) {
		file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root, path), nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		seen++
		bad := principalPrefixViolations(file)
		if names {
			bad = append(bad, identityNameViolations(file)...)
		}
		for _, b := range bad {
			t.Errorf("%s: %s", path, b)
		}
	}
	under := func(path string, dirs []string) bool {
		return slices.ContainsFunc(dirs, func(d string) bool { return strings.HasPrefix(path, d+"/") })
	}
	for _, top := range []string{"protocol", "runtime", "voice", "fleet", "releasestore", "cli", "cmd", "apps", "operator"} {
		err := filepath.WalkDir(filepath.Join(root, top), func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return err
			}
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return fmt.Errorf("path below the root: %w", err)
			}
			if rel = filepath.ToSlash(rel); !strings.HasPrefix(rel, "protocol/principalid/") {
				check(rel, under(rel, principalNameRoots) && !under(rel, otherSubjects))
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if seen < 100 {
		t.Fatalf("the scan read %d files only", seen)
	}
}

func TestPrincipalNameScanFindsWhatItLooksFor(t *testing.T) {
	const src = `package x
type a struct { Subject string }
type b struct { Account, PersonID string }
type e struct { AllowedSubject string; FromPerson bool }
type c struct { Principal, Subjects string }
var d = "par_" + "x"
var f = fmt.Sprintf("par_%s", d)
var g = "SELECT 'par_' || user_id"
var h = "par_alice"
`
	file, err := parser.ParseFile(token.NewFileSet(), "x.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	if names, prefixes := identityNameViolations(file), principalPrefixViolations(file); len(names) != 3 || len(prefixes) != 3 {
		t.Fatalf("names = %q, prefixes = %q; want three of each", names, prefixes)
	}
}
