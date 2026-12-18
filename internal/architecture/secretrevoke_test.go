// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/internal/repo"
)

const secretRevokePkg = modulePath + "secretrevoke"

// secretrevoke writes a revocation and nothing else. The fleet agent links it, so it must not bring a store, a KeyProvider or
// any decryption with it: its files (tests included) import the standard library and pgx only, and nothing of this module.
func TestSecretRevokeImportsOnlyTheStandardLibraryAndPgx(t *testing.T) {
	root := repo.Path(t, "secretrevoke")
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
			t.Errorf("parse %s: %v", path, err)
			return nil
		}
		checked++
		for _, imp := range f.Imports {
			p, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				continue
			}
			first, _, _ := strings.Cut(p, "/")
			if strings.Contains(first, ".") && !strings.HasPrefix(p, "github.com/jackc/pgx/v5") {
				t.Errorf("%s imports %s: secretrevoke may use only the standard library and pgx", filepath.ToSlash(path), p)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk secretrevoke: %v", err)
	}
	if checked < 2 {
		t.Fatalf("only %d secretrevoke files were checked", checked)
	}
}

// What the package links, transitively, holds nothing of this module but itself: no fleetsecrets store, no KeyProvider, no
// runtime/internal package.
func TestSecretRevokeLinksNoStoreAndNoKeyProvider(t *testing.T) {
	for _, tag := range []string{"", "integration"} {
		deps := goList(t, repoRoot(t), tag, "-mod=readonly", "-deps", secretRevokePkg)
		if len(deps) < 2 {
			t.Fatalf("go list -deps %s returned %v: the package is missing", secretRevokePkg, deps)
		}
		for _, dep := range deps {
			if strings.HasPrefix(dep, modulePath) && dep != secretRevokePkg {
				t.Errorf("%s links %s: it must link no package of this module", secretRevokePkg, dep)
			}
		}
	}
}

// There is one revocation write and one mapping from a reference to a store key: the store delegates its Revoke, and the intake
// its SecretID, to secretrevoke. A copy in either would let a revocation name a row the store never matches.
func TestTheStoreAndTheIntakeDelegateToSecretRevoke(t *testing.T) {
	for _, dir := range []string{"runtime/dataplane/fleetsecrets", "runtime/dataplane/internal/intake"} {
		root := repo.Path(t, filepath.FromSlash(dir))
		matches, err := filepath.Glob(filepath.Join(root, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, path := range matches {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatalf("parse %s: %v", path, err)
			}
			for _, imp := range f.Imports {
				if p, err := strconv.Unquote(imp.Path.Value); err == nil && p == secretRevokePkg {
					found = true
				}
			}
		}
		if !found {
			t.Errorf("no non-test file of %s imports %s", dir, secretRevokePkg)
		}
	}
}
