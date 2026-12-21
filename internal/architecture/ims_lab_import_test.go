// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/internal/repo"
)

// imsLabDir holds the calls of the IMS lab. They test the built program, so they share no code with it. The rules of
// components.yaml leave test files out, and all its calls are in test files.
const imsLabDir = "ims/lab"

var notInTheIMSLab = []string{modulePath + "ims/internal/isc", modulePath + "ims/app", sipLibrary}

// imsLabImportViolations returns the forbidden imports as "file imports package", and the number of files it read.
func imsLabImportViolations(root string) (violations []string, checked int, err error) {
	err = filepath.WalkDir(filepath.Join(root, filepath.FromSlash(imsLabDir)), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		checked++
		for _, imp := range f.Imports {
			p, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				return fmt.Errorf("import in %s: %w", path, err)
			}
			if slices.ContainsFunc(notInTheIMSLab, func(pkg string) bool { return p == pkg || strings.HasPrefix(p, pkg+"/") }) {
				violations = append(violations, filepath.Base(path)+" imports "+p)
			}
		}
		return nil
	})
	if err != nil {
		return nil, checked, fmt.Errorf("scan %s: %w", imsLabDir, err)
	}
	return violations, checked, nil
}

func TestTheIMSLabSharesNoCodeWithTheServer(t *testing.T) {
	violations, checked, err := imsLabImportViolations(repo.Path(t))
	if err != nil {
		t.Fatal(err)
	}
	if checked < 20 {
		t.Fatalf("%d Go files were checked; the test is not looking at %s", checked, imsLabDir)
	}
	for _, v := range violations {
		t.Errorf("%s: %s tests the built program and must not use its code", v, imsLabDir)
	}
}

func TestTheIMSLabImportCheckReportsAViolation(t *testing.T) {
	root := t.TempDir()
	for name, imported := range map[string]string{
		"isc_test.go":     modulePath + "ims/internal/isc",
		"app.go":          modulePath + "ims/app",
		"sub/sip_test.go": sipMessages,
		"near_test.go":    notInTheIMSLab[1] + "s",
		"catalog_test.go": modulePath + "ims/compat/catalog",
	} {
		// The calls of the lab have a build tag, and the check reads them too.
		writeTestFile(t, filepath.Join(root, filepath.FromSlash(imsLabDir+"/"+name)),
			"//go:build imslab && linux\n\npackage x\nimport _ \""+imported+"\"\n")
	}
	got, checked, err := imsLabImportViolations(root)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	want := []string{
		"app.go imports " + modulePath + "ims/app",
		"isc_test.go imports " + modulePath + "ims/internal/isc",
		"sip_test.go imports " + sipMessages,
	}
	if !slices.Equal(got, want) || checked != 5 {
		t.Errorf("checked %d, violations %q\nwant 5 and %q", checked, got, want)
	}
}
