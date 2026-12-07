// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// internal/version is imported by every binary and every application, so it must not pull in any
// of them: standard library only, tests included (ADR 0037, decision 12).
func TestVersionPackageUsesOnlyTheStandardLibrary(t *testing.T) {
	root := filepath.Join("..", "version")
	fset := token.NewFileSet()
	checked := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		checked++
		for _, imp := range f.Imports {
			p, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				continue
			}
			first, _, _ := strings.Cut(p, "/")
			if strings.Contains(first, ".") {
				t.Errorf("%s imports %s: internal/version may use only the standard library", filepath.ToSlash(path), p)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk internal/version: %v", err)
	}
	if checked == 0 {
		t.Fatal("no internal/version files were checked")
	}
}
