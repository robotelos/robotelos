// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The deliberate slowdown of a store operation (docs/architecture/benchmarks.md, "Judging a run")
// is a devtools matter only. The other release guards look at what is linked, and the slowdown
// links nothing, so this one reads the source files of a build: the packages that hold it.
var slowdownPackages = []string{"runtime/dataplane/conversations/postgres", "runtime/dataplane/gateway"}

// slowdownIn lists what the non-test files of a build hold of the slowdown: its setter, its
// variable, and any write of the hook of the store.
func slowdownIn(t *testing.T, root, tags string) []string {
	t.Helper()
	var found []string
	for _, pkg := range slowdownPackages {
		files := goList(t, root, tags, "-f", `{{range .GoFiles}}{{$.Dir}}/{{.}}{{"\n"}}{{end}}`, "./"+pkg)
		if len(files) == 0 {
			t.Fatalf("%s: no files", pkg)
		}
		for _, file := range files {
			tree, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			note := func(what string) { found = append(found, filepath.Base(file)+": "+what) }
			isHook := func(e ast.Expr) bool {
				switch x := e.(type) {
				case *ast.SelectorExpr:
					return x.Sel.Name == "beforeOp"
				case *ast.Ident:
					return x.Name == "beforeOp"
				}
				return false
			}
			ast.Inspect(tree, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.FuncDecl:
					if x.Name.Name == "WithOperationDelay" {
						note("setter")
					}
				case *ast.AssignStmt:
					for _, to := range x.Lhs {
						if isHook(to) {
							note("hook assigned")
						}
					}
				case *ast.KeyValueExpr:
					if isHook(x.Key) {
						note("hook assigned")
					}
				case *ast.UnaryExpr:
					if x.Op == token.AND && isHook(x.X) {
						note("hook assigned")
					}
				case *ast.BasicLit:
					if s, err := strconv.Unquote(x.Value); err == nil && strings.Contains(s, "ROBOTELOS_DEVTOOLS_STORE_DELAY") {
						note("variable")
					}
				}
				return true
			})
		}
	}
	return found
}

func TestTheReleaseBuildCannotSlowAStoreOperation(t *testing.T) {
	if found := slowdownIn(t, repoRoot(t), ""); len(found) != 0 {
		t.Errorf("the release build holds the slowdown: %v", found)
	}
}

// Without this the test above would pass after the slowdown was renamed.
func TestTheDevtoolsBuildHasTheSlowdown(t *testing.T) {
	found := strings.Join(slowdownIn(t, repoRoot(t), "devtools"), "\n")
	for _, want := range []string{"setter", "variable", "hook assigned"} {
		if !strings.Contains(found, want) {
			t.Errorf("the devtools build has no %s:\n%s", want, found)
		}
	}
}
