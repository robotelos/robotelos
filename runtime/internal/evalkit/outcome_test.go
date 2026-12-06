// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evalkit_test

import (
	"context"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

func narratorOutcome(t *testing.T, w *writer, graders []evalkit.Grader, c evalkit.NarratorCase) (evals.Verdict, evalkit.GraderMetrics) {
	t.Helper()
	r := evalkit.RunNarrator(context.Background(), w, []evalkit.NarratorCase{c}, evalkit.Options{K: 1}, graders...)
	return r.Cases[0].Runs[0].Outcome, r.Metrics
}

func TestEveryRunOfTheNarratorTargetHasAVerdictOfItsOwn(t *testing.T) {
	w := &writer{by: map[string]string{"clean": "Done, it is set.", "leak": "Done. The id is rem_83b6e7eb6232d034.", "notjson": "NOT JSON"}}
	graders := evalkit.NarratorGraders()
	for name, tt := range map[string]struct {
		user    string
		graders []evalkit.Grader
		want    evals.Verdict
	}{
		"every grader passed":                  {"clean", graders, evals.VerdictPass},
		"a grader failed":                      {"leak", graders, evals.VerdictFail},
		"the answer was no message: the model": {"notjson", graders, evals.VerdictFail},
		"the call failed: not the model":       {"nobody-scripted-this", graders, evals.VerdictTechnicalError},
		"nothing to judge it by":               {"clean", nil, evals.VerdictUnrunnable},
	} {
		if got, _ := narratorOutcome(t, w, tt.graders, goalCase("c", tt.user)); got != tt.want {
			t.Errorf("%s: %s, want %s", name, got, tt.want)
		}
	}
	_, m := narratorOutcome(t, w, graders, goalCase("c", "nobody-scripted-this"))
	if m.TechnicalErrors != 1 || m.Unusable != 1 {
		t.Errorf("a failed call is counted as a technical error, and still as unusable for the old baselines: %+v", m)
	}
	_, m = narratorOutcome(t, w, nil, goalCase("c", "clean"))
	if m.Unrunnable != 1 {
		t.Errorf("%+v", m)
	}
}

func TestEveryPlanningHasAVerdictOfItsOwn(t *testing.T) {
	good := planCase("good", "Remind me tomorrow at 9", evalkit.PlannerWant{Status: "CLARIFY", Missing: []string{"reminder.create/at"}})
	wrong := planCase("wrong", "Send mail", evalkit.PlannerWant{Status: "CLARIFY", Missing: []string{"reminder.create/at"}})
	down := planCase("down", "Down", evalkit.PlannerWant{Status: "CLARIFY"})
	broken := planCase("broken", "x", evalkit.PlannerWant{Status: "CLARIFY"})
	broken.Now = "yesterday-ish"
	m := &planner{by: map[string][]string{"Remind me tomorrow at 9": {askWhen}, "Send mail": {noMail}, "Down": {"ERROR"}}}
	r := evalkit.RunPlanner(context.Background(), m, evalkit.PlannerCatalog(), []evalkit.PlannerCase{good, wrong, down, broken}, evalkit.Options{K: 1}, evalkit.PlannerGraders()...)
	got := map[string]evals.Verdict{}
	for _, c := range r.Cases {
		got[c.Case.ID] = c.Runs[0].Outcome
	}
	want := map[string]evals.Verdict{"good": evals.VerdictPass, "wrong": evals.VerdictFail, "down": evals.VerdictTechnicalError, "broken": evals.VerdictUnrunnable}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("%s: %s, want %s", id, got[id], w)
		}
	}
	if r.Metrics.TechnicalErrors != 1 || r.Metrics.Unrunnable != 1 {
		t.Errorf("%+v", r.Metrics)
	}
}

func TestEveryRunOfTheInterpreterTargetHasAVerdictOfItsOwn(t *testing.T) {
	r := evalkit.RunInterpreter(context.Background(), model(), cases(), evalkit.Options{K: 1})
	got := map[string]evals.Verdict{}
	for _, c := range r.Cases {
		got[c.Case.ID] = c.Runs[0].Outcome
	}
	for id, w := range map[string]evals.Verdict{
		"c1": evals.VerdictPass,
		"c6": evals.VerdictFail,           // the wrong label
		"c8": evals.VerdictTechnicalError, // the model could not be reached
		"c9": evals.VerdictFail,           // the answer was no interpretation
	} {
		if got[id] != w {
			t.Errorf("%s: %s, want %s", id, got[id], w)
		}
	}
	if r.Metrics.TechnicalErrors != 1 || r.Metrics.Unusable != 2 {
		t.Errorf("%+v", r.Metrics)
	}
}

func TestEveryReportSaysHowStrongItsEvidenceIsAndRefusesToBeComparedAcrossLevels(t *testing.T) {
	ctx := context.Background()
	live := evalkit.Options{K: 1, Evidence: evals.EvidenceL3}
	scripted := evalkit.Options{K: 1, Evidence: evals.EvidenceL1}

	ir, is := evalkit.RunInterpreter(ctx, model(), cases(), live), evalkit.RunInterpreter(ctx, model(), cases(), scripted)
	if ir.Evidence != evals.EvidenceL3 {
		t.Errorf("%q", ir.Evidence)
	}
	if regs := evalkit.Compare(ir, is, evalkit.Tolerance{}); len(regs) != 1 || !strings.Contains(regs[0], "evidence") {
		t.Errorf("%v", regs)
	}

	w := &writer{by: map[string]string{"clean": "Done."}}
	nc := []evalkit.NarratorCase{goalCase("c1", "clean")}
	nr := evalkit.RunNarrator(ctx, w, nc, live, evalkit.NarratorGraders()...)
	ns := evalkit.RunNarrator(ctx, w, nc, scripted, evalkit.NarratorGraders()...)
	if regs := evalkit.CompareGraders(nr, ns, evalkit.GraderTolerance{}); len(regs) != 1 || !strings.Contains(regs[0], "evidence") {
		t.Errorf("%v", regs)
	}

	pm := &planner{by: map[string][]string{"Send mail": {noMail}}}
	pc := []evalkit.PlannerCase{planCase("p", "Send mail", evalkit.PlannerWant{Status: "UNSUPPORTED"})}
	pr := evalkit.RunPlanner(ctx, pm, evalkit.PlannerCatalog(), pc, live, evalkit.PlannerGraders()...)
	ps := evalkit.RunPlanner(ctx, pm, evalkit.PlannerCatalog(), pc, scripted, evalkit.PlannerGraders()...)
	if regs := evalkit.ComparePlanner(pr, ps, evalkit.GraderTolerance{}); len(regs) != 1 || !strings.Contains(regs[0], "evidence") {
		t.Errorf("%v", regs)
	}

	// A report that states no level, such as a baseline saved before this field, is not refused.
	if regs := evalkit.Compare(evalkit.RunInterpreter(ctx, model(), cases(), evalkit.Options{K: 1}), ir, evalkit.Tolerance{}); len(regs) != 0 {
		t.Errorf("%v", regs)
	}
}

func TestMoreUnrunnableRunsThanTheBaselineIsARegression(t *testing.T) {
	w := &writer{by: map[string]string{"clean": "Done."}}
	nc := []evalkit.NarratorCase{goalCase("c1", "clean")}
	base := evalkit.RunNarrator(context.Background(), w, nc, evalkit.Options{K: 1}, evalkit.NarratorGraders()...)
	cur := evalkit.RunNarrator(context.Background(), w, nc, evalkit.Options{K: 1}) // no grader: nothing was judged
	regs := evalkit.CompareGraders(base, cur, evalkit.GraderTolerance{})
	if len(regs) == 0 || !strings.Contains(strings.Join(regs, "\n"), "unrunnable") {
		t.Errorf("%v", regs)
	}
}
