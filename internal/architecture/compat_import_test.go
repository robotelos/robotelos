// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"fmt"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/internal/repo"
)

// compatDir holds the tests of the Application Server from outside. If they used its code or its SIP library, the same
// error on both sides would stay hidden.
const compatDir = "ims/compat"

// compatImports are the packages outside the standard library that these tests may import. The same rule holds for the
// imports of these packages, so nothing else reaches the tests through them.
var compatImports = []string{
	"github.com/robotelos/robotelos/ims/compat/catalog",
	"github.com/robotelos/robotelos/protocol/protocoltest/telephony",
}

// compatImportViolations returns the other imports in compatDir and in the packages of compatImports, as "file imports
// package", and every file in compatDir that is neither a test nor doc.go. It also counts the files it read. The tests
// of the packages are not read: they are no part of the suite.
func compatImportViolations(root string) (violations []string, checked int, err error) {
	var files []string
	for _, pkg := range append([]string{modulePath + compatDir}, compatImports...) {
		dir := strings.TrimPrefix(pkg, modulePath)
		found, err := filepath.Glob(filepath.Join(root, filepath.FromSlash(dir), "*.go"))
		if err != nil {
			return nil, 0, fmt.Errorf("list %s: %w", dir, err)
		}
		files = append(files, found...)
	}
	for _, path := range files {
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil, checked, fmt.Errorf("relative path of %s: %w", path, err)
		}
		name := filepath.ToSlash(rel)
		inSuite, isTest := filepath.ToSlash(filepath.Dir(rel)) == compatDir, strings.HasSuffix(name, "_test.go")
		switch {
		case inSuite && !isTest && name != compatDir+"/doc.go":
			violations = append(violations, name+" is no test")
		case !inSuite && isTest:
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return nil, checked, fmt.Errorf("parse %s: %w", path, err)
		}
		checked++
		for _, imp := range f.Imports {
			p, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				return nil, checked, fmt.Errorf("import in %s: %w", path, err)
			}
			// Only the first part of a package outside the standard library has a dot.
			first, _, _ := strings.Cut(p, "/")
			if strings.Contains(first, ".") && !slices.Contains(compatImports, p) {
				violations = append(violations, name+" imports "+p)
			}
		}
	}
	return violations, checked, nil
}

func TestCompatibilityTestsShareNoCodeWithTheServer(t *testing.T) {
	violations, checked, err := compatImportViolations(repo.Path(t))
	if err != nil {
		t.Fatal(err)
	}
	if checked < 13 {
		t.Fatalf("%d Go files were checked; the test is not looking at %s and %q", checked, compatDir, compatImports)
	}
	for _, v := range violations {
		t.Errorf("%s: %s holds only tests, and they and what they import need only the standard library and %q", v, compatDir, compatImports)
	}
}

func TestCompatibilityImportCheckReportsAViolation(t *testing.T) {
	root := t.TempDir()
	for rel, imported := range map[string]string{
		"ims/compat/doc.go":             "net/netip",
		"ims/compat/catalog_test.go":    compatImports[0],
		"ims/compat/run_test.go":        compatImports[1],
		"ims/compat/sip_test.go":        sipMessages,
		"ims/compat/isc_test.go":        "github.com/robotelos/robotelos/ims/internal/isc",
		"ims/compat/near_test.go":       compatImports[0] + "x",
		"ims/compat/helper.go":          "fmt",
		"ims/compat/catalog/catalog.go": "github.com/robotelos/robotelos/ims/app",
		// The tests of the two packages are no part of the suite.
		"ims/compat/catalog/sip_test.go":              sipMessages,
		"protocol/protocoltest/telephony/run.go":      sipMessages,
		"protocol/protocoltest/telephony/profile.go":  compatImports[0],
		"protocol/protocoltest/telephony/run_test.go": "github.com/robotelos/robotelos/ims/internal/isc",
		"ims/internal/isc/server.go":                  sipMessages,
	} {
		writeTestFile(t, filepath.Join(root, filepath.FromSlash(rel)), "package x\nimport _ \""+imported+"\"\n")
	}
	got, checked, err := compatImportViolations(root)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	want := []string{
		"ims/compat/catalog/catalog.go imports github.com/robotelos/robotelos/ims/app",
		"ims/compat/helper.go is no test",
		"ims/compat/isc_test.go imports github.com/robotelos/robotelos/ims/internal/isc",
		"ims/compat/near_test.go imports " + compatImports[0] + "x",
		"ims/compat/sip_test.go imports " + sipMessages,
		"protocol/protocoltest/telephony/run.go imports " + sipMessages,
	}
	if !slices.Equal(got, want) || checked != 10 {
		t.Errorf("checked %d, violations %q\nwant 10 and %q", checked, got, want)
	}
}
