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

// softphonePath is the standalone SIP phone (issue 716). It must stay usable without the lab around it, so it may import only the
// standard library, pion/rtp, voice/rtp, voice/rtp/jitter (the jitter buffer of the received audio, issue 963), voice/rtp/rtcp (the
// reports and the receive statistics, issue 964), the message, transport and transaction package of sipgo (ADR 0051, amendment of
// 2026-12-17) and wmnsk/milenage for IMS AKA (issue 731), tests included, and never the lab or the voice service.
const softphonePath = modulePath + "voice/softphone"

// softphoneAllowed are the imports outside the standard library that voice/softphone may have.
var softphoneAllowed = []string{
	"github.com/pion/rtp", modulePath + "voice/rtp", modulePath + "voice/rtp/jitter", modulePath + "voice/rtp/rtcp", softphonePath, "github.com/emiago/sipgo/sip", "github.com/wmnsk/milenage",
}

// softphoneForbidden are named in the message, because they are why the rule exists.
var softphoneForbidden = []string{"voice/phonelab", "voice/asterisk", "voice/caller", "voice/gateway", "voice/participation"}

// softphoneImportProblems returns one line per import of a file (by path) that voice/softphone may not have.
func softphoneImportProblems(files map[string][]string) []string {
	var problems []string
	for file, imports := range files {
		for _, p := range imports {
			first, _, _ := strings.Cut(p, "/")
			if !strings.Contains(first, ".") || slices.Contains(softphoneAllowed, p) {
				continue
			}
			why := "only the standard library, pion/rtp, voice/rtp, voice/rtp/jitter, voice/rtp/rtcp, sipgo/sip and wmnsk/milenage are allowed"
			for _, f := range softphoneForbidden {
				if p == modulePath+f || strings.HasPrefix(p, modulePath+f+"/") {
					why = "the phone must not depend on " + f
				}
			}
			problems = append(problems, fmt.Sprintf("%s imports %s: %s", file, p, why))
		}
	}
	slices.Sort(problems)
	return problems
}

func TestTheSoftphoneImportsNeitherTheLabNorTheVoiceService(t *testing.T) {
	root := repo.Path(t, "voice", "softphone")
	fset := token.NewFileSet()
	files := map[string][]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		name := filepath.ToSlash(path)
		files[name] = []string{}
		for _, imp := range f.Imports {
			p, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				return fmt.Errorf("unquote an import of %s: %w", path, err)
			}
			files[name] = append(files[name], p)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk voice/softphone: %v", err)
	}
	if len(files) < 2 {
		t.Fatalf("%d Go files in voice/softphone: the package moved", len(files))
	}
	for _, problem := range softphoneImportProblems(files) {
		t.Error(problem)
	}
}

func TestTheSoftphoneImportCheckReportsTheLabAndForeignModules(t *testing.T) {
	got := softphoneImportProblems(map[string][]string{
		"call.go": {"net", "github.com/pion/rtp", modulePath + "voice/rtp", modulePath + "voice/rtp/rtcp", modulePath + "voice/phonelab"},
		"x.go":    {modulePath + "voice/participation/recordtest", "github.com/emiago/sipgo"},
		"sip.go":  {"github.com/emiago/sipgo/sip"},
		"aka.go":  {"github.com/wmnsk/milenage", "crypto/subtle"},
	})
	if len(got) != 3 || !strings.Contains(got[0], "must not depend on voice/phonelab") ||
		!strings.Contains(got[1], "sipgo") || !strings.Contains(got[2], "must not depend on voice/participation") {
		t.Errorf("problems %q, want the lab, participation and sipgo", got)
	}
}
