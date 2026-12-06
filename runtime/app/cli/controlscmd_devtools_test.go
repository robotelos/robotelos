// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build devtools

package cli

import (
	"bytes"
	"context"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/internal/repo"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

const (
	hollowCrit = `{"kind":"agent_never_said","value":"zzz-nobody-says-this"}`
	saidCrit   = `{"kind":"agent_said","value":"zzz-only-a-real-agent-says-this"}`
)

// row finds the line of the table that starts with the spec id.
func row(t *testing.T, out, id string) string {
	t.Helper()
	for line := range strings.SplitSeq(out, "\n") {
		if f := strings.Fields(line); len(f) > 0 && f[0] == id {
			return line
		}
	}
	t.Fatalf("no table row for %s in:\n%s", id, out)
	return ""
}

func controls(t *testing.T, args ...string) (int, string) {
	t.Helper()
	return testRun(t, append([]string{"test", "controls"}, args...)...)
}

func TestControlsAHollowSpecIsPassedByNopAndMakesTheCommandExitOne(t *testing.T) {
	dir := t.TempDir()
	writeSpec(t, dir, "hollow.json", specJSON("hollow", hollowCrit, ""))
	code, out := controls(t, dir, "--control", "nop")
	if code != 1 {
		t.Fatalf("exit %d, want 1:\n%s", code, out)
	}
	if r := row(t, out, "hollow"); !strings.Contains(r, "WEAK") {
		t.Errorf("row %q must say WEAK", r)
	}
	if !strings.Contains(out, "WEAK specs") || !strings.Contains(out, "1 weak") {
		t.Errorf("the lists and the summary are missing:\n%s", out)
	}
}

func TestControlsASpecThatNeedsWordsIsProvenByEveryControlAndExitsZero(t *testing.T) {
	dir := t.TempDir()
	writeSpec(t, dir, "needs.json", specJSON("needs", saidCrit, ""))
	code, out := controls(t, dir)
	if code != 0 {
		t.Fatalf("exit %d, want 0:\n%s", code, out)
	}
	r := row(t, out, "needs")
	if n := strings.Count(r, "PROVEN"); n != 4 {
		t.Errorf("row %q must be PROVEN by all four controls", r)
	}
	if !strings.Contains(out, "agent_said") || strings.Contains(r, "BY-COUNT") {
		t.Errorf("the failing criterion kind is listed and a said criterion is content proof: %q", r)
	}
	want := "\n1 specs, 4 controls: 4 proven (content), 0 by-count, 0 weak, 0 hollow-observable, 0 not exercised, 0 technical errors\n"
	if !strings.Contains(out, want) {
		t.Errorf("summary line has the wrong shape, want %q in:\n%s", want, out)
	}
}

func TestControlsAFailOnlyFromAgentLanguageIsByCountNotProven(t *testing.T) {
	dir := t.TempDir()
	// always-fail answers in English. A spec that wants German fails it on language alone.
	writeSpec(t, dir, "lang.json", specJSON("lang", `{"kind":"agent_language","value":"de"},{"kind":"agent_never_said","value":"zzz"}`, ""))
	code, out := controls(t, dir, "--control", "always-fail")
	r := row(t, out, "lang")
	if !strings.Contains(r, "BY-COUNT(agent_language)") || strings.Contains(r, "PROVEN") {
		t.Errorf("row %q must be BY-COUNT(agent_language)", r)
	}
	if code != 3 {
		t.Errorf("exit %d, want 3: no cell is proven by content:\n%s", code, out)
	}
	if !strings.Contains(out, "specs proven only by count or language (1)") || !strings.Contains(out, "specs with no content proof by any control (1)") {
		t.Errorf("the lists are missing:\n%s", out)
	}
}

func failing(kinds ...string) e2e.RunResult {
	r := e2e.RunResult{Verdict: evals.VerdictFail}
	for _, k := range kinds {
		r.Findings = append(r.Findings, evals.Finding{Criterion: evals.Criterion{Kind: k}})
	}
	return r
}

func TestClassifyProvenNeedsAFailingKindOutsideTheCountAndLanguageKinds(t *testing.T) {
	for name, tc := range map[string]struct {
		r    e2e.RunResult
		want string
	}{
		"content kind":        {failing("agent_said"), "PROVEN(agent_said)"},
		"content among count": {failing("agent_messages_at_least", "agent_said"), "PROVEN(agent_messages_at_least,agent_said)"},
		"count only":          {failing("agent_messages_at_least"), "BY-COUNT(agent_messages_at_least)"},
		"at most only":        {failing("agent_messages_at_most"), "BY-COUNT(agent_messages_at_most)"},
		"language only":       {failing("agent_language"), "BY-COUNT(agent_language)"},
		"tap":                 {failing("tap"), "BY-COUNT(tap)"},
		"required branch":     {failing("required_branch"), "BY-COUNT(required_branch)"},
		"runner (empty kind)": {failing(""), "BY-COUNT(runner)"},
		"fail without kinds":  {e2e.RunResult{Verdict: evals.VerdictFail}, "BY-COUNT()"},
		"pass":                {e2e.RunResult{Verdict: evals.VerdictPass}, "WEAK"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := classify(tc.r).String(); got != tc.want {
				t.Errorf("classify = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestReportControlsSummaryListsAndExitCodes(t *testing.T) {
	specs := []evals.Spec{{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "d"}}
	names := []string{"x", "y"}
	proven := cell{class: classProven, kinds: []string{"agent_said"}}
	count := cell{class: classByCount, kinds: []string{"agent_language"}}
	for name, tc := range map[string]struct {
		cells    []map[string]cell
		wantCode int
		wantSum  string
	}{
		"weak wins over technical": {
			[]map[string]cell{{"a": {class: classWeak}, "b": {class: classTechnical}, "c": proven, "d": count}, {"a": proven, "b": proven, "c": proven, "d": count}},
			1, "4 specs, 2 controls: 4 proven (content), 2 by-count, 1 weak, 0 hollow-observable, 0 not exercised, 1 technical errors",
		},
		"technical": {
			[]map[string]cell{{"a": proven, "b": {class: classTechnical}, "c": {class: classHollow}, "d": {class: classNotRun}}, {"a": proven, "b": proven, "c": proven, "d": count}},
			4, "4 specs, 2 controls: 4 proven (content), 1 by-count, 0 weak, 1 hollow-observable, 1 not exercised, 1 technical errors",
		},
		"nothing proven by content": {
			[]map[string]cell{{"a": count, "b": count, "c": {class: classHollow}, "d": {class: classNotRun}}, {"a": count, "b": count, "c": count, "d": count}},
			3, "4 specs, 2 controls: 0 proven (content), 6 by-count, 0 weak, 1 hollow-observable, 1 not exercised, 0 technical errors",
		},
		"ok": {
			[]map[string]cell{{"a": proven, "b": proven, "c": proven, "d": proven}, {"a": proven, "b": proven, "c": proven, "d": proven}},
			0, "4 specs, 2 controls: 8 proven (content), 0 by-count, 0 weak, 0 hollow-observable, 0 not exercised, 0 technical errors",
		},
	} {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			err := reportControls(&out, specs, names, tc.cells)
			if code := exitStatus(err, &bytes.Buffer{}); code != tc.wantCode {
				t.Errorf("exit %d, want %d", code, tc.wantCode)
			}
			if !strings.Contains(out.String(), "\n"+tc.wantSum+"\n") {
				t.Errorf("summary %q not in:\n%s", tc.wantSum, out.String())
			}
			for _, h := range []string{"WEAK specs", "HOLLOW-OBSERVABLE specs", "specs with no content proof by any control", "specs proven only by count or language"} {
				if !strings.Contains(out.String(), h) {
					t.Errorf("list %q missing", h)
				}
			}
		})
	}
}

func TestControlsACancelledRunExitsFive(t *testing.T) {
	dir := t.TempDir()
	writeSpec(t, dir, "a.json", specJSON("a", saidCrit, ""))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var out bytes.Buffer
	err := run(ctx, []string{"test", "controls", dir, "--control", "nop"}, &out, &out, func(string) string { return "" })
	if code := exitStatus(err, &out); code != 5 {
		t.Fatalf("exit %d, want 5:\n%s", code, out.String())
	}
}

func TestLoadControlSpecsReadsASingleFileAndRefusesABadOne(t *testing.T) {
	dir := t.TempDir()
	p := writeSpec(t, dir, "one.json", specJSON("one", saidCrit, ""))
	specs, err := loadControlSpecs(p)
	if err != nil || len(specs) != 1 || specs[0].ID != "one" {
		t.Fatalf("got %v, %v", specs, err)
	}
	bad := writeSpec(t, dir, "bad.json", "{not json")
	if _, err := loadControlSpecs(bad); err == nil {
		t.Error("a file that does not decode must be refused")
	}
}

func TestControlsAStateOnlySpecIsHollowObservableAndNothingProvenExitsThree(t *testing.T) {
	dir := t.TempDir()
	writeSpec(t, dir, "state.json", specJSON("state", stateCrit, ""))
	code, out := controls(t, dir, "--control", "nop")
	if code != 3 {
		t.Fatalf("exit %d, want 3:\n%s", code, out)
	}
	if r := row(t, out, "state"); !strings.Contains(r, "HOLLOW-OBSERVABLE") {
		t.Errorf("row %q must say HOLLOW-OBSERVABLE", r)
	}
	if !strings.Contains(out, "specs with no content proof by any control (1)") {
		t.Errorf("the list of specs with no content proof is missing:\n%s", out)
	}
}

func TestControlsASpecWithExpectedEffectsIsNotExercisedWithoutAnEffectsReader(t *testing.T) {
	dir := t.TempDir()
	writeSpec(t, dir, "fx.json", specJSON("fx", saidCrit, `"expected_effects":[{"capability":"taxi.book","count":1}],`))
	_, out := controls(t, dir, "--control", "nop")
	if r := row(t, out, "fx"); !strings.Contains(r, "NOT EXERCISED") {
		t.Errorf("row %q must say NOT EXERCISED", r)
	}
}

func TestControlsUsageErrorsExitWithTwo(t *testing.T) {
	dir := t.TempDir()
	writeSpec(t, dir, "a.json", specJSON("a", hollowCrit, ""))
	empty := t.TempDir()
	for name, args := range map[string][]string{
		"no path":         {},
		"bad path":        {filepath.Join(dir, "missing")},
		"no specs":        {empty},
		"unknown control": {dir, "--control", "nope"},
		"unknown profile": {dir, "--profile", "fast"},
		"unknown flag":    {dir, "--bogus"},
		"two paths":       {dir, dir},
	} {
		t.Run(name, func(t *testing.T) {
			if code, out := controls(t, args...); code != 2 {
				t.Fatalf("exit %d, want 2:\n%s", code, out)
			}
		})
	}
}

// The control runs over the specs of this repository must come back, with every cell classified and no
// technical error. What the table says about weak specs is not asserted here: that is the finding.
func TestControlsOverTheRepositorySpecsCompleteWithoutATechnicalError(t *testing.T) {
	if testing.Short() {
		t.Skip("runs every control over every repository spec")
	}
	start := time.Now()
	code, out := controls(t, repo.Path(t, "runtime", "internal", "evalkit", "e2e", "testdata", "specs"))
	took := time.Since(start)
	t.Logf("exit %d in %s\n%s", code, took.Round(time.Second), out)
	if took > 120*time.Second {
		t.Errorf("took %s, want at most 120s", took)
	}
	if code == 4 || strings.Contains(out, "TECHNICAL_ERROR") {
		t.Errorf("a control run ended in a technical error (exit %d)", code)
	}
	if !regexp.MustCompile(`(?m)^\d+ specs?, `).MatchString(out) {
		t.Errorf("the summary line is missing:\n%s", out)
	}
	if !strings.Contains(out, "approval-yes") {
		t.Errorf("the table is missing:\n%s", out)
	}
}

func TestControlsSayWhyASpecWithAPersonaRefIsNotExercised(t *testing.T) {
	dir := t.TempDir()
	writeSpec(t, dir, "a.json", specJSON("a", failCrit, `"persona_ref":"personas/p.json",`))
	code, out := controls(t, dir, "--control", "nop")
	if code != 3 || !strings.Contains(out, classNotRun) || !strings.Contains(out, "a: UNRUNNABLE: it has persona_ref") {
		t.Errorf("exit %d:\n%s", code, out)
	}
}
