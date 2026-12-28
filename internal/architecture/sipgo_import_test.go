// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/internal/repo"
)

const (
	// sipLibrary is the SIP library of ADR 0051. Two packages import it, so that a change of the library touches few
	// places.
	sipLibrary = "github.com/emiago/sipgo"
	// sipMessages is the one package of it that may be imported. The Application Server uses only its messages; the phone
	// also its transport and transactions. The root package with its dialog code stays unused.
	sipMessages = sipLibrary + "/sip"
	// sipAdapterDir is the SIP adapter of the Application Server.
	sipAdapterDir = "ims/internal/isc"
	// sipPhoneDir is the standalone SIP phone, the second importer (ADR 0051, amendment of 2026-12-17). It uses the transport
	// and transactions of sipgo/sip and owns its dialog handling.
	sipPhoneDir = "voice/softphone"
	// sipLabDir holds lab programs that are no part of the product (ADR 0051, decision 3).
	sipLabDir = "scripts/testdata"
)

// sipImportViolations returns the imports of the SIP library, as "file imports package", that are neither in lab code
// nor the message package in the adapter. It also counts the files it read and the allowed imports of the adapter.
func sipImportViolations(root string) (violations []string, checked, allowed int, err error) {
	fset := token.NewFileSet()
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return fmt.Errorf("relative path of %s: %w", path, err)
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if n := d.Name(); n == ".git" || n == "node_modules" || rel == sipLabDir {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		checked++
		for _, imp := range f.Imports {
			p, err := strconv.Unquote(imp.Path.Value)
			if err != nil || p != sipLibrary && !strings.HasPrefix(p, sipLibrary+"/") {
				continue
			}
			if p == sipMessages && (strings.HasPrefix(rel, sipAdapterDir+"/") || strings.HasPrefix(rel, sipPhoneDir+"/")) {
				allowed++
				continue
			}
			violations = append(violations, rel+" imports "+p)
		}
		return nil
	})
	if err != nil {
		return nil, checked, allowed, fmt.Errorf("scan %s for sipgo imports: %w", root, err)
	}
	return violations, checked, allowed, nil
}

func TestOnlyTheSIPAdapterImportsSipgo(t *testing.T) {
	violations, checked, allowed, err := sipImportViolations(repo.Path(t))
	if err != nil {
		t.Fatal(err)
	}
	if checked < 500 || allowed == 0 {
		t.Fatalf("%d Go files were checked and %d imports of the adapter found; the test is not looking at the repository", checked, allowed)
	}
	for _, v := range violations {
		t.Errorf("%s: only %s and %s may import sipgo, and only its package sip (ADR 0051)", v, sipAdapterDir, sipPhoneDir)
	}
}

func TestSipgoImportCheckReportsAnImportOutsideTheAdapter(t *testing.T) {
	root := t.TempDir()
	for rel, imported := range map[string]string{
		"ims/internal/isc/ok.go":                sipMessages,
		"ims/internal/isc/ok_test.go":           sipMessages,
		"ims/internal/isc/transport.go":         sipLibrary,
		"voice/softphone/call.go":               sipMessages,
		"voice/softphone/dialog.go":             sipLibrary,
		"voice/softphonex/near.go":              sipMessages,
		"ims/app/bad.go":                        sipMessages,
		"ims/internal/iscx/near.go":             sipMessages,
		"voice/bad_test.go":                     sipLibrary,
		"scripts/testdata/ims-signaling/lab.go": sipMessages,
		"scripts/other/bad.go":                  sipMessages,
		"other/fine.go":                         "github.com/emiago/sipgox",
	} {
		writeTestFile(t, filepath.Join(root, filepath.FromSlash(rel)), "package x\nimport _ \""+imported+"\"\n")
	}
	got, checked, allowed, err := sipImportViolations(root)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	want := []string{
		"ims/app/bad.go imports " + sipMessages,
		"ims/internal/isc/transport.go imports " + sipLibrary,
		"ims/internal/iscx/near.go imports " + sipMessages,
		"scripts/other/bad.go imports " + sipMessages,
		"voice/bad_test.go imports " + sipLibrary,
		"voice/softphone/dialog.go imports " + sipLibrary,
		"voice/softphonex/near.go imports " + sipMessages,
	}
	if !slices.Equal(got, want) || checked != 11 || allowed != 3 {
		t.Errorf("checked %d, allowed %d, violations %q\nwant 11, 3 and %q", checked, allowed, got, want)
	}
}

// The Application Server is built with the other binaries, but is no part of a release yet and has no container image
// (issue 542).
func TestTheIMSApplicationServerIsBuiltButNotReleased(t *testing.T) {
	assertBuiltButNotReleased(t, "robotelos-ims-as", " robotelos-ims-as\n")
}

// The participation process is built with the other binaries, but nothing deploys it yet: no image, no chart, no release
// (robotelos/robotelos#532).
func TestTheParticipationProcessIsBuiltButNotReleased(t *testing.T) {
	// It stands before robotelos-ims-as, which has to stay last on the line (the test above looks for it there).
	assertBuiltButNotReleased(t, "robotelos-participation", " robotelos-participation robotelos-ims-as\n")
	// Its image is filtered out of the list of images, like that of the Application Server.
	data, err := os.ReadFile(repo.Path(t, "Makefile"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "IMAGE_BINARIES := $(filter-out robotelos-participation robotelos-ims-as,$(APP_BINARIES))") {
		t.Error("the Makefile builds an image of robotelos-participation")
	}
}

func assertBuiltButNotReleased(t *testing.T, name, makefileWant string) {
	t.Helper()
	read := func(file string) string {
		t.Helper()
		data, err := os.ReadFile(repo.Path(t, filepath.FromSlash(file)))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	for file, want := range map[string]string{"Makefile": makefileWant, "scripts/check.ps1": "'" + name + "'"} {
		if !strings.Contains(strings.ReplaceAll(read(file), "\r\n", "\n"), want) {
			t.Errorf("%s does not list %s", file, name)
		}
	}
	for _, file := range []string{".goreleaser.yaml", "scripts/release-licenses.sh", "deploy/app/Dockerfile"} {
		if strings.Contains(read(file), name) {
			t.Errorf("%s lists %s", file, name)
		}
	}
}
