// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// The licences of the npm packages of the web UI are checked by ui/scripts/check-licenses.mjs (issue #660). Its allowed
// list must equal the one of scripts/dependency-licenses.ps1, so that a licence is allowed by one decision for both, and
// its only exception is the one recorded in ADR 0008, decision 4.

var (
	psAllowed     = regexp.MustCompile(`(?m)^\$allowed = '([^']+)'\r?$`)
	npmAllowed    = regexp.MustCompile(`(?m)^export const allowed = \[([^\]]*)\];\r?$`)
	npmExceptions = regexp.MustCompile(`(?m)^export const exceptions = new Map\(\[(.*)\]\);\r?$`)
)

// licenceList splits a comma separated list, drops the quotes and sorts it.
func licenceList(text string) []string {
	var out []string
	for item := range strings.SplitSeq(text, ",") {
		out = append(out, strings.Trim(strings.TrimSpace(item), `"`))
	}
	slices.Sort(out)
	return out
}

func readRepoFile(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoRoot(t), filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(b)
}

func onlyMatch(t *testing.T, re *regexp.Regexp, rel string) string {
	t.Helper()
	m := re.FindAllStringSubmatch(readRepoFile(t, rel), -1)
	if len(m) != 1 {
		t.Fatalf("%s: want exactly one line matching %s, got %d", rel, re, len(m))
	}
	return m[0][1]
}

func TestNpmAllowedLicencesEqualTheGoList(t *testing.T) {
	want := licenceList(onlyMatch(t, psAllowed, "scripts/dependency-licenses.ps1"))
	got := licenceList(onlyMatch(t, npmAllowed, "ui/scripts/check-licenses.mjs"))
	if !slices.Equal(got, want) {
		t.Errorf("ui/scripts/check-licenses.mjs allows %q, scripts/dependency-licenses.ps1 allows %q", got, want)
	}
}

func TestNpmLicenceExceptionIsTheRecordedOne(t *testing.T) {
	if got, want := onlyMatch(t, npmExceptions, "ui/scripts/check-licenses.mjs"), `["caniuse-lite", "CC-BY-4.0"]`; got != want {
		t.Errorf("exceptions = %s, want only %s (a new one needs a recorded decision in ADR 0008)", got, want)
	}
	adr := readRepoFile(t, "docs/adr/0008-license-strategy.md")
	if !strings.Contains(adr, "`caniuse-lite`") || !strings.Contains(adr, "CC-BY-4.0") {
		t.Error("docs/adr/0008-license-strategy.md does not record the exception caniuse-lite, CC-BY-4.0")
	}
}

// workflowJobRuns returns the run texts of the steps of one job, joined, and fails when the job is missing.
func workflowJobRuns(t *testing.T, rel, job string) string {
	t.Helper()
	var wf struct {
		Jobs map[string]struct {
			Steps []struct {
				Run string `yaml:"run"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal([]byte(readRepoFile(t, rel)), &wf); err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	j, ok := wf.Jobs[job]
	if !ok {
		t.Fatalf("%s has no job %s", rel, job)
	}
	var runs []string
	for _, s := range j.Steps {
		runs = append(runs, s.Run)
	}
	return strings.Join(runs, "\n")
}

func TestNpmLicenceCheckRunsInTheWorkflows(t *testing.T) {
	for _, w := range []struct{ rel, job string }{
		{".github/workflows/ci.yml", "web-e2e"},
		{".github/workflows/license.yml", "npm-dependencies"},
	} {
		runs := workflowJobRuns(t, w.rel, w.job)
		for _, dir := range []string{"ui", "sdk/control-api-ts"} {
			if want := "(cd " + dir + " && pnpm licenses list --prod --json) >"; !strings.Contains(runs, want) {
				t.Errorf("%s job %s does not run %q", w.rel, w.job, want)
			}
		}
		if n := strings.Count(runs, "node ui/scripts/check-licenses.mjs "); n != 2 {
			t.Errorf("%s job %s runs check-licenses.mjs %d times, want 2 (ui and the SDK)", w.rel, w.job, n)
		}
	}
	// A node test that no workflow names never runs.
	runs := workflowJobRuns(t, ".github/workflows/ci.yml", "web-e2e")
	tests, err := filepath.Glob(filepath.Join(repoRoot(t), "ui", "scripts", "*.test.mjs"))
	if err != nil || len(tests) < 3 {
		t.Fatalf("found %d node tests in ui/scripts (%v), want at least 3", len(tests), err)
	}
	for _, f := range tests {
		if name := "scripts/" + filepath.Base(f); !strings.Contains(runs, name) {
			t.Errorf(".github/workflows/ci.yml job web-e2e does not run ui/%s", name)
		}
	}
}
