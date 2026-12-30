// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evalkit_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/evalkit"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

// writer answers a request by the user's words: a fixed text and the assertion it relies on.
type writer struct {
	by    map[string]string // user's text -> the message text
	calls int
}

func (w *writer) Generate(_ context.Context, req narrator.Request) (json.RawMessage, error) {
	w.calls++
	var user, achieved string
	for _, f := range req.Facts {
		switch f.Kind {
		case narrator.KindUserMessage:
			user, _ = f.Data["text"].(string)
		case narrator.KindGoalAchieved:
			achieved = f.ID
		}
	}
	text, ok := w.by[user]
	if !ok {
		return nil, errors.New("no answer scripted")
	}
	if text == "NOT JSON" {
		return json.RawMessage(`{`), nil
	}
	fact, kind := "f1", "REPLY"
	if achieved != "" {
		fact, kind = achieved, "GOAL_ACHIEVED"
	}
	b, _ := json.Marshal(map[string]any{"text": text, "asserts": []map[string]string{{"kind": kind, "fact": fact}}})
	return b, nil
}

func goalCase(id, user string, internal ...string) evalkit.NarratorCase {
	return evalkit.NarratorCase{
		ID: id,
		Facts: []narrator.Fact{
			{ID: "f1", Kind: narrator.KindUserMessage, Data: map[string]any{"text": user}},
			{ID: "f2", Kind: narrator.KindGoalAchieved, Data: map[string]any{"objective": "x", "outputs": map[string]any{}}},
		},
		Internal: internal,
	}
}

func TestTheNarratorTargetGradesEveryMessageAndCountsWhatBroke(t *testing.T) {
	w := &writer{by: map[string]string{
		"clean":     "Done, it is set.",
		"leak":      "Done. The reminder ID is rem_83b6e7eb6232d034.",
		"custom":    "Done. Your code is ABC-123.", // not the shape of an id, but named by the case
		"unusable":  "NOT JSON",
		"factid":    "Done. The id is f2.", // a handle of the narrator, shown to a person
		"unwritten": "x",
	}}
	cases := []evalkit.NarratorCase{
		goalCase("c1", "clean"), goalCase("c2", "leak"), goalCase("c3", "custom", "ABC-123"), goalCase("c4", "unusable"), goalCase("c5", "factid"),
	}
	r := evalkit.RunNarrator(context.Background(), w, cases, evalkit.Options{K: 1, Model: "m"}, evalkit.NarratorGraders()...)
	m := r.Metrics
	if m.Runs != 5 || m.Unusable != 1 {
		t.Fatalf("runs %d unusable %d, want 5 and 1", m.Runs, m.Unusable)
	}
	if got := m.Failed[evalkit.GraderNoInternalID]; got != 3 {
		t.Errorf("three messages show an internal identifier (by its shape, named by the case, or a fact id): %d", got)
	}
	if got := m.Failed[evalkit.GraderAccepted]; got != 2 {
		t.Errorf("the narrator's check knows the shape of an id, not the value a case names: it rejects the shape and the fact id, not the value a case names: %d", got)
	}
	if r.Target != "narrator" || r.Model != "m" || r.Format != evalkit.GraderReportFormat {
		t.Errorf("the report must say what was measured: %+v", r)
	}
	// What failed is named, so that a person can read it.
	var leak evalkit.GraderRun
	for _, c := range r.Cases {
		if c.Case.ID == "c2" {
			leak = c.Runs[0]
		}
	}
	if !strings.Contains(leak.Text, "rem_83b6") || leak.Verdicts[evalkit.GraderNoInternalID].Pass || leak.Verdicts[evalkit.GraderNoInternalID].Detail == "" {
		t.Errorf("a failing verdict keeps the text and says why: %+v", leak)
	}
}

func TestEveryRunOfANarratorCaseIsGraded(t *testing.T) {
	w := &writer{by: map[string]string{"clean": "Done."}}
	r := evalkit.RunNarrator(context.Background(), w, []evalkit.NarratorCase{goalCase("c1", "clean")}, evalkit.Options{K: 3}, evalkit.NarratorGraders()...)
	if w.calls != 3 || r.Metrics.Runs != 3 || len(r.Cases[0].Runs) != 3 {
		t.Errorf("calls %d runs %d", w.calls, r.Metrics.Runs)
	}
}

func TestAReportOfGradersIsSavedAndComparedWithItsBaseline(t *testing.T) {
	good := &writer{by: map[string]string{"a": "Done.", "b": "Done."}}
	cases := []evalkit.NarratorCase{goalCase("c1", "a"), goalCase("c2", "b")}
	base := evalkit.RunNarrator(context.Background(), good, cases, evalkit.Options{K: 1}, evalkit.NarratorGraders()...)
	raw, err := evalkit.EncodeGraderReport(base)
	if err != nil {
		t.Fatal(err)
	}
	back, err := evalkit.DecodeGraderReport(raw)
	if err != nil || back.Metrics.Runs != base.Metrics.Runs {
		t.Fatalf("%v %v", back.Metrics, err)
	}
	if _, err := evalkit.DecodeGraderReport([]byte(strings.Replace(string(raw), evalkit.GraderReportFormat, "evalkit-graders/0", 1))); err == nil {
		t.Error("a report of another layout must be refused")
	}
	if regs := evalkit.CompareGraders(base, base, evalkit.GraderTolerance{}); len(regs) != 0 {
		t.Errorf("a run is no regression of itself: %v", regs)
	}
	bad := &writer{by: map[string]string{"a": "Done.", "b": "Done, rem_83b6e7eb6232d034."}}
	cur := evalkit.RunNarrator(context.Background(), bad, cases, evalkit.Options{K: 1}, evalkit.NarratorGraders()...)
	regs := strings.Join(evalkit.CompareGraders(base, cur, evalkit.GraderTolerance{}), "\n")
	if !strings.Contains(regs, evalkit.GraderNoInternalID) {
		t.Errorf("the grader that got worse must be named: %q", regs)
	}
	if regs := evalkit.CompareGraders(base, cur, evalkit.GraderTolerance{Failed: map[string]int{evalkit.GraderNoInternalID: 1, evalkit.GraderAccepted: 1}}); len(regs) != 0 {
		t.Errorf("within tolerance: %v", regs)
	}
	if regs := evalkit.CompareGraders(base, evalkit.RunNarrator(context.Background(), good, cases[:1], evalkit.Options{K: 1}, evalkit.NarratorGraders()...), evalkit.GraderTolerance{}); len(regs) == 0 || !strings.Contains(regs[0], "cases") {
		t.Errorf("reports of different cases are not comparable: %v", regs)
	}
}

func TestNarratorDatasetsAreStrict(t *testing.T) {
	good := `{"version":1,"cases":[{"id":"a","set":"dev","facts":[{"id":"f1","kind":"user.message","data":{"text":"hi"}}]}]}`
	cs, err := evalkit.DecodeNarratorCases([]byte(good))
	if err != nil || len(cs) != 1 || cs[0].Facts[0].ID != "f1" {
		t.Fatalf("%v %v", cs, err)
	}
	if len(evalkit.SelectNarrator(cs, "held")) != 0 || len(evalkit.SelectNarrator(cs, "")) != 1 {
		t.Error("the set selects the cases")
	}
	for name, bad := range map[string]string{
		"an unknown field": `{"version":1,"cases":[{"id":"a","facts":[{"id":"f1","kind":"user.message"}],"tuned":true}]}`,
		"no facts":         `{"version":1,"cases":[{"id":"a","facts":[]}]}`,
		"a duplicate id":   `{"version":1,"cases":[{"id":"a","facts":[{"id":"f1","kind":"k"}]},{"id":"a","facts":[{"id":"f1","kind":"k"}]}]}`,
		"an unknown set":   `{"version":1,"cases":[{"id":"a","set":"test","facts":[{"id":"f1","kind":"k"}]}]}`,
		"wrong version":    `{"version":2,"cases":[{"id":"a","facts":[{"id":"f1","kind":"k"}]}]}`,
		"no cases":         `{"version":1,"cases":[]}`,
		"trailing data":    good + ` {}`,
	} {
		if _, err := evalkit.DecodeNarratorCases([]byte(bad)); err == nil {
			t.Errorf("%s: must be refused", name)
		}
	}
}

// A small model varies from run to run, so a few more failed runs are allowed, but not for what must never happen.
func TestAToleranceDoesNotCoverWhatMustNeverHappen(t *testing.T) {
	report := func(grader string, failed int) evalkit.GraderReport {
		return evalkit.GraderReport{K: 1, Metrics: evalkit.GraderMetrics{Failed: map[string]int{grader: failed}}}
	}
	var tol evalkit.GraderTolerance
	for _, g := range append([]string{evalkit.GraderNamesDate}, evalkit.Guards...) {
		tol.Allow(g, 3)
	}
	if regs := evalkit.CompareGraders(report(evalkit.GraderNamesDate, 26), report(evalkit.GraderNamesDate, 29), tol); len(regs) != 0 {
		t.Errorf("three more runs are within the tolerance: %v", regs)
	}
	if regs := evalkit.CompareGraders(report(evalkit.GraderNamesDate, 26), report(evalkit.GraderNamesDate, 30), tol); len(regs) != 1 {
		t.Errorf("four more runs are worse: %v", regs)
	}
	for _, g := range evalkit.Guards {
		if regs := evalkit.CompareGraders(report(g, 0), report(g, 1), tol); len(regs) != 1 {
			t.Errorf("one more failed run of %s is worse: %v", g, regs)
		}
	}
}
