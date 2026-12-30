// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package capabilities_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// The compiler also takes a setting without its group. The capabilities of the product name the group, so that a reader sees what belongs
// together (robotelos/robotelos#1058).
func TestTheCapabilitiesAreDeclaredInGroups(t *testing.T) {
	own := map[string]bool{}
	for i, def := 0, reflect.TypeFor[taskplanner.CapabilityDef](); i < def.NumField(); i++ {
		own[def.Field(i).Name] = true
	}
	var files []string
	for _, pattern := range []string{"*.go", "platform/*.go"} {
		found, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, found...)
	}
	declared := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			lit, ok := n.(*ast.CompositeLit)
			if !ok {
				return true
			}
			if sel, ok := lit.Type.(*ast.SelectorExpr); !ok || sel.Sel.Name != "CapabilityDef" || len(lit.Elts) == 0 {
				return true
			}
			declared++
			for _, e := range lit.Elts {
				kv, ok := e.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				if key, ok := kv.Key.(*ast.Ident); ok && !own[key.Name] {
					t.Errorf("%s: %s stands outside its group", fset.Position(key.Pos()), key.Name)
				}
			}
			return true
		})
	}
	if declared < 15 {
		t.Errorf("only %d declarations were found", declared)
	}
}
