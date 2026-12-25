// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evalkit_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/evalkit"
	"github.com/robotelos/robotelos/evalkit/evals"
)

// fallbackReport is a recorded report with one case that wants the set taxi first, then the walk.
func fallbackReport(runs ...evalkit.PlannerRun) evalkit.PlannerReport {
	want := evalkit.PlannerWant{Status: "PLAN", Capabilities: []string{"route.walk", "taxi.book"}, Alternatives: []string{"taxi.book|route.walk"}}
	return evalkit.PlannerReport{Cases: []evalkit.PlannerCaseResult{{Case: evalkit.PlannerCase{ID: "alt", Want: want}, Runs: runs}}}
}

func failed(r evalkit.PlannerRun) evalkit.PlannerRun {
	r.Outcome = evals.VerdictFail
	r.Verdicts = map[string]evalkit.Verdict{evalkit.GraderAlternatives: {Detail: "x"}}
	return r
}

func classOf(t *testing.T, r evalkit.PlannerRun) evalkit.FallbackFailure {
	t.Helper()
	s := evalkit.ClassifyFallback(fallbackReport(r))
	if s.Failed != 1 || len(s.Failures) != 1 {
		t.Fatalf("one failed run is one failure: %+v", s)
	}
	return s.Failures[0]
}

// A failed run is one with an error or with a verdict that does not pass; a case that wants no set
// is not counted at all.
func TestAFailedFallbackRunIsAnErrorOrAVerdictThatDoesNotPass(t *testing.T) {
	verdicts := map[string]evalkit.Verdict{evalkit.GraderAlternatives: {Pass: true}}
	passed := evalkit.PlannerRun{Got: "PLAN", Alternatives: []string{"taxi.book|route.walk"}, Outcome: evals.VerdictPass, Verdicts: verdicts}
	// No verdict of the whole run, one grader failed.
	oldLayout := evalkit.PlannerRun{Got: "PLAN", Verdicts: map[string]evalkit.Verdict{evalkit.GraderAlternatives: {Detail: "missing"}}}
	withError := evalkit.PlannerRun{Error: "the model failed", Outcome: evals.VerdictTechnicalError}
	r := fallbackReport(passed, oldLayout, withError, failed(evalkit.PlannerRun{Got: "CLARIFY"}))
	r.Cases = append(r.Cases, evalkit.PlannerCaseResult{
		Case: evalkit.PlannerCase{ID: "plain", Want: evalkit.PlannerWant{Status: "PLAN", Capability: "taxi.book"}},
		Runs: []evalkit.PlannerRun{failed(evalkit.PlannerRun{Got: "CLARIFY"})},
	})
	s := evalkit.ClassifyFallback(r)
	if s.Runs != 4 || s.Failed != 3 || len(s.Failures) != 3 {
		t.Fatalf("four runs of the case with a set, three failed: %+v", s)
	}
	total := 0
	for _, n := range s.Counts {
		total += n
	}
	if total != s.Failed {
		t.Errorf("the classes add up to the failed runs: %v of %d", s.Counts, s.Failed)
	}
}

// A run that wrote the wanted set with the branches swapped is a wrong order, not a missing set.
func TestASetInTheWrongOrderIsAWrongOrderAndNotNoSet(t *testing.T) {
	f := classOf(t, failed(evalkit.PlannerRun{Got: "PLAN", Alternatives: []string{"route.walk|taxi.book"}}))
	if f.Class != evalkit.FallbackWrongOrder {
		t.Errorf("the branches in the wrong order: %+v", f)
	}
	f = classOf(t, failed(evalkit.PlannerRun{Got: "CLARIFY", ViaSlots: true, PlanSeen: true, PlanAlternatives: []string{"route.walk|taxi.book"}}))
	if f.Class != evalkit.FallbackWrongOrder {
		t.Errorf("the plan behind a question had the branches in the wrong order: %+v", f)
	}
}

// A set the planner refused is "set refused", even when the plan that followed has the wrong order.
func TestARefusedSetIsSetRefusedAndNotAWrongOrder(t *testing.T) {
	f := classOf(t, failed(evalkit.PlannerRun{Got: "PLAN", Calls: 2, Alternatives: []string{"route.walk|taxi.book"}, Feedback: []string{"ALTERNATIVE_OUTCOME"}}))
	if f.Class != evalkit.FallbackSetRefused {
		t.Errorf("a set given back as a fault: %+v", f)
	}
	run := failed(evalkit.PlannerRun{Calls: 3, Feedback: []string{"ALTERNATIVE_BRANCHES", "INPUT"}})
	run.Error = "the planner did not produce a usable plan in 3 calls"
	if f := classOf(t, run); f.Class != evalkit.FallbackSetRefused {
		t.Errorf("a refused set comes before the plan that never came: %+v", f)
	}
}

func TestARunWithoutAUsablePlanIsNoUsablePlan(t *testing.T) {
	ranOut := "the planner did not produce a usable plan in 3 calls"
	run := evalkit.PlannerRun{Calls: 3, Feedback: []string{"INPUT"}, Error: ranOut, Outcome: evals.VerdictFail}
	if f := classOf(t, run); f.Class != evalkit.FallbackNoUsablePlan {
		t.Errorf("the repairs ran out: %+v", f)
	}
}

// A plan without any set, also one written as a sequence or one that became a question, is "no set".
func TestAPlanWithoutASetIsNoSet(t *testing.T) {
	seq := failed(evalkit.PlannerRun{Got: "PLAN", Order: []string{"route.walk after taxi.book"}})
	if f := classOf(t, seq); f.Class != evalkit.FallbackNoSet {
		t.Errorf("a sequence instead of a set: %+v", f)
	}
	asked := failed(evalkit.PlannerRun{Got: "CLARIFY", ViaSlots: true, PlanSeen: true})
	if f := classOf(t, asked); f.Class != evalkit.FallbackNoSet {
		t.Errorf("a plan with no set that became a question: %+v", f)
	}
}

// What fits no class is "other", with its text, apart for the questions the labels made; a question
// whose plan was not recorded says so, and one the model wrote is told apart from it.
func TestARunThatFitsNoClassIsOtherWithItsText(t *testing.T) {
	notRecorded := failed(evalkit.PlannerRun{Got: "CLARIFY", ViaSlots: true, Calls: 2})
	modelAsked := failed(evalkit.PlannerRun{Got: "CLARIFY", Calls: 1})
	refused := failed(evalkit.PlannerRun{Got: "UNSUPPORTED", Calls: 1})
	otherSet := failed(evalkit.PlannerRun{Got: "PLAN", Alternatives: []string{"taxi.book|reminder.create"}})
	oldError := evalkit.PlannerRun{Error: "render: broken"} // an older layout: an error and no verdict
	s := evalkit.ClassifyFallback(fallbackReport(notRecorded, notRecorded, modelAsked, refused, otherSet, oldError))
	if s.Failed != 6 || s.Counts[evalkit.FallbackOther] != 6 {
		t.Fatalf("all six are other: %+v", s)
	}
	texts := map[string]int{}
	slots := 0
	for _, g := range s.Other {
		texts[g.Text] += g.Runs
		if g.ViaSlots {
			slots += g.Runs
		}
	}
	if slots != 2 {
		t.Errorf("the two questions of the labels are apart: %+v", s.Other)
	}
	if len(texts) != 5 {
		t.Errorf("five texts, the same text grouped: %+v", s.Other)
	}
	for _, want := range []string{"not recorded", "the model wrote", "cannot", "taxi.book|reminder.create", "render: broken"} {
		if !slices.ContainsFunc(s.Other, func(g evalkit.FallbackGroup) bool { return strings.Contains(g.Text, want) }) {
			t.Errorf("no text says %q: %+v", want, s.Other)
		}
	}
	for _, f := range s.Failures {
		if f.Codes == "not recorded" && f.Calls != 2 {
			t.Errorf("only a run of several calls without codes has codes not recorded: %+v", f)
		}
	}
	if !slices.ContainsFunc(s.Failures, func(f evalkit.FallbackFailure) bool { return f.Codes == "not recorded" }) {
		t.Errorf("a run of two calls in an old report says its codes were not recorded: %+v", s.Failures)
	}
}

// The run records that a plan was seen and its sets, apart from what the graders read, also when the
// labels of the plan made it a question.
func TestTheRunRecordsThePlanBehindAQuestion(t *testing.T) {
	invent := `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Remind"},"steps":[{"key":"remind","capability":"reminder.create","input":{"text":"Reminder","at":"2026-11-18T09:00:00"},` +
		`"provenance":{"text":{"source":"default","confidence":0.2},"at":{"source":"user","confidence":1}}}]}`
	c := planCase("alt", "tomorrow at 9", evalkit.PlannerWant{Status: "PLAN", Capability: "reminder.create", Alternatives: []string{"reminder.create|reminder.create"}})
	run := runOrder(t, invent, c)
	if run.Got != "CLARIFY" || !run.ViaSlots || !run.PlanSeen || len(run.PlanAlternatives) != 0 {
		t.Fatalf("a plan without a set became a question and is recorded: %+v", run)
	}
	r := evalkit.PlannerReport{Cases: []evalkit.PlannerCaseResult{{Case: c, Runs: []evalkit.PlannerRun{run}}}}
	if s := evalkit.ClassifyFallback(r); s.Counts[evalkit.FallbackNoSet] != 1 {
		t.Errorf("it is no set: %+v", s)
	}
	asked := runOrder(t, askWhen, c)
	if asked.PlanSeen {
		t.Errorf("a question the model wrote has no plan: %+v", asked)
	}
	r.Cases[0].Runs = []evalkit.PlannerRun{asked}
	if s := evalkit.ClassifyFallback(r); s.Counts[evalkit.FallbackOther] != 1 || !strings.Contains(s.Other[0].Text, "the model wrote") {
		t.Errorf("it is other, as a question the model wrote: %+v", s)
	}
}

// A sequence instead of a set (the right-order failure of alt-means-held-en) is no set.
func TestASequenceInsteadOfASetIsRecordedAsNoSet(t *testing.T) {
	seq := `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"To the airport"},"steps":[
	 {"key":"ride","capability":"taxi.book","input":{"date":"2026-11-18","time":"06:00","destination":"Airport"}},
	 {"key":"walk","capability":"route.walk","input":{"to":"Airport"},"dependsOn":["ride"]}]}`
	c := planCase("alt-means", "I need to be at the airport tomorrow at 06:00: a taxi if possible, otherwise the walk to the Airport",
		evalkit.PlannerWant{Status: "PLAN", Capabilities: []string{"route.walk", "taxi.book"}, Alternatives: []string{"taxi.book|route.walk"}})
	run := runOrder(t, seq, c)
	if run.Got != "PLAN" || !run.PlanSeen || run.Verdicts[evalkit.GraderOrder].Pass || run.Verdicts[evalkit.GraderAlternatives].Pass {
		t.Fatalf("a sequence fails the order and the sets: %+v", run)
	}
	r := evalkit.PlannerReport{Cases: []evalkit.PlannerCaseResult{{Case: c, Runs: []evalkit.PlannerRun{run}}}}
	if s := evalkit.ClassifyFallback(r); s.Counts[evalkit.FallbackNoSet] != 1 {
		t.Errorf("it is no set: %+v", s)
	}
}

// The codes given back are recorded, and when the repairs run out the last answer is judged alone
// so that its codes are recorded too.
func TestTheRunRecordsTheFeedbackCodesAndThoseOfTheLastAnswer(t *testing.T) {
	oneBranch := `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A table"},"steps":[
	 {"key":"early","capability":"restaurant.reserve","input":{"date":"2026-11-20","time":"19:00","party_size":2}}],
	 "alternatives":[{"key":"table","branches":["early"]}]}`
	c := alternativesCase(evalkit.PlannerWant{Status: "PLAN", Capabilities: []string{"restaurant.reserve"}, Alternatives: []string{"restaurant.reserve|restaurant.reserve"}})
	p := &planner{by: map[string][]string{c.Request: {oneBranch, nineOrTen(true)}}}
	r := evalkit.RunPlanner(context.Background(), p, evalkit.PlannerCatalog(), []evalkit.PlannerCase{c}, evalkit.Options{K: 1}, evalkit.PlannerGraders()...)
	run := r.Cases[0].Runs[0]
	if run.Calls != 2 || !slices.Contains(run.Feedback, "ALTERNATIVE_BRANCHES") {
		t.Fatalf("the refused set is recorded by its code: %+v", run)
	}
	if s := evalkit.ClassifyFallback(r); s.Counts[evalkit.FallbackSetRefused] != 1 {
		t.Errorf("the run needed a second call after a refused set: %+v", s)
	}

	dependsOn := func(dep string) string {
		return `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A table"},"steps":[
	 {"key":"early","capability":"restaurant.reserve","input":{"date":"2026-11-20","time":"19:00","party_size":2},"dependsOn":["` + dep + `"]}]}`
	}
	p = &planner{by: map[string][]string{c.Request: {dependsOn("nope"), dependsOn(`nope","neither`), oneBranch}}}
	r = evalkit.RunPlanner(context.Background(), p, evalkit.PlannerCatalog(), []evalkit.PlannerCase{c}, evalkit.Options{K: 1}, evalkit.PlannerGraders()...)
	run = r.Cases[0].Runs[0]
	if run.Error == "" || run.Calls != 3 || !slices.Contains(run.Feedback, "ALTERNATIVE_BRANCHES") {
		t.Fatalf("the codes of the last answer, never given back, are recorded: %+v", run)
	}
	if s := evalkit.ClassifyFallback(r); s.Counts[evalkit.FallbackSetRefused] != 1 {
		t.Errorf("the last answer had a refused set: %+v", s)
	}
}

// The split of the recorded baseline: k=2 on the alt-* cases, prompt bc0c6f0c4c57 (task-planner@21).
func TestTheSplitOfTheRecordedBaseline(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "baselines", "planner-qwen3-8b.json"))
	if err != nil {
		t.Fatal(err)
	}
	r, err := evalkit.DecodePlannerReport(raw)
	if err != nil {
		t.Fatal(err)
	}
	s := evalkit.ClassifyFallback(r)
	if s.Runs != 18 || s.Failed != 16 {
		t.Fatalf("18 runs, 16 failed: %+v", s)
	}
	want := map[evalkit.FallbackClass]int{evalkit.FallbackSetRefused: 3, evalkit.FallbackNoSet: 7, evalkit.FallbackOther: 6}
	for _, cl := range []evalkit.FallbackClass{evalkit.FallbackSetRefused, evalkit.FallbackNoUsablePlan, evalkit.FallbackWrongOrder, evalkit.FallbackNoSet, evalkit.FallbackOther} {
		if s.Counts[cl] != want[cl] {
			t.Errorf("%s: %d, want %d", cl, s.Counts[cl], want[cl])
		}
	}
	asked := 0
	for _, o := range s.Other {
		if o.ViaSlots {
			asked += o.Runs
		}
	}
	if asked != 6 {
		t.Errorf("6 of the other runs are needless questions of the labels of a plan with the wanted sets, got %d: %+v", asked, s.Other)
	}
	for _, f := range s.Failures {
		if f.Class == evalkit.FallbackNoSet && !slices.Contains([]string{"alt-table-held-de", "alt-means-taxi-walk-en", "alt-means-held-en", "alt-means-held-de"}, f.Case) {
			t.Errorf("only four cases have no set: %+v", f)
		}
	}
}

// A plan with the wanted sets that failed elsewhere, a question with a plan of other sets, and a run
// with nothing recorded are other too, each with its own text; the questions of the labels come first.
func TestOtherTextsNameWhatThePlanHadAndWhatFailed(t *testing.T) {
	wanted := failed(evalkit.PlannerRun{Got: "PLAN", Alternatives: []string{"taxi.book|route.walk"}})
	wanted.Verdicts = map[string]evalkit.Verdict{evalkit.GraderValues: {Detail: "x"}, evalkit.GraderAlternatives: {Pass: true}}
	asked := failed(evalkit.PlannerRun{Got: "CLARIFY", ViaSlots: true, PlanSeen: true, PlanAlternatives: []string{"taxi.book|reminder.create"}})
	nothing := failed(evalkit.PlannerRun{})
	s := evalkit.ClassifyFallback(fallbackReport(wanted, nothing, asked))
	if len(s.Other) != 3 {
		t.Fatalf("three texts: %+v", s.Other)
	}
	if !s.Other[0].ViaSlots || !strings.Contains(s.Other[0].Text, "a question from the labels of a plan with the sets [taxi.book|reminder.create]") {
		t.Errorf("the question of the labels comes first and names its sets: %+v", s.Other[0])
	}
	texts := s.Other[1].Text + " / " + s.Other[2].Text
	if !strings.Contains(texts, "a plan with the wanted sets that failed [right-values]") || !strings.Contains(texts, "no outcome recorded") {
		t.Errorf("the other texts: %s", texts)
	}
}
