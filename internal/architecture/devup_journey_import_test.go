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

// devUpJourneyDir holds the opt-in test of the documented local journey. It tests the released CLI from outside, so it
// shares no code with the program: it imports nothing of this module. That covers the server packages and cli/internal.
// The check reads the files of the build tag devupjourney too.
const devUpJourneyDir = "cli/journey"

// devUpJourneyImportViolations returns the imports of this module as "file imports package", and the number of files read.
func devUpJourneyImportViolations(root string) (violations []string, checked int, err error) {
	err = filepath.WalkDir(filepath.Join(root, filepath.FromSlash(devUpJourneyDir)), func(path string, d fs.DirEntry, err error) error {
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
			if strings.HasPrefix(p, modulePath) || p == strings.TrimSuffix(modulePath, "/") {
				violations = append(violations, filepath.Base(path)+" imports "+p)
			}
		}
		return nil
	})
	if err != nil {
		return nil, checked, fmt.Errorf("scan %s: %w", devUpJourneyDir, err)
	}
	return violations, checked, nil
}

func TestTheDevUpJourneySharesNoCodeWithTheProgram(t *testing.T) {
	violations, checked, err := devUpJourneyImportViolations(repo.Path(t))
	if err != nil {
		t.Fatal(err)
	}
	if checked < 2 {
		t.Fatalf("%d Go files were checked; the test is not looking at %s", checked, devUpJourneyDir)
	}
	for _, v := range violations {
		t.Errorf("%s: %s tests the released CLI and must not use code of this module", v, devUpJourneyDir)
	}
}

func TestTheDevUpJourneyImportCheckReportsAViolation(t *testing.T) {
	root := t.TempDir()
	for name, imported := range map[string]string{
		"internal_test.go": modulePath + "cli/internal/devstack",
		"server.go":        modulePath + "runtime/controlplane/app",
		"sub/cli_test.go":  modulePath + "cli",
		"std_test.go":      "net/http",
		"other_test.go":    "github.com/robotelosx/other",
	} {
		// The test of the journey has a build tag, and the check reads it too.
		writeTestFile(t, filepath.Join(root, filepath.FromSlash(devUpJourneyDir+"/"+name)),
			"//go:build devupjourney\n\npackage x\nimport _ \""+imported+"\"\n")
	}
	got, checked, err := devUpJourneyImportViolations(root)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	want := []string{
		"cli_test.go imports " + modulePath + "cli",
		"internal_test.go imports " + modulePath + "cli/internal/devstack",
		"server.go imports " + modulePath + "runtime/controlplane/app",
	}
	if !slices.Equal(got, want) || checked != 5 {
		t.Errorf("checked %d, violations %q\nwant 5 and %q", checked, got, want)
	}
}
