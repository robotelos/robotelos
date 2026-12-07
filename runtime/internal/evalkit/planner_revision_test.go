// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evalkit_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/internal/evalkit"
)

const tableDone = `{"date":"2026-11-20","time":"19:00","party_size":2}`

func revisionCase(change string) evalkit.PlannerCase {
	c := planCase("rev", "Book a table for two on Friday at 19:00 and a taxi to Luigi's at 18:30",
		evalkit.PlannerWant{Status: "PLAN", Capabilities: []string{"restaurant.reserve", "route.walk"}})
	c.Done = []taskplanner.DoneStep{{Key: "table", Capability: "restaurant.reserve", Input: json.RawMessage(tableDone)}}
	c.Change = change
	return c
}

const walkAnswer = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Get to Luigi's"},"steps":[{"key":"on_foot","capability":"route.walk","input":{"to":"Luigi's"},"dependsOn":["table"]}]}`

// A case with steps that are done and a change is a revision: the model is told what is done and what
// changed, and the answer is merged with what took effect.
func TestARevisionCaseIsAskedWithWhatIsDoneAndJudgedAgainstIt(t *testing.T) {
	c := revisionCase("Forget the taxi, I will walk")
	p := &planner{by: map[string][]string{c.Request: {walkAnswer}}}
	r := evalkit.RunPlanner(context.Background(), p, evalkit.PlannerCatalog(), []evalkit.PlannerCase{c}, evalkit.Options{K: 1}, evalkit.PlannerGraders()...)
	run := r.Cases[0].Runs[0]
	if run.Outcome != "PASS" {
		t.Fatalf("a plan for the rest of the work, merged with the table: %v %v", run.Outcome, run.Verdicts)
	}
	if len(p.users) == 0 || !strings.Contains(p.users[0], "<done>") || !strings.Contains(p.users[0], "table: restaurant.reserve") || !strings.Contains(p.users[0], "<change>Forget the taxi, I will walk</change>") {
		t.Errorf("the model is shown what is done and what changed:\n%v", p.users)
	}
}

func TestAnAnswerThatTakesTheKeyOfADoneStepIsRepairedLikeAnyFault(t *testing.T) {
	c := revisionCase("Forget the taxi, I will walk")
	clash := strings.Replace(walkAnswer, `"key":"on_foot"`, `"key":"table"`, 1)
	p := &planner{by: map[string][]string{c.Request: {clash, walkAnswer}}}
	r := evalkit.RunPlanner(context.Background(), p, evalkit.PlannerCatalog(), []evalkit.PlannerCase{c}, evalkit.Options{K: 1}, evalkit.PlannerGraders()...)
	run := r.Cases[0].Runs[0]
	if run.Calls != 2 || run.Outcome != "FAIL" || run.Verdicts[evalkit.GraderFirstTry].Pass {
		t.Errorf("the first answer is a fault, the second is taken: calls %d, %v", run.Calls, run.Verdicts)
	}
	if !run.Verdicts[evalkit.GraderCapability].Pass {
		t.Errorf("and it is right: %+v", run.Verdicts[evalkit.GraderCapability])
	}
}

const gone = `The fact "table.status" was "confirmed" and is now "cancelled".`

func factCase(want evalkit.PlannerWant) evalkit.PlannerCase {
	c := planCase("fact", "Book a table for two on Friday at 19:00 and a taxi to Luigi's at 18:30", want)
	c.Done = []taskplanner.DoneStep{{Key: "table", Capability: "restaurant.reserve", Input: json.RawMessage(tableDone), Stale: true}}
	c.Change = gone
	return c
}

const tableAgainAndTaxi = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A table and a taxi"},"steps":[
  {"key":"table_again","capability":"restaurant.reserve","input":{"date":"2026-11-20","time":"19:00","party_size":2}},
  {"key":"by_taxi","capability":"taxi.book","input":{"date":"2026-11-20","time":"18:30","destination":"Luigi's"},"dependsOn":["table_again"]}]}`

// What a change of a fact puts in question is shown to the model as stale, what it does not touch as
// unchanged, and the grader judges what the model ADDED, because a kept step makes the capabilities of
// the whole plan look right when the model planned nothing again.
func TestAChangedFactIsShownAsStaleAndUnchangedAndTheGraderReadsWhatWasAdded(t *testing.T) {
	c := factCase(evalkit.PlannerWant{Status: "PLAN", Capabilities: []string{"restaurant.reserve", "taxi.book"}, Added: []string{"restaurant.reserve", "taxi.book"}, After: []string{"taxi.book after restaurant.reserve"}})
	p := &planner{by: map[string][]string{c.Request: {tableAgainAndTaxi}}}
	r := evalkit.RunPlanner(context.Background(), p, evalkit.PlannerCatalog(), []evalkit.PlannerCase{c}, evalkit.Options{K: 1}, evalkit.PlannerGraders()...)
	run := r.Cases[0].Runs[0]
	if run.Outcome != "PASS" {
		t.Fatalf("the table is booked again and the taxi after it: %v %v", run.Outcome, run.Verdicts)
	}
	if !strings.Contains(p.users[0], "table: restaurant.reserve") || !strings.Contains(p.users[0], " STALE") || !strings.Contains(p.users[0], gone) {
		t.Errorf("the model is told that the table is stale and what changed:\n%v", p.users)
	}

	// A model that plans only the taxi leaves the stale table as the only table: the capabilities of the
	// plan are the same, and only what was added shows the fault.
	only := `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A taxi"},"steps":[{"key":"by_taxi","capability":"taxi.book","input":{"date":"2026-11-20","time":"18:30","destination":"Luigi's"}}]}`
	p = &planner{by: map[string][]string{c.Request: {only}}}
	run = evalkit.RunPlanner(context.Background(), p, evalkit.PlannerCatalog(), []evalkit.PlannerCase{c}, evalkit.Options{K: 1}, evalkit.PlannerGraders()...).Cases[0].Runs[0]
	if run.Outcome != "FAIL" || run.Verdicts[evalkit.GraderAdded].Pass || !run.Verdicts[evalkit.GraderCapability].Pass {
		t.Errorf("the capabilities look right but the table was not planned again: %v %+v", run.Outcome, run.Verdicts)
	}
}

func TestAStepThatStaysIsToldToTheModelAndNotPlannedAgain(t *testing.T) {
	c := factCase(evalkit.PlannerWant{Status: "PLAN", Capabilities: []string{"restaurant.reserve", "taxi.book"}, Added: []string{"restaurant.reserve"}})
	c.Unchanged = []taskplanner.DoneStep{{Key: "taxi", Capability: "taxi.book", Input: json.RawMessage(`{"date":"2026-11-20","time":"18:30","destination":"Luigi's"}`)}}
	again := `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A table"},"steps":[{"key":"table_again","capability":"restaurant.reserve","input":{"date":"2026-11-20","time":"19:00","party_size":2}}]}`
	p := &planner{by: map[string][]string{c.Request: {again}}}
	run := evalkit.RunPlanner(context.Background(), p, evalkit.PlannerCatalog(), []evalkit.PlannerCase{c}, evalkit.Options{K: 1}, evalkit.PlannerGraders()...).Cases[0].Runs[0]
	if run.Outcome != "PASS" {
		t.Fatalf("only the table is planned again: %v %v", run.Outcome, run.Verdicts)
	}
	if !strings.Contains(p.users[0], "<unchanged>\ntaxi: taxi.book") {
		t.Errorf("the model is told that the taxi stays:\n%v", p.users)
	}
	both := tableAgainAndTaxi // plans the taxi that stays, under a new key
	p = &planner{by: map[string][]string{c.Request: {both}}}
	run = evalkit.RunPlanner(context.Background(), p, evalkit.PlannerCatalog(), []evalkit.PlannerCase{c}, evalkit.Options{K: 1}, evalkit.PlannerGraders()...).Cases[0].Runs[0]
	if run.Verdicts[evalkit.GraderAdded].Pass {
		t.Errorf("a taxi planned again although it stays is a fault: %+v", run.Verdicts[evalkit.GraderAdded])
	}
}
