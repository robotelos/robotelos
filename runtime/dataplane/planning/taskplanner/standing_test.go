// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

var standingWhen = When{Now: time.Date(2026, 3, 2, 10, 15, 0, 0, time.UTC), Zone: "Europe/Berlin"}

func standingAnswer(spec string) json.RawMessage {
	return json.RawMessage(`{"planFormat":"semantic-v2","status":"STANDING","standing":` + spec + `}`)
}

// A schedule by the calendar takes the person's zone, and a schedule without an end gets the default one.
func TestAStandingAnswerIsDecidedWithThePersonsZoneAndADefaultEnd(t *testing.T) {
	cat := answerRegistry(t)
	d := NextPlanningFor([]json.RawMessage{standingAnswer(`{"task":"Brief me","calendar":{"at":"07:00","days":[5,1,3]}}`)}, cat, standingWhen)
	if d.Kind != DecideStanding || d.Standing == nil {
		t.Fatalf("decision %+v, want a standing schedule", d)
	}
	s := d.Standing
	if s.Task != "Brief me" || s.Calendar == nil || s.Calendar.Zone != "Europe/Berlin" || s.Calendar.At != "07:00" {
		t.Errorf("schedule %+v %+v", s, s.Calendar)
	}
	if got := s.Calendar.Days; len(got) != 3 || got[0] != 1 || got[1] != 3 || got[2] != 5 {
		t.Errorf("days %v, want them sorted", got)
	}
	if !s.Until.Equal(standingWhen.Now.Add(DefaultStandingHorizon)) {
		t.Errorf("end %v, want the default horizon", s.Until)
	}
}

// A round may be found late by at most an hour, or by its period when that is shorter (robotelos/robotelos#824).
func TestAStandingScheduleGetsACatchUpWindow(t *testing.T) {
	cal, _ := CheckStanding(StandingSpec{Task: "x", Calendar: &StandingCalendar{At: "07:00"}}, standingWhen)
	short, _ := CheckStanding(StandingSpec{Task: "x", EverySeconds: 1800}, standingWhen)
	long, _ := CheckStanding(StandingSpec{Task: "x", EverySeconds: 86400}, standingWhen)
	if cal.CatchUpWindow != time.Hour || short.CatchUpWindow != 30*time.Minute || long.CatchUpWindow != time.Hour {
		t.Errorf("windows %v %v %v, want 1h, 30m and 1h", cal.CatchUpWindow, short.CatchUpWindow, long.CatchUpWindow)
	}
	if cal.Jitter != DefaultStandingJitter || short.Jitter != 0 {
		t.Errorf("jitter %v and %v, want a minute on a calendar and none for a period", cal.Jitter, short.Jitter)
	}
}

// An end written as a local time is read in the person's zone, and a named zone is kept.
func TestAStandingEndIsALocalTime(t *testing.T) {
	s, issues := CheckStanding(StandingSpec{Task: "Check the price", EverySeconds: 7200, Until: "2026-03-31T23:59:00", MaxSlots: 10}, standingWhen)
	if len(issues) > 0 {
		t.Fatal(issues)
	}
	berlin, _ := time.LoadLocation("Europe/Berlin")
	if want := time.Date(2026, 3, 31, 23, 59, 0, 0, berlin); !s.Until.Equal(want) || s.Every != 2*time.Hour || s.MaxSlots != 10 {
		t.Errorf("schedule %+v, want every 2h until %v", s, want)
	}
	s, issues = CheckStanding(StandingSpec{Task: "x", Calendar: &StandingCalendar{At: "09:30", Zone: "America/New_York"}, Until: "2026-04-01"}, standingWhen)
	if len(issues) > 0 || s.Calendar.Zone != "America/New_York" {
		t.Fatalf("named zone not kept: %+v %v", s.Calendar, issues)
	}
	if want := time.Date(2026, 4, 1, 23, 59, 59, 0, berlin); !s.Until.Equal(want) {
		t.Errorf("a day as an end is %v, want the whole day %v", s.Until, want)
	}
}

// Every bound of a schedule is a fault the model is told, by path.
func TestAStandingScheduleIsBounded(t *testing.T) {
	cases := map[string]struct {
		spec StandingSpec
		path string
	}{
		"no task":                 {StandingSpec{EverySeconds: 3600}, "standing.task"},
		"long task":               {StandingSpec{Task: strings.Repeat("a", maxStandingTask+1), EverySeconds: 3600}, "standing.task"},
		"no schedule":             {StandingSpec{Task: "x"}, "standing.every"},
		"two schedules":           {StandingSpec{Task: "x", EverySeconds: 3600, Calendar: &StandingCalendar{At: "07:00"}}, "standing.calendar"},
		"too often":               {StandingSpec{Task: "x", EverySeconds: 899}, "standing.everySeconds"},
		"too rare":                {StandingSpec{Task: "x", EverySeconds: int(MaxStandingHorizon/time.Second) + 1}, "standing.everySeconds"},
		"bad time":                {StandingSpec{Task: "x", Calendar: &StandingCalendar{At: "24:00"}}, "standing.calendar.at"},
		"bad day":                 {StandingSpec{Task: "x", Calendar: &StandingCalendar{At: "07:00", Days: []int{7}}}, "standing.calendar.days"},
		"day twice":               {StandingSpec{Task: "x", Calendar: &StandingCalendar{At: "07:00", Days: []int{1, 1}}}, "standing.calendar.days"},
		"bad zone":                {StandingSpec{Task: "x", Calendar: &StandingCalendar{At: "07:00", Zone: "Nowhere/City"}}, "standing.calendar.zone"},
		"past end":                {StandingSpec{Task: "x", EverySeconds: 3600, Until: "2026-03-01T00:00:00"}, "standing.until"},
		"far end":                 {StandingSpec{Task: "x", EverySeconds: 3600, Until: "2027-06-01T00:00:00"}, "standing.until"},
		"no time":                 {StandingSpec{Task: "x", EverySeconds: 3600, Until: "next spring"}, "standing.until"},
		"budget":                  {StandingSpec{Task: "x", EverySeconds: 3600, MaxSlots: MaxStandingSlots + 1}, "standing.maxSlots"},
		"negative":                {StandingSpec{Task: "x", EverySeconds: 3600, MaxSlots: -1}, "standing.maxSlots"},
		"keys, a period and days": {StandingSpec{Task: "x", EverySeconds: 3600, Calendar: &StandingCalendar{At: "07:00"}, On: []string{"permit/42"}}, "standing.calendar"},
		"bad keys beside days":    {StandingSpec{Task: "x", Calendar: &StandingCalendar{At: "07:00"}, On: []string{""}}, "standing.on"},
		"many keys":               {StandingSpec{Task: "x", On: []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"}}, "standing.on"},
		"empty key":               {StandingSpec{Task: "x", On: []string{""}}, "standing.on"},
		"long key":                {StandingSpec{Task: "x", On: []string{strings.Repeat("k", MaxKeyLength+1)}}, "standing.on"},
		"nul key":                 {StandingSpec{Task: "x", On: []string{"a\x00b"}}, "standing.on"},
		"per day":                 {StandingSpec{Task: "x", On: []string{"a"}, MaxPerDay: MaxStandingPerDay + 1}, "standing.maxPerDay"},
		"limit no keys":           {StandingSpec{Task: "x", EverySeconds: 3600, MaxPerDay: 2}, "standing.maxPerDay"},
	}
	for name, c := range cases {
		_, issues := CheckStanding(c.spec, standingWhen)
		if len(issues) != 1 || issues[0].Code != CodeStanding || issues[0].Path != c.path {
			t.Errorf("%s: issues %+v, want one at %s", name, issues, c.path)
		}
	}
	if _, issues := CheckStanding(StandingSpec{Task: "x", EverySeconds: 900}, standingWhen); len(issues) > 0 {
		t.Errorf("the shortest period was refused: %v", issues)
	}
}

// A bad schedule goes back to the model, and the same fault twice stops the planning, as with a plan.
func TestABadStandingAnswerGoesBackToTheModel(t *testing.T) {
	cat := answerRegistry(t)
	bad := standingAnswer(`{"task":"Brief me","everySeconds":60}`)
	d := NextPlanningFor([]json.RawMessage{bad}, cat, standingWhen)
	if d.Kind != DecideAsk || len(d.Feedback) != 1 || d.Feedback[0].Path != "standing.everySeconds" {
		t.Fatalf("decision %+v, want the period given back", d)
	}
	if d := NextPlanningFor([]json.RawMessage{bad, bad}, cat, standingWhen); d.Kind != DecideStop {
		t.Errorf("the same fault twice was not stopped: %+v", d)
	}
}

// A standing answer has no field the runtime ignores, and the schema offers the shape to every catalog.
func TestAStandingAnswerIsStrictAndInTheSchema(t *testing.T) {
	if _, err := DecodeAnswer(standingAnswer(`{"task":"x","everySeconds":3600,"capability":"x.send"}`)); err == nil {
		t.Error("an unknown field was accepted")
	}
	raw, err := AnswerSchema(answerRegistry(t).List())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"enum":["STANDING"]`, `"every"`, `"unit"`, `"friday"`, `"weekday"`, `"calendar"`, `"maxSlots"`, `"on"`, `"maxPerDay"`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("the schema has no %s", want)
		}
	}
	if strings.Contains(string(raw), "everySeconds") {
		t.Error("the schema offers a period in seconds, which the model would have to compute")
	}
}

// A change of running work is no request for a schedule.
func TestARevisionCannotSetUpASchedule(t *testing.T) {
	cat := answerRegistry(t)
	d := NextRevisionFor([]json.RawMessage{standingAnswer(`{"task":"x","everySeconds":3600}`)}, cat, standingWhen, Plan{}, nil)
	if d.Kind != DecideAsk || len(d.Feedback) != 1 || d.Feedback[0].Detail != "NOT_IN_REVISION" {
		t.Errorf("decision %+v, want the standing answer given back", d)
	}
}

// A schedule that events start (ADR 0052 decisions 7 and 8) keeps its keys, gets the default firing limit, and is neither late nor
// spread: an event is acted on when it comes.
func TestAScheduleThatEventsStartGetsTheDefaultLimit(t *testing.T) {
	cat := answerRegistry(t)
	d := NextPlanningFor([]json.RawMessage{standingAnswer(`{"task":"Tell me what changed","on":["permit/42","stock/sku-7"]}`)}, cat, standingWhen)
	if d.Kind != DecideStanding || d.Standing == nil {
		t.Fatalf("decision %+v, want a standing schedule", d)
	}
	s := d.Standing
	if len(s.On) != 2 || s.On[0] != "permit/42" || s.On[1] != "stock/sku-7" || s.MaxPerDay != DefaultStandingPerDay {
		t.Errorf("schedule %+v, want both keys and %d a day", s, DefaultStandingPerDay)
	}
	if s.Every != 0 || s.Calendar != nil || s.CatchUpWindow != 0 || s.Jitter != 0 {
		t.Errorf("schedule %+v, want no time, no window and no jitter", s)
	}
	named, issues := CheckStanding(StandingSpec{Task: "x", On: []string{"a"}, MaxPerDay: 1}, standingWhen)
	if len(issues) > 0 || named.MaxPerDay != 1 {
		t.Errorf("a named limit %+v %v, want 1 a day", named, issues)
	}
	top, issues := CheckStanding(StandingSpec{Task: "x", On: []string{"a", "b", "c", "d", "e", "f", "g", "h"}, MaxPerDay: MaxStandingPerDay}, standingWhen)
	if len(issues) > 0 || top.MaxPerDay != MaxStandingPerDay {
		t.Errorf("the bounds were refused: %+v %v", top, issues)
	}
	// Beside a calendar or a period, events bring a round forward; the calendar keeps its window and jitter (ADR 0056 decision 5).
	week, issues := CheckStanding(StandingSpec{Task: "x", Calendar: &StandingCalendar{At: "18:00", Days: []int{0}}, On: []string{"folder/school"}}, standingWhen)
	if len(issues) > 0 || week.Calendar == nil || len(week.On) != 1 || week.MaxPerDay != DefaultStandingPerDay || week.CatchUpWindow == 0 || week.Jitter == 0 {
		t.Errorf("a calendar with keys %+v %v", week, issues)
	}
	hourly, issues := CheckStanding(StandingSpec{Task: "x", EverySeconds: 3600, On: []string{"folder/school"}, MaxPerDay: 2}, standingWhen)
	if len(issues) > 0 || hourly.Every != time.Hour || len(hourly.On) != 1 || hourly.MaxPerDay != 2 || hourly.CatchUpWindow == 0 {
		t.Errorf("a period with keys %+v %v", hourly, issues)
	}
}

// The model names the period and the days as the person does; code computes the seconds and the numbers. The numbers of answers that were
// kept from before are still read.
func TestAScheduleIsNamedInUnitsAndDays(t *testing.T) {
	w := When{Now: time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC), Zone: "Europe/Berlin"}
	for name, c := range map[string]struct {
		standing string
		every    time.Duration
		days     []int
		path     string // of the one issue
	}{
		"hours":               {`{"task":"t","every":{"value":2,"unit":"hours"}}`, 2 * time.Hour, nil, ""},
		"weeks":               {`{"task":"t","every":{"value":2,"unit":"weeks"}}`, 14 * 24 * time.Hour, nil, ""},
		"seconds of before":   {`{"task":"t","everySeconds":7200}`, 2 * time.Hour, nil, ""},
		"too short":           {`{"task":"t","every":{"value":5,"unit":"minutes"}}`, 0, nil, "standing.every"},
		"too long":            {`{"task":"t","every":{"value":1000,"unit":"weeks"}}`, 0, nil, "standing.every"},
		"past any number":     {`{"task":"t","every":{"value":9223372036854775807,"unit":"weeks"}}`, 0, nil, "standing.every"},
		"no such unit":        {`{"task":"t","every":{"value":5,"unit":"moons"}}`, 0, nil, "standing.every"},
		"two periods":         {`{"task":"t","every":{"value":2,"unit":"hours"},"everySeconds":7200}`, 0, nil, "standing.every"},
		"a period and a time": {`{"task":"t","every":{"value":2,"unit":"hours"},"calendar":{"at":"07:00"}}`, 0, nil, "standing.calendar"},
		"nothing":             {`{"task":"t"}`, 0, nil, "standing.every"},
		"a day":               {`{"task":"t","calendar":{"at":"07:00","days":["friday"]}}`, 0, []int{5}, ""},
		"weekdays and one":    {`{"task":"t","calendar":{"at":"07:00","days":["weekday","monday","sunday"]}}`, 0, []int{0, 1, 2, 3, 4, 5}, ""},
		"the weekend":         {`{"task":"t","calendar":{"at":"07:00","days":["weekend"]}}`, 0, []int{0, 6}, ""},
		"numbers of before":   {`{"task":"t","calendar":{"at":"07:00","days":[5,1]}}`, 0, []int{1, 5}, ""},
		"no such day":         {`{"task":"t","calendar":{"at":"07:00","days":["someday"]}}`, 0, nil, "standing.calendar.days"},
	} {
		t.Run(name, func(t *testing.T) {
			a, err := DecodeAnswer([]byte(`{"planFormat":"semantic-v2","status":"STANDING","standing":` + c.standing + `}`))
			if err != nil {
				t.Fatal(err)
			}
			got, issues := CheckStanding(a.Standing.Standing, w)
			if c.path != "" {
				if len(issues) != 1 || issues[0].Path != c.path {
					t.Errorf("issues %+v, want one at %s", issues, c.path)
				}
				return
			}
			if len(issues) != 0 || got.Every != c.every {
				t.Fatalf("every %v, issues %+v", got.Every, issues)
			}
			if c.days != nil && !slices.Equal([]int(got.Calendar.Days), c.days) {
				t.Errorf("days %v, want %v", got.Calendar.Days, c.days)
			}
		})
	}
	for _, days := range []string{`"friday"`, `[true]`} {
		if _, err := DecodeAnswer([]byte(`{"planFormat":"semantic-v2","status":"STANDING","standing":{"task":"t","calendar":{"at":"07:00","days":` + days + `}}}`)); err == nil {
			t.Errorf("days %s were read", days)
		}
	}
}

// "Every day at 9" may come as a day beside a time: the calendar says it already. A period that says something else is a second schedule.
func TestAPeriodThatTheCalendarSaysAlreadyIsNoSecondSchedule(t *testing.T) {
	now := time.Date(2030, 6, 14, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		every StandingEvery
		days  StandingDays
		ok    bool
	}{
		{StandingEvery{1, "days"}, nil, true},
		{StandingEvery{24, "hours"}, nil, true},
		{StandingEvery{1, "weeks"}, StandingDays{5}, true},
		{StandingEvery{7, "days"}, StandingDays{1, 5}, true},
		{StandingEvery{2, "days"}, nil, false},
		{StandingEvery{1, "weeks"}, nil, false},
		{StandingEvery{1, "days"}, StandingDays{5}, false},
		{StandingEvery{2, "weeks"}, StandingDays{5}, false},
		{StandingEvery{1, "month"}, nil, false},
	} {
		got, issues := CheckStanding(StandingSpec{Task: "x", Every: &c.every, Calendar: &StandingCalendar{At: "09:00", Days: c.days}}, When{Now: now, Zone: "UTC"})
		if (len(issues) == 0) != c.ok || c.ok && (got.Every != 0 || got.Calendar == nil) {
			t.Errorf("%+v beside %v: %+v %v, want taken %v", c.every, c.days, got, issues, c.ok)
		}
	}
}

// "Every day" has a name of its own, and means the same as naming no day.
func TestEveryDayIsNamed(t *testing.T) {
	var cal StandingCalendar
	if err := json.Unmarshal([]byte(`{"at":"08:00","days":["every day"]}`), &cal); err != nil {
		t.Fatal(err)
	}
	for _, every := range []*StandingEvery{nil, {1, "days"}} {
		got, issues := CheckStanding(StandingSpec{Task: "x", Every: every, Calendar: &cal}, When{Now: time.Date(2030, 6, 14, 12, 0, 0, 0, time.UTC), Zone: "UTC"})
		if len(issues) != 0 || got.Calendar == nil || len(got.Calendar.Days) != 0 || got.Every != 0 {
			t.Errorf("%+v %v, want 08:00 on every day", got, issues)
		}
	}
	if len(cal.Days) != 7 {
		t.Error("the answer itself was changed")
	}
}

// A schedule on days whose time the person did not say is asked for, not made up; with another fault it goes back to the model.
func TestATimeOfDayThatWasNotSaidIsAskedFor(t *testing.T) {
	cat := answerRegistry(t)
	for name, cal := range map[string]string{"no time": `{"days":["every day"]}`, "an empty time": `{"at":"","days":["sunday"]}`, "nothing at all": `{}`} {
		d := NextPlanningFor([]json.RawMessage{standingAnswer(`{"task":"Take the pills","calendar":` + cal + `}`)}, cat, standingWhen)
		if d.Kind != DecideClarify || len(d.Asks) != 1 || d.Asks[0].Field != FieldScheduleTime || d.Asks[0].Reason != AskMissing || d.Asks[0].Description == "" {
			t.Errorf("%s: %+v, want one question for the time", name, d)
		}
	}
	d := NextPlanningFor([]json.RawMessage{standingAnswer(`{"task":"","calendar":{"days":["sunday"]}}`)}, cat, standingWhen)
	if d.Kind != DecideAsk {
		t.Errorf("%+v, want the model asked again: there is no task", d)
	}
}

// "Every second Friday at 9" is neither a period nor a calendar: it goes back to the model, which is told not to keep half of it.
func TestAScheduleThatCannotBeSaidIsNotCutToHalf(t *testing.T) {
	for _, every := range []StandingEvery{{2, "weeks"}, {2, "days"}, {1, "hours"}} {
		_, issues := CheckStanding(StandingSpec{Task: "x", Every: &every, Calendar: &StandingCalendar{At: "09:00", Days: StandingDays{5}}}, standingWhen)
		if len(issues) != 1 || !strings.Contains(issues[0].Detail, "TWO_SCHEDULES") || !strings.Contains(issues[0].Detail, StatusUnsupported) {
			t.Errorf("%+v: %+v, want it refused with what to do", every, issues)
		}
	}
}

// What a refusal says is enough to put it right.
func TestARefusedScheduleSaysWhatIsAllowed(t *testing.T) {
	for raw, want := range map[string]string{
		`{"task":"x","calendar":{"at":"9:00"}}`:                     "HH:MM",
		`{"task":"x","calendar":{"at":"09:00","days":["someday"]}}`: "monday",
		`{"task":"x","calendar":{"at":"09:00","days":[5.9]}}`:       "monday",
		`{"task":"x","calendar":{"at":"09:00","days":[-0.5]}}`:      "monday",
		`{"task":"x","every":{"value":5,"unit":"minutes"}}`:         "15 minutes",
		`{"task":"x","every":{"value":1,"unit":"months"}}`:          "weeks",
	} {
		var s StandingSpec
		if err := json.Unmarshal([]byte(raw), &s); err != nil {
			t.Fatal(err)
		}
		if _, issues := CheckStanding(s, standingWhen); len(issues) != 1 || !strings.Contains(issues[0].Detail, want) {
			t.Errorf("%s: %+v, want one refusal that says %q", raw, issues, want)
		}
	}
	var d StandingDays
	if err := json.Unmarshal([]byte(`["Friday"]`), &d); err != nil || !slices.Equal(d, StandingDays{5}) {
		t.Errorf("%v %v, want a day name in any case", d, err)
	}
}

// The words that say when prove the time of a schedule, as they prove any other: a time nobody said is asked for, in any language.
func TestAScheduleTimeNobodySaidIsAskedFor(t *testing.T) {
	cat := answerRegistry(t)
	for _, tc := range []struct {
		request, said, at string
		ask               bool
	}{
		{"Such freitags um 9 Uhr nach Reifen", "freitags um 9 Uhr", "09:00", false},
		{"Every Friday at 9:00 look for tyres", "Every Friday", "09:00", false},
		{"Every morning look for tyres", "Every morning", "08:00", true},
		{"Such freitags nach Reifen", "freitags um 9 Uhr", "09:00", true},
		{"Such nach Reifen\nfreitags\nnicht mehr als 9", "freitags", "09:00", true}, // a line of the request is no answer
		{"Every morning look for tyres", "", "08:00", false},                        // an answer of before quotes nothing and is taken as it was
	} {
		answer := standingAnswer(`{"task":"Look for tyres","calendar":{"said":"` + tc.said + `","at":"` + tc.at + `"}}`)
		d := NextPlanningFor([]json.RawMessage{answer}, cat, When{Request: tc.request, Now: standingWhen.Now, Zone: standingWhen.Zone})
		asked := d.Kind == DecideClarify && len(d.Asks) == 1 && d.Asks[0].Field == FieldScheduleTime
		if asked != tc.ask || !asked && d.Kind != DecideStanding {
			t.Errorf("%q, said %q: asked %v, want %v (%+v)", tc.request, tc.said, asked, tc.ask, d)
		}
		if d.Kind == DecideStanding && d.Standing.Calendar.Said != "" {
			t.Errorf("%q: the words stay in the schedule that is stored", tc.request)
		}
	}
}

// A number of the request that the schedule does not hold is a wish that it leaves out: the schedule is refused, and the model hears which
// number. Every number that belongs to the schedule or to its task passes, in any language, and proves the time beside it.
func TestANumberTheScheduleLeavesOutIsRefused(t *testing.T) {
	cat := answerRegistry(t)
	// standingWhen is Monday, 2 March 2026, 11:15 in Berlin.
	const (
		sets = ""
		asks = "asks"
	)
	for _, c := range []struct{ request, said, spec, want string }{
		// Left out: the outcome is the number.
		{"On the 15th of every month at 10:00", "", `"calendar":{"at":"10:00","days":["every day"]}`, "15"},
		{"On the 15th of every month at 10:00", "at 10:00", `"calendar":{"at":"10:00","days":["every day"]}`, "15"},
		{"On the 10th of every month at 10:00", "", `"calendar":{"at":"10:00","days":["every day"]}`, "10"},
		{"On the 1st of every month at 10:00", "", `"calendar":{"at":"10:00","days":["monday"]}`, "1"},
		{"am 7. jedes Monats um 10:00 Uhr", "", `"calendar":{"at":"10:00","days":["every day"]}`, "7"},
		{"every 2 weeks on Tuesday at 10:00", "", `"calendar":{"at":"10:00","days":["tuesday"]}`, "2"},
		{"every 2 weeks on Tuesday and Friday at 10:00", "", `"calendar":{"at":"10:00","days":["tuesday","friday"]}`, "2"},
		{"alle 3 Wochen freitags um 9 Uhr", "", `"calendar":{"at":"09:00","days":["friday"]}`, "3"},
		{"毎月２０日 08:00", "", `"calendar":{"at":"08:00","days":[]}`, "20"},
		{"On the 15th at 10:00 until 15 April", "", `"calendar":{"at":"10:00","days":[]},"until":"2026-04-15"`, "15"},
		{"am 10. jedes Monats\n10:00", "am 10. jedes Monats", `"calendar":{"at":"10:00","days":[]}`, "10"},
		{"Every Monday at 9:00 until the end of January", "-", `"every":{"value":7,"unit":"days"}`, "9:00"},
		{"montags und donnerstags um 7:15, wenn Post da ist", "-", `"on":["post"],"maxPerDay":1`, "7:15"},
		{"every 2 weeks", "-", `"every":{"value":1,"unit":"weeks"}`, "2"},
		{"Every 2 weeks on Friday at 9:00", "", `"calendar":{"at":"09:00","days":["friday"],"zone":"Africa/Cairo"}`, "2"}, // two hours east
		{"every day at 9:00 UTC-2", "", `"calendar":{"at":"09:00","days":[],"zone":"Etc/GMT-2"}`, "2"},
		{"On the 15th of every month", "", `"calendar":{"at":"09:15","days":[]}`, "15"},
		{"every 3 hours until 20 March 18:00", "-", `"every":{"value":2,"unit":"hours"},"until":"2026-03-20T18:00"`, "3"},
		{"every day until the end of 2027 at 9", "", `"calendar":{"at":"09:00","days":[]},"until":"2026-12-31"`, "2027"},
		// Said.
		{"alle 1,5 Stunden", "-", `"every":{"value":90,"unit":"minutes"}`, sets},
		{"every Friday at 9:00 until the end of 2026", "", `"calendar":{"at":"09:00","days":["friday"]},"until":"2026-12-31T23:59:59"`, sets},
		{"every Friday at 9:00 until 31.12.2026 23:59", "", `"calendar":{"at":"09:00","days":["friday"]},"until":"2026-12-31T23:59"`, sets},
		{"every day at 09:00:00", "", `"calendar":{"at":"09:00","days":[]}`, sets},
		{"every day at 9:00 UTC+5:30", "", `"calendar":{"at":"09:00","days":[],"zone":"Asia/Kolkata"}`, sets},
		{"every day at 9:00 UTC+02:00", "", `"calendar":{"at":"09:00","days":[],"zone":"Etc/GMT-2"}`, sets},
		{"alle 90 Minuten, 5 mal", "-", `"every":{"value":90,"unit":"minutes"},"maxSlots":5`, sets},
		{"every 24 hours until 20 March", "-", `"every":{"value":1,"unit":"days"},"until":"2026-03-20"`, sets},
		{"whenever permit/42 changes", "-", `"on":["permit/42"]`, sets},
		{"when a letter comes, 3 times a day at most", "-", `"on":["post"],"maxPerDay":3`, sets},
		{"every Friday at 9:30 pm", "", `"calendar":{"at":"21:30","days":["friday"]}`, sets},
		{"every day at 0730", "", `"calendar":{"at":"07:30","days":[]}`, sets},
		{"every day at 7, 12 times", "", `"calendar":{"at":"07:00","days":[]},"maxSlots":12`, sets},
		{"jeden Freitag um 9 Uhr bis zum 30.11.2026", "", `"calendar":{"at":"09:00","days":["friday"]},"until":"2026-11-30T23:59:59"`, sets},
		{"every day at 9 until 31.3.", "", `"calendar":{"at":"09:00","days":[]},"until":"2026-04-01T00:00"`, sets},
		{"every day at 9 until March 20, 2026, 6 pm", "", `"calendar":{"at":"09:00","days":[]},"until":"2026-03-20T18:00"`, sets},
		{"every Friday at 7 for the next 3 weeks", "", `"calendar":{"at":"07:00","days":["friday"]},"until":"2026-03-23"`, sets},
		{"every Friday at 7 for the next 10 days", "", `"calendar":{"at":"07:00","days":["friday"]},"until":"2026-03-12"`, sets},
		{"every Friday at 7 for 4 months", "", `"calendar":{"at":"07:00","days":["friday"]},"until":"2026-07-02"`, sets},
		{"every Friday at 7 for 1 year", "", `"calendar":{"at":"07:00","days":["friday"]},"until":"2027-03-02"`, sets},
		{"5 days a week at 7", "", `"calendar":{"at":"07:00","days":["weekday"]}`, sets},
		{"toda 2ª-feira às 9", "", `"calendar":{"at":"09:00","days":["monday"]}`, sets},
		{"every day at 9:00 UTC+2", "", `"calendar":{"at":"09:00","days":[],"zone":"Etc/GMT-2"}`, sets},
		{"Every Friday at 9 tell me the 5 best offers", "Every Friday at 9", `"calendar":{"at":"09:00","days":["friday"]}`, sets},
		// Worded so that code cannot read it: asked for, not refused.
		{"jeden Morgen um halb 8", "", `"calendar":{"at":"07:30","days":[]}`, asks},
		{"every day at quarter to 9", "", `"calendar":{"at":"08:45","days":[]}`, asks},
		{"every day at 5 to 9", "", `"calendar":{"at":"08:55","days":[]}`, asks},
		{"täglich um 24 Uhr", "", `"calendar":{"at":"00:00","days":[]}`, asks},
		{"jeden Abend um acht", "", `"calendar":{"at":"20:00","days":[]}`, asks},
		{"Every morning tell me the news\nno more than 8", "Every morning", `"calendar":{"at":"08:00","days":[]}`, asks},
	} {
		if c.said == "" {
			c.said = c.request
		}
		answer := standingAnswer(`{"task":"Tell me the 5 best offers",` + strings.Replace(c.spec, `{"at"`, `{"said":"`+c.said+`","at"`, 1) + `}`)
		w := When{Request: c.request, Now: standingWhen.Now, Zone: standingWhen.Zone}
		if strings.HasSuffix(w.Request, "\n10:00") {
			w.Answers = []string{"10:00"}
		}
		d := NextPlanningFor([]json.RawMessage{answer}, cat, w)
		got := fmt.Sprintf("%+v", d)
		switch {
		case d.Kind == DecideStanding:
			got = sets
		case d.Kind == DecideClarify && len(d.Asks) == 1 && d.Asks[0].Field == FieldScheduleTime:
			got = asks
		case d.Kind == DecideAsk && len(d.Feedback) == 1 && strings.Contains(d.Feedback[0].Detail, "NUMBER_LEFT_OUT"):
			_, rest, _ := strings.Cut(d.Feedback[0].Detail, "the number ")
			got, _, _ = strings.Cut(rest, " ")
		case d.Kind == DecideAsk && len(d.Feedback) == 1 && strings.Contains(d.Feedback[0].Detail, "TIME_LEFT_OUT"):
			_, rest, _ := strings.Cut(d.Feedback[0].Detail, "time of day ")
			got, _, _ = strings.Cut(rest, " ")
		}
		if got != c.want {
			t.Errorf("%q, said %q: %s, want %q", c.request, c.said, got, c.want)
		}
	}
}

// Once the person was asked for the time, an answer in words is taken, in any language: they are not asked the same again. One with digits
// has to be the time.
func TestAnAnswerInWordsSettlesTheTimeOfASchedule(t *testing.T) {
	cat := answerRegistry(t)
	for _, c := range []struct {
		request, answer, at string
		sets                bool
	}{
		{"Sag mir jeden Abend das Wetter", "um acht", "20:00", true},
		{"Sag mir jeden Morgen um halb 8 das Wetter", "halb acht", "07:30", true},
		{"毎晩天気を教えて", "八時", "20:00", true},
		{"Tell me the weather every evening", "at 8", "20:00", true},
		{"Tell me the weather every evening", "at 9", "20:00", false},
	} {
		answer := standingAnswer(`{"task":"Tell me the weather","calendar":{"said":"` + c.request + `","at":"` + c.at + `","days":[]}}`)
		w := When{Request: c.request + "\n" + c.answer, Answers: []string{c.answer}, Now: standingWhen.Now, Zone: standingWhen.Zone}
		if d := NextPlanningFor([]json.RawMessage{answer}, cat, w); (d.Kind == DecideStanding) != c.sets {
			t.Errorf("%q, answered %q: %+v", c.request, c.answer, d)
		}
	}
}

// "Every weekday" with a day beside it says one schedule, not two (measured with qwen3:8b).
func TestADayBesideNamedDaysIsNoSecondSchedule(t *testing.T) {
	s, issues := CheckStanding(StandingSpec{Task: "t", Every: &StandingEvery{1, "days"}, Calendar: &StandingCalendar{At: "06:30", Days: StandingDays{1, 2, 3, 4, 5}}}, standingWhen)
	if len(issues) > 0 || s.Every != 0 || s.Calendar == nil || len(s.Calendar.Days) != 5 {
		t.Errorf("%+v %+v", s, issues)
	}
}
