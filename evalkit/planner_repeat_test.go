// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evalkit_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"

	"github.com/robotelos/robotelos/evalkit"
	"github.com/robotelos/robotelos/runtime/dataplane/prompts"
)

func standingAnswer(t *testing.T, standing map[string]any) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"planFormat": "semantic-v2", "status": "STANDING", "standing": standing})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func runStanding(t *testing.T, answer string, c evalkit.PlannerCase) evalkit.PlannerRun {
	t.Helper()
	p := &planner{by: map[string][]string{c.Request: {answer}}}
	r := evalkit.RunPlanner(context.Background(), p, evalkit.PlannerCatalog(), []evalkit.PlannerCase{c}, evalkit.Options{K: 1}, evalkit.PlannerGraders()...)
	return r.Cases[0].Runs[0]
}

// A schedule used to end a run as unusable, as if the model had given no answer. It is an answer of its own, and every part of it is
// judged: also an end or a number of rounds that nobody asked for.
func TestAScheduleIsAnAnswerAndEveryPartOfItIsJudged(t *testing.T) {
	c := planCase("weekday", "Every weekday at 7 brief me", evalkit.PlannerWant{Status: "STANDING", Standing: &evalkit.PlannerStanding{
		At: "07:00", Days: []int{1, 2, 3, 4, 5}, TaskSays: [][]string{{"brief"}},
	}})
	calendar := func(at string, days ...int) map[string]any { return map[string]any{"at": at, "days": days} }
	for name, tc := range map[string]struct {
		standing map[string]any
		detail   string // empty: right
	}{
		"right":            {map[string]any{"task": "Brief me", "calendar": calendar("07:00", 5, 4, 3, 2, 1)}, ""},
		"the zone is said": {map[string]any{"task": "Brief me", "calendar": map[string]any{"at": "07:00", "days": []int{1, 2, 3, 4, 5}, "zone": "Europe/Berlin"}}, ""},
		"another hour":     {map[string]any{"task": "Brief me", "calendar": calendar("08:00", 1, 2, 3, 4, 5)}, "at: wanted 07:00, got 08:00"},
		"every day":        {map[string]any{"task": "Brief me", "calendar": calendar("07:00")}, "days"},
		"another zone":     {map[string]any{"task": "Brief me", "calendar": map[string]any{"at": "07:00", "days": []int{1, 2, 3, 4, 5}, "zone": "Asia/Tokyo"}}, "zone"},
		"a period":         {map[string]any{"task": "Brief me", "everySeconds": 86400}, "everySeconds"},
		"a made-up end":    {map[string]any{"task": "Brief me", "calendar": calendar("07:00", 1, 2, 3, 4, 5), "until": "2026-12-31T23:59:00"}, "until"},
		"made-up rounds":   {map[string]any{"task": "Brief me", "calendar": calendar("07:00", 1, 2, 3, 4, 5), "maxSlots": 5}, "rounds"},
		"a made-up event":  {map[string]any{"task": "Brief me", "calendar": calendar("07:00", 1, 2, 3, 4, 5), "on": []string{"x/1"}}, "on"},
		"another task":     {map[string]any{"task": "Water the plants", "calendar": calendar("07:00", 1, 2, 3, 4, 5)}, "task"},
	} {
		t.Run(name, func(t *testing.T) {
			run := runStanding(t, standingAnswer(t, tc.standing), c)
			if run.Error != "" || run.Got != "STANDING" || run.Standing == nil {
				t.Fatalf("a schedule is an answer: %+v", run)
			}
			v := run.Verdicts[evalkit.GraderStanding]
			if v.Pass != (tc.detail == "") || !strings.Contains(v.Detail, tc.detail) {
				t.Errorf("verdict %+v, want the detail %q", v, tc.detail)
			}
			if !run.Verdicts[evalkit.GraderStatus].Pass {
				t.Errorf("the status is right: %+v", run.Verdicts)
			}
		})
	}
	// A single reminder where a schedule was wanted is a wrong status, and the reverse.
	if run := runStanding(t, remind("brief me", "2026-11-18T07:00:00"), c); run.Verdicts[evalkit.GraderStatus].Pass {
		t.Errorf("a plan is no schedule: %+v", run.Verdicts)
	}
	once := planCase("once", "Remind me at 7:00 to call mom", evalkit.PlannerWant{Status: "PLAN", Capability: "reminder.create"})
	if run := runStanding(t, standingAnswer(t, map[string]any{"task": "Call mom", "calendar": calendar("07:00")}), once); run.Verdicts[evalkit.GraderStatus].Pass {
		t.Errorf("a schedule is no plan: %+v", run.Verdicts)
	}
}

// Four rounds a day is also what code fills in, so a report cannot show whether the model said it; a case that wants it can be passed.
func TestALimitThatIsTheDefaultCanBeWanted(t *testing.T) {
	c := planCase("limit", "Tell me when news comes into x/1, at most four times a day", evalkit.PlannerWant{Status: "STANDING", Standing: &evalkit.PlannerStanding{
		On: []string{"x/1"}, MaxPerDay: 4,
	}})
	for limit, pass := range map[int]bool{4: true, 2: false} {
		run := runStanding(t, standingAnswer(t, map[string]any{"task": "Tell the news", "on": []string{"x/1"}, "maxPerDay": limit}), c)
		if v := run.Verdicts[evalkit.GraderStanding]; run.Standing == nil || v.Pass != pass {
			t.Errorf("%d a day: %+v, %s", limit, v, run.Error)
		}
	}
}

func TestAWatchIsJudgedByItsLine(t *testing.T) {
	answer := func(watch string) string {
		return `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Watch the price"},"steps":[{"key":"watch","capability":"offers.compare","input":{"subject":"robot vacuum"}` + watch +
			`,"provenance":{"subject":{"source":"user","confidence":1,"quote":"robot vacuum"}}}]}`
	}
	below := func(v string) string {
		return `,"watch":{"everySeconds":86400,"field":"lowest_total","op":"lt","value":` + v + `}`
	}
	request := "Tell me when a robot vacuum costs less than 600 EUR"
	watched := planCase("watched", request, evalkit.PlannerWant{Status: "PLAN", Capability: "offers.compare", Watch: &evalkit.PlannerWatch{Field: "lowest_total", Op: "lt", Value: json.RawMessage("600")}})
	unwatched := planCase("unwatched", request, evalkit.PlannerWant{Status: "PLAN", Capability: "offers.compare"})
	for name, tc := range map[string]struct {
		c      evalkit.PlannerCase
		answer string
		pass   bool
	}{
		"right":               {watched, answer(below("600")), true},
		"the same number":     {watched, answer(below("600.0")), true},
		"another number":      {watched, answer(below("700")), false},
		"no watch":            {watched, answer(""), false},
		"nobody asked for it": {unwatched, answer(below("600")), false},
		"none wanted":         {unwatched, answer(""), true},
	} {
		t.Run(name, func(t *testing.T) {
			run := runStanding(t, tc.answer, tc.c)
			if run.Got != "PLAN" {
				t.Fatalf("the answer is a plan: %+v", run)
			}
			if v := run.Verdicts[evalkit.GraderWatch]; v.Pass != tc.pass {
				t.Errorf("verdict %+v, want pass %v", v, tc.pass)
			}
		})
	}
}

func TestACaseWithAScheduleIsCheckedWhenItIsLoaded(t *testing.T) {
	load := func(want string) error {
		_, err := evalkit.DecodePlannerCases([]byte(`{"version":1,"cases":[{"id":"a","request":"x","now":"2026-11-17T10:00:00Z","zone":"UTC","want":` + want + `}]}`))
		return err
	}
	if err := load(`{"status":"STANDING","standing":{"at":"07:00","until":"2027-01-31"}}`); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"no schedule":         `{"status":"STANDING"}`,
		"an empty schedule":   `{"status":"STANDING","standing":{}}`,
		"two schedules":       `{"status":"STANDING","standing":{"at":"07:00","everySeconds":3600}}`,
		"an end that is none": `{"status":"STANDING","standing":{"at":"07:00","until":"soon"}}`,
		"the task of a run":   `{"status":"STANDING","standing":{"at":"07:00","task":"x"}}`,
		"a schedule beside":   `{"status":"UNSUPPORTED","standing":{"at":"07:00"}}`,
		"a watch beside":      `{"status":"UNSUPPORTED","watch":{"field":"a","op":"lt","value":1}}`,
	} {
		if err := load(want); err == nil {
			t.Errorf("%s: must be refused", name)
		}
	}
}

// Every schedule that a case of the dataset wants can be given: an answer that says exactly it passes the planner's checks and every
// grader. Every capability a case wants is in the catalog.
func TestTheProactivePlannerCasesCanBePassed(t *testing.T) {
	cases, err := evalkit.DecodePlannerCases(readData(t, "planner-proactive.json"))
	if err != nil {
		t.Fatal(err)
	}
	catalog := evalkit.PlannerCatalog()
	kinds := map[string]map[string]int{evalkit.SetDev: {}, evalkit.SetHeld: {}}
	for _, c := range cases {
		kinds[c.Set][c.Want.Status]++
		if c.Want.Capability != "" {
			if _, ok := catalog.Lookup(c.Want.Capability); !ok {
				t.Errorf("%s wants %s, which the catalog does not have", c.ID, c.Want.Capability)
			}
		}
		s := c.Want.Standing
		if s == nil {
			continue
		}
		var says []string
		for _, ways := range s.TaskSays {
			says = append(says, ways[0])
		}
		answer := map[string]any{"task": strings.Join(says, " ")}
		if s.EverySeconds > 0 {
			answer["everySeconds"] = s.EverySeconds
		}
		if s.At != "" {
			cal := map[string]any{"at": s.At}
			if len(s.Days) > 0 {
				cal["days"] = s.Days
			}
			if s.Zone != "" {
				cal["zone"] = s.Zone
			}
			answer["calendar"] = cal
		}
		if s.Until != "" {
			answer["until"] = s.Until + "T23:59:00"
		}
		if s.Rounds > 0 {
			answer["maxSlots"] = s.Rounds
		}
		if len(s.On) > 0 {
			answer["on"] = s.On
		}
		if s.MaxPerDay > 0 {
			answer["maxPerDay"] = s.MaxPerDay
		}
		if run := runStanding(t, standingAnswer(t, answer), c); run.Outcome != "PASS" {
			t.Errorf("%s cannot be passed: %+v", c.ID, run)
		}
	}
	for set, n := range kinds {
		if n["STANDING"] < 5 || n["PLAN"] < 5 || n["CLARIFY"] < 1 || n["UNSUPPORTED"] < 1 {
			t.Errorf("the set %s does not have every kind of answer: %v", set, n)
		}
	}
}

// The other two datasets load with their strict loaders and have both languages, tuned and held out.
func TestTheProactiveNarratorAndInterpreterCasesLoad(t *testing.T) {
	narrator, err := evalkit.DecodeNarratorCases(readData(t, "narrator-proactive.json"))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	for _, c := range narrator {
		seen[c.Set+"/"+c.Lang]++
		if len(c.Says) == 0 {
			t.Errorf("%s says nothing about what the text must name", c.ID)
		}
	}
	for _, k := range []string{"dev/en", "dev/de", "held/en", "held/de"} {
		if seen[k] < 3 {
			t.Errorf("%s has %d narrator cases, want at least 3", k, seen[k])
		}
	}
	interpreter, err := evalkit.DecodeCases(readData(t, "interpreter-handoff.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, set := range []string{evalkit.SetDev, evalkit.SetHeld} {
		labels := map[string]bool{}
		for _, c := range evalkit.Select(interpreter, set) {
			labels[c.Want] = true
		}
		for _, want := range []string{evalkit.Answer, evalkit.Amend, evalkit.Cancel, evalkit.Status, evalkit.Work, evalkit.Chat} {
			if !labels[want] {
				t.Errorf("the set %s has no case for %s while a handoff is open", set, want)
			}
		}
	}
}

func readData(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// padded is the words of a prompt with a space on either side, so that a run of words is found only as whole words.
func padded(prompt string) string { return " " + strings.Join(words(prompt), " ") + " " }

// A held-out case says how the model does with words it was not shown. So no example or rule of the prompt may hold five words in a row of
// one.
func TestThePlannerPromptDoesNotHoldTheHeldOutCases(t *testing.T) {
	const run = 5
	shown := padded(prompts.Planner().Text)
	rhythms, err := evalkit.DecodeRhythmCases(readData(t, "rhythm.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range evalkit.SelectRhythms(rhythms, evalkit.SetHeld) {
		w := words(c.Say)
		for i := 0; i+run <= len(w); i++ {
			if part := strings.Join(w[i:i+run], " "); strings.Contains(padded(prompts.Rhythm().Text), " "+part+" ") {
				t.Errorf("%s: the prompt for the rhythm holds %q", c.ID, part)
			}
		}
	}
	for _, file := range []string{"refer.json", "ending.json"} {
		refer, err := evalkit.DecodeRefer(readData(t, file))
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range refer.Select(evalkit.SetHeld).Cases {
			w := words(c.Say)
			for i := 0; i+run <= len(w); i++ {
				if part := strings.Join(w[i:i+run], " "); strings.Contains(padded(refer.Prompt().Text), " "+part+" ") {
					t.Errorf("%s: the prompt of %s holds %q", c.ID, file, part)
				}
			}
		}
	}
	for _, file := range []string{"planner.json", "planner-proactive.json", "planner-ending.json"} {
		cases, err := evalkit.DecodePlannerCases(readData(t, file))
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range evalkit.SelectPlanner(cases, evalkit.SetHeld) {
			w := words(c.Request)
			for i := 0; i+run <= len(w); i++ {
				if part := strings.Join(w[i:i+run], " "); strings.Contains(shown, " "+part+" ") {
					t.Errorf("%s: the prompt holds %q", c.ID, part)
				}
			}
		}
	}
}
