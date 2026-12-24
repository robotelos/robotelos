// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evalkit_test

import (
	"os"
	"testing"

	"github.com/robotelos/robotelos/evalkit"
	"github.com/robotelos/robotelos/evalkit/evals"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

const plainRhythm, otherRhythm = `{"english":"every day","rhythm":"plain"}`, `{"english":"every other day","rhythm":"other"}`

// A schedule that nobody asked for is the worse mistake, so it is counted apart from one that is refused and could be had.
func TestTheRhythmIsMeasuredByWhichMistakeItMade(t *testing.T) {
	m := &planner{by: map[string][]string{
		"right": {plainRhythm}, "missed": {plainRhythm}, "refused": {otherRhythm}, "broken": {`{"rhythm":"weekly"}`}, "down": {"ERROR"}, "wavers": {otherRhythm, plainRhythm},
	}}
	cases := []evalkit.RhythmCase{
		{ID: "a", Say: "right", Want: "plain"},
		{ID: "b", Say: "missed", Want: "other"},
		{ID: "c", Say: "refused", Want: "plain"},
		{ID: "d", Say: "broken", Want: "plain"},
		{ID: "e", Say: "down", Want: "plain"},
		{ID: "f", Say: "wavers", Want: "other"},
	}
	r := evalkit.RunRhythm(t.Context(), m, cases, evalkit.Options{K: 2})
	if want := (evalkit.RhythmMetrics{Runs: 12, Exact: 3, Missed: 3, Refused: 2, Unusable: 4, PassK: 1}); r.Metrics != want {
		t.Errorf("%+v, want %+v", r.Metrics, want)
	}
	if b, d := r.Cases[3].Runs[0].Outcome, r.Cases[4].Runs[0].Outcome; b != evals.VerdictFail || d != evals.VerdictTechnicalError {
		t.Errorf("a broken answer is %s and a model that is down %s", b, d)
	}
	if b, err := evalkit.EncodeRhythmReport(r); err != nil || len(b) == 0 {
		t.Error(err)
	}
}

func TestADatasetOfRhythmsIsReadStrictly(t *testing.T) {
	for name, bad := range map[string]string{
		"a want that is none": `{"version":1,"cases":[{"id":"a","set":"dev","say":"x","want":"weekly"}]}`,
		"a set that is none":  `{"version":1,"cases":[{"id":"a","set":"all","say":"x","want":"plain"}]}`,
		"an id twice":         `{"version":1,"cases":[{"id":"a","set":"dev","say":"x","want":"plain"},{"id":"a","set":"dev","say":"y","want":"plain"}]}`,
		"an unknown field":    `{"version":1,"cases":[{"id":"a","set":"dev","say":"x","want":"plain","oops":1}]}`,
		"no cases":            `{"version":1,"cases":[]}`,
		"trailing data":       `{"version":1,"cases":[{"id":"a","set":"dev","say":"x","want":"plain"}]} {}`,
	} {
		if _, err := evalkit.DecodeRhythmCases([]byte(bad)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	raw, err := os.ReadFile("testdata/rhythm.json")
	if err != nil {
		t.Fatal(err)
	}
	cases, err := evalkit.DecodeRhythmCases(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, set := range []string{evalkit.SetDev, evalkit.SetHeld} {
		n := map[string]int{}
		for _, c := range evalkit.SelectRhythms(cases, set) {
			n[c.Want]++
		}
		if n[taskplanner.RhythmPlain] < 10 || n[taskplanner.RhythmOther] < 10 {
			t.Errorf("the set %s has %v, want at least 10 of each", set, n)
		}
	}
}

// The planner target asks the question as the engine does: a schedule of every Friday that was planned for "every second Friday" is no
// schedule, and one of every two hours is not asked about.
func TestThePlannerTargetAsksForTheRhythmOfASchedule(t *testing.T) {
	const friday, hours = `"calendar":{"said":"jeden zweiten Freitag um 9 Uhr","at":"09:00","days":["friday"]}`, `"every":{"value":2,"unit":"hours"}`
	const second = "Such jeden zweiten Freitag um 9 Uhr nach Winterreifen"
	for _, c := range []struct{ name, say, when, rhythm, status, asked string }{
		{"every second Friday", second, friday, otherRhythm, taskplanner.StatusUnsupported, taskplanner.RhythmOther},
		{"every Friday", second, friday, plainRhythm, taskplanner.StatusStanding, taskplanner.RhythmPlain},
		{"every two hours", "Such alle 2 Stunden nach Winterreifen", hours, otherRhythm, taskplanner.StatusStanding, ""},
		{"an answer that cannot be read", second, friday, `{"rhythm":"weekly"}`, "", ""},
	} {
		m := &planner{rhythm: c.rhythm, by: map[string][]string{c.say: {`{"planFormat":"semantic-v2","status":"STANDING","standing":{"task":"Such nach Winterreifen",` + c.when + `}}`}}}
		cases := []evalkit.PlannerCase{{ID: "a", Request: c.say, Now: "2026-12-07T09:00:00Z", Zone: "Europe/Berlin", Want: evalkit.PlannerWant{Status: taskplanner.StatusUnsupported}}}
		run := evalkit.RunPlanner(t.Context(), m, evalkit.PlannerCatalog(), cases, evalkit.Options{K: 1}).Cases[0].Runs[0]
		if run.Got != c.status || run.Rhythm != c.asked || run.Calls != 1 {
			t.Errorf("%s: %+v, want %s and the rhythm %q", c.name, run, c.status, c.asked)
		}
	}
}
