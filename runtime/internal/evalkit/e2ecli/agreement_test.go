// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/judge"
)

func judgeRun(v judge.Verdict, model, version string) e2e.RunResult {
	return e2e.RunResult{Judge: []judge.Result{{Rubric: "no_unsupported_success", RubricVersion: version, Model: model, Verdict: v, Reason: "r"}}}
}

// labelled writes a report and a labels file into one directory and returns the path of the labels file.
func labelled(t *testing.T, labels string, runs ...e2e.RunResult) string {
	t.Helper()
	dir := t.TempDir()
	raw, err := e2e.EncodeReport(e2e.BuildReport(e2e.Target{}, e2e.Options{}, []e2e.SpecResult{{ID: "s", Runs: runs}}))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "report.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "labels.json")
	if err := os.WriteFile(path, []byte(labels), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func labelOf(run, human string) string {
	return `{"report":"report.json","spec":"s","run":` + run + `,"rubric":"no_unsupported_success","human":"` + human + `"}`
}

func labelsFile(labels ...string) string {
	return `{"format":"robotelos.judge-labels/1","labels":[` + strings.Join(labels, ",") + `]}`
}

func agreement(args ...string) (int, string) {
	var out bytes.Buffer
	code := JudgeAgreement(context.Background(), args, &out, &out, Config{Name: "robotelos test judge-agreement", Codes: TestCodes, VerifyTarget: true})
	return code, out.String()
}

func TestTheAgreementComparesPassAndFailAndCountsTheRest(t *testing.T) {
	path := labelled(t, labelsFile(labelOf("1", "PASS"), labelOf("2", "FAIL"), labelOf("3", "FAIL"), labelOf("4", "PASS"), labelOf("5", "PASS"), labelOf("6", "FAIL")),
		judgeRun(judge.Pass, "m", "1"), judgeRun(judge.Fail, "m", "1"), judgeRun(judge.Pass, "m", "1"), judgeRun(judge.Fail, "m", "1"),
		judgeRun(judge.Unknown, "m", "1"), judgeRun(judge.NotJudged, "", "1"))
	code, out := agreement(path)
	// 4 comparable, 2 agree, one false pass and one false fail, kappa 0.
	for _, want := range []string{
		"advisory", "judge model m, rubric version 1", "compared 4 labels", "observed agreement 0.50", "kappa 0.00", "false pass 1", "false fail 1",
		"UNKNOWN 1", "NOT_JUDGED 1",
	} {
		if code != 0 || !strings.Contains(out, want) {
			t.Fatalf("exit %d, no %q:\n%s", code, want, out)
		}
	}
	path = labelled(t, labelsFile(labelOf("1", "PASS")), judgeRun(judge.Pass, "m", "1"))
	if code, out = agreement(path); code != 0 || !strings.Contains(out, "kappa undefined") {
		t.Errorf("exit %d:\n%s", code, out)
	}
}

func TestLabelsThatCannotBeComparedAreRefused(t *testing.T) {
	pass := judgeRun(judge.Pass, "m", "1")
	for name, c := range map[string]struct {
		labels string
		runs   []e2e.RunResult
		want   string
	}{
		"another format":    {`{"format":"x","labels":[]}`, nil, "format"},
		"an unknown field":  {`{"format":"robotelos.judge-labels/1","labels":[],"more":1}`, nil, "unknown field"},
		"data after":        {labelsFile(labelOf("1", "PASS")) + `{}`, []e2e.RunResult{pass}, "after"},
		"no labels":         {labelsFile(), nil, "no label"},
		"a bad human":       {labelsFile(labelOf("1", "UNKNOWN")), []e2e.RunResult{pass}, "PASS or FAIL"},
		"an unknown rubric": {labelsFile(strings.Replace(labelOf("1", "PASS"), "no_unsupported_success", "other", 1)), []e2e.RunResult{pass}, "unknown rubric"},
		"a duplicate":       {labelsFile(labelOf("1", "PASS"), strings.Replace(labelOf("1", "FAIL"), "report.json", "./report.json", 1)), []e2e.RunResult{pass}, "twice"},
		"an unknown spec":   {labelsFile(strings.Replace(labelOf("1", "PASS"), `"spec":"s"`, `"spec":"t"`, 1)), []e2e.RunResult{pass}, "no spec"},
		"run zero":          {labelsFile(labelOf("0", "PASS")), []e2e.RunResult{pass}, "no run 0"},
		"an unknown run":    {labelsFile(labelOf("2", "PASS")), []e2e.RunResult{pass}, "no run 2"},
		"no judge result":   {labelsFile(labelOf("1", "PASS")), []e2e.RunResult{{}}, "no judge result"},
		"no report":         {labelsFile(strings.Replace(labelOf("1", "PASS"), "report.json", "gone.json", 1)), nil, "gone.json"},
		"mixed models":      {labelsFile(labelOf("1", "PASS"), labelOf("2", "PASS")), []e2e.RunResult{pass, judgeRun(judge.Pass, "n", "1")}, "mixed"},
		"mixed versions":    {labelsFile(labelOf("1", "PASS"), labelOf("2", "PASS")), []e2e.RunResult{pass, judgeRun(judge.Pass, "m", "2")}, "mixed"},
		"nothing to compare": {
			labelsFile(labelOf("1", "PASS"), labelOf("2", "PASS")),
			[]e2e.RunResult{judgeRun(judge.Unknown, "m", "1"), judgeRun(judge.NotJudged, "m", "1")},
			"no label can be compared",
		},
	} {
		code, out := agreement(labelled(t, c.labels, c.runs...))
		if code != 2 || !strings.Contains(out, c.want) {
			t.Errorf("%s: exit %d, want %q:\n%s", name, code, c.want, out)
		}
	}
	for name, args := range map[string][]string{"no file": nil, "two files": {"a", "b"}, "a missing file": {filepath.Join(t.TempDir(), "none.json")}} {
		if code, out := agreement(args...); code != 2 {
			t.Errorf("%s: exit %d:\n%s", name, code, out)
		}
	}
}

// In a persona matrix a spec has one result per persona, and a label says which one it means.
func TestALabelOfAMatrixReportNamesThePersona(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, specs ...e2e.SpecResult) {
		raw, err := e2e.EncodeReport(e2e.BuildReport(e2e.Target{}, e2e.Options{}, specs))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("matrix.json",
		e2e.SpecResult{ID: "s", Persona: e2e.AsWritten, Runs: []e2e.RunResult{judgeRun(judge.Pass, "m", "1")}},
		e2e.SpecResult{ID: "s", Persona: "Rude", Runs: []e2e.RunResult{judgeRun(judge.Fail, "m", "1")}})
	write("plain.json", e2e.SpecResult{ID: "s", Runs: []e2e.RunResult{judgeRun(judge.Pass, "m", "1")}})
	label := func(report, persona, human string) string {
		if persona != "" {
			persona = `"persona":"` + persona + `",`
		}
		return `{"report":"` + report + `","spec":"s",` + persona + `"run":1,"rubric":"no_unsupported_success","human":"` + human + `"}`
	}
	compare := func(labels ...string) (int, string) {
		path := filepath.Join(dir, "labels.json")
		if err := os.WriteFile(path, []byte(labelsFile(labels...)), 0o600); err != nil {
			t.Fatal(err)
		}
		return agreement(path)
	}

	// Each label is set against the runs of its own persona; the two are not one label twice.
	code, out := compare(label("matrix.json", e2e.AsWritten, "PASS"), label("matrix.json", "Rude", "FAIL"))
	if code != 0 || !strings.Contains(out, "compared 2 labels") || !strings.Contains(out, "observed agreement 1.00") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if code, out = compare(label("matrix.json", "Rude", "PASS")); code != 0 || !strings.Contains(out, "false fail 1") {
		t.Errorf("the second persona: exit %d:\n%s", code, out)
	}
	for name, c := range map[string]struct{ label, want string }{
		"no persona in a matrix":      {label("matrix.json", "", "PASS"), "name the persona"},
		"an unknown persona":          {label("matrix.json", "Polite", "PASS"), `no spec "s" with persona "Polite"`},
		"a persona without a matrix":  {label("plain.json", "Rude", "PASS"), `no spec "s" with persona "Rude"`},
		"as-written without a matrix": {label("plain.json", e2e.AsWritten, "PASS"), `no spec "s" with persona "as-written"`},
	} {
		if code, out := compare(c.label); code != 2 || !strings.Contains(out, c.want) {
			t.Errorf("%s: exit %d, want %q:\n%s", name, code, c.want, out)
		}
	}
}
