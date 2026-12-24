// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evalkit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// The graders of work that goes on over time: a schedule that repeats, and a step that waits for a value to cross a line.
const (
	GraderStanding = "right-standing" // the schedule: when, until when, how often, started by what, and what each round does
	GraderWatch    = "right-watch"    // the watch of the first step: the field, the operator and the number, or none
)

// untilLayout is how a case and a report write the end of a schedule: a local date and time in the zone of the case.
const untilLayout = "2006-01-02T15:04"

// PlannerStanding is a schedule, as a case wants it and as a run gave it. What the request does not name stays out of a case, and
// the grader then wants it out of the schedule too: an end or a number of rounds that nobody said is a made-up value.
type PlannerStanding struct {
	EverySeconds int    `json:"everySeconds,omitempty"`
	At           string `json:"at,omitempty"`
	Days         []int  `json:"days,omitempty"` // 0 Sunday to 6 Saturday; empty is every day
	Zone         string `json:"zone,omitempty"` // empty: the zone of the case
	// Until is a local date and time; a case may give the day alone. Empty: the request named no end.
	Until     string   `json:"until,omitempty"`
	Rounds    int      `json:"rounds,omitempty"`
	On        []string `json:"on,omitempty"`
	MaxPerDay int      `json:"maxPerDay,omitempty"`
	Task      string   `json:"task,omitempty"` // what a run gave as the work of one round
	// TaskSays names what the work of one round must say, in any case: of each list one entry.
	TaskSays [][]string `json:"taskSays,omitempty"`
}

// PlannerWatch is the line that a step waits for a value to cross. EverySeconds is not judged: the case names no period.
type PlannerWatch struct {
	Field string          `json:"field"`
	Op    string          `json:"op"`
	Value json.RawMessage `json:"value"`
}

// standingOf is the schedule of a decision in the form of a case. What code filled in because the request named nothing (the end, the
// zone, the rounds a day) is left out, so that a report shows what the model chose.
func standingOf(s taskplanner.Standing, now time.Time, zone string) *PlannerStanding {
	out := &PlannerStanding{EverySeconds: int(s.Every / time.Second), Rounds: s.MaxSlots, On: sortedCopy(s.On), Task: s.Task}
	if len(s.On) > 0 && s.MaxPerDay != taskplanner.DefaultStandingPerDay {
		out.MaxPerDay = s.MaxPerDay
	}
	if s.Calendar != nil {
		out.At, out.Days = s.Calendar.At, everyDay(s.Calendar.Days)
		if s.Calendar.Zone != zone {
			out.Zone = s.Calendar.Zone
		}
	}
	if !s.Until.Equal(now.Add(taskplanner.DefaultStandingHorizon)) {
		loc, err := time.LoadLocation(zone)
		if err != nil {
			loc = time.UTC // the loader refuses such a case
		}
		out.Until = s.Until.In(loc).Format(untilLayout)
	}
	return out
}

// everyDay sorts the days and writes all seven as none, which means the same.
func everyDay(days []int) []int {
	if len(days) == 7 {
		return nil
	}
	out := slices.Clone(days)
	slices.Sort(out)
	return out
}

func gradeStanding(c PlannerCase, r PlannerRun) Verdict {
	want, got := c.Want.Standing, r.Standing
	if want == nil || got == nil {
		return pass() // right-status says that it is no schedule
	}
	var wrong []string
	differ := func(what string, same bool, w, g any) {
		if !same {
			wrong = append(wrong, fmt.Sprintf("%s: wanted %v, got %v", what, w, g))
		}
	}
	differ("everySeconds", want.EverySeconds == got.EverySeconds, want.EverySeconds, got.EverySeconds)
	differ("at", want.At == got.At, want.At, got.At)
	differ("days", slices.Equal(everyDay(want.Days), got.Days), want.Days, got.Days)
	zone := want.Zone
	if zone == c.Zone {
		zone = ""
	}
	differ("zone", zone == got.Zone, zone, got.Zone)
	differ("until", want.Until == "" && got.Until == "" || want.Until != "" && strings.HasPrefix(got.Until, want.Until), want.Until, got.Until)
	differ("rounds", want.Rounds == got.Rounds, want.Rounds, got.Rounds)
	differ("on", slices.Equal(sortedCopy(want.On), got.On), want.On, got.On)
	perDay := want.MaxPerDay
	if perDay == taskplanner.DefaultStandingPerDay {
		perDay = 0 // standingOf cannot tell it from the value that code fills in
	}
	differ("maxPerDay", perDay == got.MaxPerDay, want.MaxPerDay, got.MaxPerDay)
	task := strings.ToLower(got.Task)
	for _, ways := range want.TaskSays {
		if !slices.ContainsFunc(ways, func(w string) bool { return strings.Contains(task, strings.ToLower(w)) }) {
			wrong = append(wrong, fmt.Sprintf("task: %q says none of %s", got.Task, strings.Join(ways, ", ")))
		}
	}
	if len(wrong) == 0 {
		return pass()
	}
	return Verdict{Detail: strings.Join(wrong, "; ")}
}

func watchOf(w *taskplanner.Watch) *PlannerWatch {
	if w == nil || w.Field == "" {
		return nil
	}
	return &PlannerWatch{Field: w.Field, Op: w.Op, Value: w.Value}
}

// gradeWatch also fails a watch that nobody asked for: the person would wait for an answer they wanted now.
func gradeWatch(c PlannerCase, r PlannerRun) Verdict {
	want, got := c.Want.Watch, r.Watch
	show := func(w *PlannerWatch) string {
		if w == nil {
			return "no watch"
		}
		return w.Field + " " + w.Op + " " + string(w.Value)
	}
	if want == nil && got == nil || want != nil && got != nil && want.Field == got.Field && want.Op == got.Op && sameNumber(want.Value, got.Value) {
		return pass()
	}
	return Verdict{Detail: "wanted " + show(want) + ", got " + show(got)}
}

// sameNumber compares two JSON values, numbers by what they are worth: 600 is 600.0.
func sameNumber(a, b json.RawMessage) bool {
	var x, y float64
	if json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil {
		return x == y
	}
	return bytes.Equal(a, b)
}

// checkStandingCase refuses a schedule that no planner could give.
func checkStandingCase(s *PlannerStanding) error {
	switch {
	case s == nil:
		return errors.New("wants a schedule and names none")
	case s.At != "" && s.EverySeconds != 0:
		return errors.New("wants two schedules")
	case s.At == "" && s.EverySeconds == 0 && len(s.On) == 0:
		return errors.New("wants a schedule without a time, a period or an event")
	case s.Task != "":
		return errors.New("names the task of a run; a case says what it must name in taskSays")
	}
	if s.Until != "" {
		if _, err := time.Parse(untilLayout, s.Until); err != nil {
			if _, err := time.Parse(time.DateOnly, s.Until); err != nil {
				return fmt.Errorf("has the end %q, which is no local date or date and time", s.Until)
			}
		}
	}
	return nil
}
