// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// A request for work that is kept, not done once ("every weekday at 7, brief me"), is answered with a standing schedule instead of a plan
// of steps (epic robotelos/robotelos#592, plan 3.21). The answer names what each round asks for, in the person's words, and when the
// rounds fall due: a period or a calendar. It names no capability: each round is a request of its own, planned and admitted against
// the catalog when it falls due, so the schedule cannot carry a step past the checks a step goes through. Instead of a time, the rounds
// may fall due by events: "on" names observation keys, and each event about one of them makes a round, at most "maxPerDay" a day (ADR
// 0052 decisions 7 and 8, robotelos/robotelos#836), also beside a period or a calendar (ADR 0056 decision 5).
//
// Everything in it is typed and bounded by code. The model picks the words of the task and the numbers; the zone when the person names
// none, the end when the person names none and the policies are code's.

// StatusStanding is the status of an answer that sets up a standing schedule.
const StatusStanding = "STANDING"

// CodeStanding marks a standing schedule that is not allowed: no task or one too long, no schedule or two, a period out of range, a
// calendar that cannot be read, an end that is past or beyond the horizon, or a budget out of range. The path names the field.
const CodeStanding Code = "BAD_STANDING"

// Bounds of a standing schedule that the planner writes. A round is a whole run with its own planning, so the shortest period is far
// longer than that of a watch, which only reads.
const (
	MinStandingEvery       = 15 * time.Minute
	MaxStandingHorizon     = 400 * 24 * time.Hour
	DefaultStandingHorizon = 90 * 24 * time.Hour // the end of a schedule whose request names none; the person is told it
	MaxStandingSlots       = 1000
	// DefaultStandingCatchUp is how late a round may be found and still be made (robotelos/robotelos#824): a briefing for 07:00 is
	// of no use at 11:00. A schedule whose period is shorter gets its period instead.
	DefaultStandingCatchUp = time.Hour
	// DefaultStandingJitter spreads the starts of rounds on a calendar, which many people set to the same minute
	// (robotelos/robotelos#827). A schedule by period starts when the person set it up, so it is spread already.
	DefaultStandingJitter = time.Minute
	// MaxStandingPerDay is the platform maximum of the rounds that events may start in a day; DefaultStandingPerDay applies when the
	// person names none.
	MaxStandingPerDay     = 96
	DefaultStandingPerDay = 4
	maxStandingTask       = maxStatement
)

// StandingAnswer is the answer of a model that sets up a standing schedule.
type StandingAnswer struct {
	PlanFormat string       `json:"planFormat"`
	Status     string       `json:"status"`
	Standing   StandingSpec `json:"standing"`
}

// StandingSpec is a standing schedule: Task is what each round asks for, Every or Calendar is when the rounds fall due, Until is
// the end and MaxSlots the number of rounds (zero sets none). Until is a local date and time without a zone, as every time the planner
// writes, or an RFC 3339 time; empty, code sets DefaultStandingHorizon.
type StandingSpec struct {
	Task  string         `json:"task"`
	Every *StandingEvery `json:"every,omitempty"`
	// EverySeconds is the period as answers up to prompt 16 gave it; an answer kept from before is still read.
	EverySeconds int               `json:"everySeconds,omitempty"`
	Calendar     *StandingCalendar `json:"calendar,omitempty"`
	Until        string            `json:"until,omitempty"`
	MaxSlots     int               `json:"maxSlots,omitempty"`
	// On are observation keys: an event about one of them makes a round, alone or beside the rounds of Every or Calendar.
	// MaxPerDay bounds the rounds events make in a day; zero is DefaultStandingPerDay.
	On        []string `json:"on,omitempty"`
	MaxPerDay int      `json:"maxPerDay,omitempty"`
}

// StandingEvery is a period in the unit the person named ("every two hours"): code does the arithmetic, not the model.
type StandingEvery struct {
	Value int    `json:"value"`
	Unit  string `json:"unit"`
}

// standingUnits are the units of a period, in the order the model is offered them.
var standingUnits = []struct {
	name string
	d    time.Duration
}{{"minutes", time.Minute}, {"hours", time.Hour}, {"days", 24 * time.Hour}, {"weeks", 7 * 24 * time.Hour}}

// period is the period, zero when it names no unit or nothing that fits the horizon.
func (e StandingEvery) period() time.Duration {
	for _, u := range standingUnits {
		if u.name == e.Unit && e.Value > 0 && int64(e.Value) <= int64(MaxStandingHorizon/u.d) {
			return time.Duration(e.Value) * u.d
		}
	}
	return 0
}

// StandingDays are days of the week, 0 Sunday to 6 Saturday. The model names them in English ("friday"), or a group of them ("weekday",
// "weekend", "every day": a small model that has no word for all of them names a Monday); numbers, which answers up to prompt 16 gave, are still read.
type StandingDays []int

// standingDayNames are the names a model may give, with the days they stand for.
var standingDayNames = []struct {
	name string
	days []int
}{
	{"monday", []int{1}},
	{"tuesday", []int{2}},
	{"wednesday", []int{3}},
	{"thursday", []int{4}},
	{"friday", []int{5}},
	{"saturday", []int{6}},
	{"sunday", []int{0}},
	{"weekday", []int{1, 2, 3, 4, 5}},
	{"weekend", []int{6, 0}},
	{"every day", []int{1, 2, 3, 4, 5, 6, 0}},
}

// UnmarshalJSON reads names and numbers. A name that is none is read as a day out of range, which CheckStanding reports by its path.
func (d *StandingDays) UnmarshalJSON(raw []byte) error {
	var items []any
	if err := json.Unmarshal(raw, &items); err != nil {
		return fmt.Errorf("taskplanner: the days are no list: %w", err)
	}
	*d = nil
	for _, item := range items {
		switch v := item.(type) {
		case float64:
			day := int(v)
			if float64(day) != v {
				day = -1
			}
			*d = append(*d, day)
		case string:
			days := []int{-1}
			for _, n := range standingDayNames {
				if strings.EqualFold(n.name, v) {
					days = n.days
				}
			}
			for _, day := range days { // "monday" beside "weekday" is one Monday
				if !slices.Contains(*d, day) {
					*d = append(*d, day)
				}
			}
		default:
			return fmt.Errorf("taskplanner: a day of the week is a name, not %v", v)
		}
	}
	return nil
}

// StandingCalendar is a time of day ("07:00") on some days of the week (empty is every day) in a zone, an IANA
// name. The model writes the zone only when the person names one; otherwise code sets the person's.
// At is empty when the person named days and no time ("every morning"): they are asked for it (missingTime).
// Said are the words of the request that say when, copied before the time and the days are written: a small model that must copy "each
// Monday" first does not write every day after it, and the words prove the time (missingTime).
type StandingCalendar struct {
	Said string       `json:"said,omitempty"`
	At   string       `json:"at"`
	Days StandingDays `json:"days,omitempty"`
	Zone string       `json:"zone,omitempty"`
}

// strangeNumber gives a number in the words quoted for the calendar that nothing in the schedule accounts for: the 15 of "on the 15th of
// every month at 10:00". A schedule that leaves it out is not the one that was asked for. The numbers of the time, the end, the days and
// the rounds are accounted for. It reads digits only, so a number written as a word is not seen.
func strangeNumber(s StandingSpec, until, now time.Time) (int, bool) {
	known := []int{s.MaxSlots, s.MaxPerDay, len(s.Calendar.Days), 7}
	if s.Every != nil {
		known = append(known, s.Every.Value)
	}
	for _, d := range s.Calendar.Days {
		known = append(known, d, d+1) // some languages number the days of the week, from Sunday or from Monday
	}
	var clocks []int
	if hour, minute, ok := clockPart(s.Calendar.At); ok {
		clocks, known = append(clocks, hour), append(known, minute)
	}
	if s.Until != "" {
		clocks = append(clocks, until.Hour())
		known = append(known, until.Minute(), until.Day(), int(until.Month()), until.Year(), until.Year()%100)
		// "For the next 2 weeks": the end as a number of days, weeks or months, which the end of a day may round up.
		days := int(until.Sub(now).Hours() / 24)
		known = append(known, days, days+1, days/7, (days+1)/7, days/30, (days+1)/30)
	}
	for _, w := range numbersIn(plainDigits(s.Calendar.Said)) {
		if !slices.Contains(known, w.n) && !slices.ContainsFunc(clocks, func(h int) bool { return isHour(w.n, h) }) {
			return w.n, true
		}
	}
	return 0, false
}

// saysAlready says that a period beside the calendar adds nothing to it: a day beside a time on every day or on several ("every weekday" is
// every day of the working week), a week beside a time on named days. A day beside one named day contradicts it. Any other period is a second schedule.
func (c StandingCalendar) saysAlready(every time.Duration) bool {
	return every == 24*time.Hour && len(c.Days) != 1 || len(c.Days) > 0 && every == 7*24*time.Hour
}

// FieldScheduleTime is the field of the ask for the time of day of a schedule. It belongs to no capability.
const FieldScheduleTime = "at"

// missingTime is the ask for the time of day of a calendar that has none, or one nobody said, when nothing else is wrong with the
// schedule: the model must not make a time up, and the person may have meant any.
func missingTime(s StandingSpec, w When) (Ask, bool) {
	if s.Calendar == nil {
		return Ask{}, false
	}
	at := *s.Calendar
	switch {
	case at.At == "":
		at.At = "00:00"
		s.Calendar = &at
	case at.Said == "" || w.Request == "" || at.timeSaid(w.Request): // an answer up to prompt 20 quotes no words
		return Ask{}, false
	}
	if _, issues := CheckStanding(s, w); len(issues) > 0 {
		return Ask{}, false
	}
	return Ask{Field: FieldScheduleTime, Reason: AskMissing, Description: "the time of day at which it is to be done each time"}, true
}

// timeSaid says whether the request shows the time of the calendar, as any other time is shown (TimeSaid): by the words quoted for it, or
// by an answer, which is a line of its own after the request (RequestWithAnswers).
func (c StandingCalendar) timeSaid(request string) bool {
	if TimeSaid(c.At, c.Said, request, Taken{}) {
		return true
	}
	_, answers, _ := strings.Cut(request, "\n")
	for line := range strings.Lines(answers) {
		if TimeSaid(c.At, line, line, Taken{}) {
			return true
		}
	}
	return false
}

// What a refusal of a schedule tells the model to do.
const (
	hintTwoSchedules = "TWO_SCHEDULES: a calendar repeats every week and takes no period beside it. If one of the two says all the user asked for, keep only that one; " +
		"a number of rounds is maxSlots; if neither does, answer UNSUPPORTED"
	hintClock  = `FORMAT: HH:MM, for example "09:00"`
	hintPeriod = "RANGE: a whole number of minutes, hours, days or weeks, at least 15 minutes and at most 400 days"
)

// hintDays names the days a calendar may have.
func hintDays() string {
	names := make([]string, len(standingDayNames))
	for i, d := range standingDayNames {
		names[i] = d.name
	}
	return "RANGE: each day once, one of " + strings.Join(names, ", ")
}

// Standing is a checked standing schedule, ready to be stored: the zone and the end are set and the end is a time.
type Standing struct {
	Task     string
	Every    time.Duration
	Calendar *StandingCalendar
	Until    time.Time
	MaxSlots int
	// On are the keys whose events make a round, and MaxPerDay the rounds they may make in a day, for a schedule that events start.
	On        []string
	MaxPerDay int
	// CatchUpWindow is set by code: DefaultStandingCatchUp, or the period when that is shorter.
	CatchUpWindow time.Duration
	// Jitter is set by code: DefaultStandingJitter for a calendar, none for a period.
	Jitter time.Duration
}

var clockTime = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

// CheckStanding checks a standing schedule against the time and zone of the request and fills in what is code's to fill: the zone of a
// calendar and the end when none is named. It returns every fault at once.
func CheckStanding(s StandingSpec, w When) (Standing, []Issue) {
	var issues []Issue
	bad := func(path, detail string) {
		issues = append(issues, Issue{Code: CodeStanding, Path: "standing." + path, Detail: detail})
	}
	zone := w.Zone
	if zone == "" {
		zone = "UTC"
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		loc, zone = time.UTC, "UTC"
	}
	now := w.Now
	if now.IsZero() {
		now = time.Now()
	}
	out := Standing{Task: s.Task, MaxSlots: s.MaxSlots, CatchUpWindow: DefaultStandingCatchUp}
	if s.Task == "" || utf8.RuneCountInString(s.Task) > maxStandingTask {
		bad("task", "LENGTH")
	}
	if s.MaxPerDay != 0 && len(s.On) == 0 {
		bad("maxPerDay", "NO_EVENTS")
	}
	if len(s.On) > 0 {
		// Events make rounds of their own, or bring one forward beside a period or a calendar (ADR 0056 decision 5: the weekly view, and
		// a round when a new letter comes).
		if len(s.On) > MaxWatchKeys {
			bad("on", "RANGE")
		}
		for _, k := range s.On {
			if k == "" || len(k) > MaxKeyLength || strings.ContainsRune(k, 0) {
				bad("on", "FORMAT")
				break
			}
		}
		out.On, out.MaxPerDay = slices.Clone(s.On), s.MaxPerDay
		if out.MaxPerDay == 0 {
			out.MaxPerDay = DefaultStandingPerDay
		}
		if out.MaxPerDay < 1 || out.MaxPerDay > MaxStandingPerDay {
			bad("maxPerDay", "RANGE")
		}
	}
	every, field := time.Duration(s.EverySeconds)*time.Second, "everySeconds"
	if s.Every != nil {
		every, field = s.Every.period(), "every"
		if s.EverySeconds != 0 {
			bad("every", "TWO_SCHEDULES")
		}
	}
	periodic := s.Every != nil || s.EverySeconds != 0
	if s.Calendar != nil && slices.Equal(slices.Sorted(slices.Values(s.Calendar.Days)), []int{0, 1, 2, 3, 4, 5, 6}) {
		all := *s.Calendar
		all.Days = nil // every day, as an empty list says
		s.Calendar = &all
	}
	if s.Calendar != nil && s.EverySeconds == 0 && s.Calendar.saysAlready(every) {
		periodic = false // "every day at 9": the calendar alone says it
	}
	switch {
	case s.Calendar != nil && periodic:
		bad("calendar", hintTwoSchedules)
	case len(s.On) > 0 && s.Calendar == nil && !periodic:
		out.CatchUpWindow = 0 // events alone make the rounds
	case s.Calendar != nil:
		cal := *s.Calendar
		cal.Days, cal.Said = slices.Clone(cal.Days), ""
		if cal.Zone == "" {
			cal.Zone = zone
		}
		if !clockTime.MatchString(cal.At) {
			bad("calendar.at", hintClock)
		}
		seen := map[int]bool{}
		for _, d := range cal.Days {
			if d < 0 || d > 6 || seen[d] {
				bad("calendar.days", hintDays())
				break
			}
			seen[d] = true
		}
		if _, err := time.LoadLocation(cal.Zone); err != nil {
			bad("calendar.zone", "FORMAT")
		}
		slices.Sort(cal.Days)
		out.Calendar = &cal
		out.Jitter = DefaultStandingJitter
	case !periodic:
		bad("every", "NO_SCHEDULE")
	default:
		out.Every = every
		out.CatchUpWindow = min(out.CatchUpWindow, out.Every)
		if out.Every < MinStandingEvery || out.Every > MaxStandingHorizon {
			bad(field, hintPeriod)
		}
	}
	if s.Until == "" {
		out.Until = now.Add(DefaultStandingHorizon)
	} else if until, err := readUntil(s.Until, loc); err != nil {
		bad("until", "FORMAT")
	} else if !until.After(now) || until.Sub(now) > MaxStandingHorizon {
		bad("until", "RANGE")
	} else {
		out.Until = until
	}
	if out.Calendar != nil && len(issues) == 0 {
		if n, strange := strangeNumber(s, out.Until.In(loc), now); strange {
			bad("calendar", fmt.Sprintf("NUMBER_LEFT_OUT: the user's words hold the number %d that this schedule leaves out. ", n)+
				"If a period, maxSlots or until says it, write that; if none does (a day of the month), answer UNSUPPORTED")
		}
	}
	if s.MaxSlots < 0 || s.MaxSlots > MaxStandingSlots {
		bad("maxSlots", "RANGE")
	}
	return out, issues
}

// readUntil reads an end as the planner writes a time: a local date and time, read in loc, or an RFC 3339 time.
func readUntil(s string, loc *time.Location) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			if layout == "2006-01-02" {
				t = t.AddDate(0, 0, 1).Add(-time.Second) // a day as an end means the whole day
			}
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("taskplanner: the end %q is not a time", s)
}
