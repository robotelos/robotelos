// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func raw(s string) json.RawMessage { return json.RawMessage(s) }

const (
	badInput      = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[{"key":"remind","capability":"reminder.create","input":{"text":"Call Anna","at":"2026-11-17T09:00:00","extra":1}}]}`
	otherBadInput = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[{"key":"remind","capability":"reminder.create","input":{"at":"2026-11-17T09:00:00"}}]}`
	thirdBadInput = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[{"key":"Bad Key","capability":"reminder.create","input":{"text":"Call Anna","at":"2026-11-17T09:00:00"}}]}`
)

func TestAValidPlanIsTakenAtOnce(t *testing.T) {
	d := NextPlanning([]json.RawMessage{raw(planAnswer)}, answerRegistry(t))
	if d.Kind != DecidePlan || len(d.Proposal.Steps) != 1 || d.Proposal.Goal.Statement == "" {
		t.Fatalf("%+v", d)
	}
}

func TestAVersionOneProposalStillTakesTheOldPath(t *testing.T) {
	v1 := `{"planFormat":"semantic-v1","intent":"GOAL","goal":{"statement":"x","successCriteria":[{"key":"k","fact":"f","op":"exists"}]},"steps":[{"key":"a","capability":"reminder.create","input":{},"dependsOn":[],"produces":{"f":"status"}}]}`
	d := NextPlanning([]json.RawMessage{raw(v1)}, answerRegistry(t))
	if d.Kind != DecideLegacy || len(d.Proposal.Steps) != 1 {
		t.Fatalf("%+v", d)
	}
	if d := NextPlanning([]json.RawMessage{raw(`{"planFormat":"semantic-v1","bogus":1}`)}, answerRegistry(t)); d.Kind != DecideStop {
		t.Errorf("a v1 proposal that does not decode stops: %+v", d)
	}
}

func TestAnAnswerThatIsNoAnswerStopsAndIsNotRepaired(t *testing.T) {
	for name, a := range map[string]string{
		"not json":       `{`,
		"another format": `{"planFormat":"semantic-v9","status":"PLAN"}`,
		"no status":      `{"planFormat":"semantic-v2"}`,
		"cut off":        `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[{"key":"a","capab`,
	} {
		d := NextPlanning([]json.RawMessage{raw(a)}, answerRegistry(t))
		if d.Kind != DecideStop || d.Reason == "" {
			t.Errorf("%s: %+v", name, d)
		}
	}
	if d := NextPlanning(nil, answerRegistry(t)); d.Kind != DecideStop {
		t.Errorf("no answer at all is a defect and stops: %+v", d)
	}
}

func TestAFaultOfTheModelGoesBackWithCodesAndPathsAndASecondTryCanSucceed(t *testing.T) {
	cat := answerRegistry(t)
	d := NextPlanning([]json.RawMessage{raw(badInput)}, cat)
	if d.Kind != DecideAsk || len(d.Feedback) == 0 {
		t.Fatalf("%+v", d)
	}
	found := false
	for _, is := range d.Feedback {
		found = found || (is.Code == CodeInput && is.Path == "steps[0].input/extra" && is.Detail == "UNKNOWN_FIELD")
	}
	if !found {
		t.Errorf("the feedback must name the fault: %+v", d.Feedback)
	}
	d = NextPlanning([]json.RawMessage{raw(badInput), raw(planAnswer)}, cat)
	if d.Kind != DecidePlan {
		t.Errorf("the repaired plan is taken: %+v", d)
	}
}

func TestTheLoopIsBoundedAndStopsOnTheSameFaultTwice(t *testing.T) {
	cat := answerRegistry(t)
	// Different faults each time: asked again until the limit.
	if d := NextPlanning([]json.RawMessage{raw(badInput), raw(otherBadInput)}, cat); d.Kind != DecideAsk {
		t.Errorf("a second, different fault is asked again: %+v", d)
	}
	d := NextPlanning([]json.RawMessage{raw(badInput), raw(otherBadInput), raw(thirdBadInput)}, cat)
	if d.Kind != DecideStop || !strings.Contains(d.Reason, "3") {
		t.Errorf("after %d calls the planner stops and says so: %+v", MaxPlanningCalls, d)
	}
	// The same fault again: no point in asking a third time.
	d = NextPlanning([]json.RawMessage{raw(badInput), raw(badInput)}, cat)
	if d.Kind != DecideStop || !strings.Contains(d.Reason, "same") {
		t.Errorf("the same fault twice stops: %+v", d)
	}
}

func TestAClarificationIsReportedWhenNeededAndAskedAgainWhenNot(t *testing.T) {
	cat := answerRegistry(t)
	ok := `{"planFormat":"semantic-v2","status":"CLARIFY","missing":[{"capability":"reminder.create","field":"at"}],"questions":["At what time?"]}`
	d := NextPlanning([]json.RawMessage{raw(ok)}, cat)
	if d.Kind != DecideClarify || len(d.Questions) != 1 || d.Questions[0] != "At what time?" {
		t.Fatalf("%+v", d)
	}
	invalid := `{"planFormat":"semantic-v2","status":"CLARIFY","missing":[{"capability":"restaurant.book","field":"party_size","reason":"INVALID"}],"questions":["Would 12 people work instead?"]}`
	d = NextPlanning([]json.RawMessage{raw(invalid)}, cat)
	if d.Kind != DecideClarify || len(d.Asks) != 1 || d.Asks[0].Reason != AskInvalid {
		t.Errorf("an out-of-contract value stays distinguishable from a missing one: %+v", d)
	}
	unneeded := `{"planFormat":"semantic-v2","status":"CLARIFY","missing":[{"capability":"restaurant.book","field":"note"}],"questions":["A note?"]}`
	d = NextPlanning([]json.RawMessage{raw(unneeded)}, cat)
	if d.Kind != DecideAsk || !hasIssue(d.Feedback, CodeUnneededClarification) {
		t.Errorf("a question that code can see is not needed goes back: %+v", d)
	}
}

func TestUnsupportedIsReportedWithItsReason(t *testing.T) {
	cat := answerRegistry(t)
	d := NextPlanning([]json.RawMessage{raw(`{"planFormat":"semantic-v2","status":"UNSUPPORTED","reason":"No capability can send email."}`)}, cat)
	if d.Kind != DecideUnsupported || d.Reason != "No capability can send email." {
		t.Fatalf("%+v", d)
	}
	d = NextPlanning([]json.RawMessage{raw(`{"planFormat":"semantic-v2","status":"UNSUPPORTED","reason":""}`)}, cat)
	if d.Kind != DecideAsk {
		t.Errorf("an empty reason goes back: %+v", d)
	}
}

// A restart recomputes the decision from the recorded answers: it must come out the same.
func TestTheDecisionIsAPureFunctionOfTheAnswers(t *testing.T) {
	cat := answerRegistry(t)
	answers := []json.RawMessage{raw(badInput), raw(otherBadInput)}
	a, _ := json.Marshal(NextPlanning(answers, cat))
	b, _ := json.Marshal(NextPlanning(answers, cat))
	if !bytes.Equal(a, b) {
		t.Errorf("not deterministic:\n%s\n%s", a, b)
	}
	if string(answers[0]) != badInput {
		t.Error("the answers must not be changed")
	}
}

// A time the planner invented ends with a question and no bookable step; a time said in an answer is shown (RequestWithAnswers).
func TestAnInventedTimeEndsWithAQuestionAndATimeSaidInAnAnswerIsShown(t *testing.T) {
	_, remindDef := timeDefs()
	cat, err := NewRegistry(remindDef)
	if err != nil {
		t.Fatal(err)
	}
	plan := raw(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Remind"},"steps":[{"key":"r","capability":"x.remind","input":{"l":"2026-11-18T19:54:00"},"provenance":{"l":{"source":"inferred","confidence":0.9}}}]}`)
	d := NextPlanningFor([]json.RawMessage{plan}, cat, When{Request: RequestWithAnswers("Remind me on Wednesday", nil)})
	if d.Kind != DecideClarify || !d.FromSlots || len(d.Asks) != 1 || d.Asks[0].Reason != AskConfirm || d.Asks[0].Field != "l" || d.Asks[0].Step != "r" {
		t.Fatalf("an invented time was not asked back: %+v", d)
	}
	said := RequestWithAnswers("Remind me on Wednesday", []string{"at 19:54"})
	if d := NextPlanningFor([]json.RawMessage{plan}, cat, When{Request: said}); d.Kind != DecidePlan {
		t.Fatalf("a time said in an answer was asked again: %+v", d)
	}
}

// Known limit: a revision (NextRevisionStale) checks a step planned again against old.Goal.Statement plus the words of the change, so a
// time the person confirmed earlier through the answer path is not in those words and may be asked again.
//
// Known limit, the other way: old.Goal.Statement is words the model wrote, not words of the person. A time the model put into its own
// goal statement therefore counts as proof of that time in a revision. The test pins this; it is not a wish.
func TestInARevisionTheModelsOwnOldGoalStatementCountsAsProofOfATime(t *testing.T) {
	reg := answerRegistry(t)
	later := raw(laterReminder)
	withTime := admitted(t, reg, strings.Replace(tableThenReminder, "A table, then a reminder", "A table, then a reminder at 10 am", 1))
	if d := NextRevisionFor([]json.RawMessage{later}, reg, When{}, withTime, []string{"table"}); d.Kind != DecidePlan {
		t.Errorf("a time in the old goal statement is taken as shown: %+v", d)
	}
	without := admitted(t, reg, tableThenReminder)
	if d := NextRevisionFor([]json.RawMessage{later}, reg, When{}, without, []string{"table"}); d.Kind != DecideClarify || !d.FromSlots {
		t.Errorf("without the time in the old goal statement or the change it is asked back: %+v", d)
	}
}
