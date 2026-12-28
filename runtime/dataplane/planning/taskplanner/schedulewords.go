// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// scheduleWords holds the numbers of a request against the schedule the model made of it. Code reads no word of any language: it sees that
// a number was left out ("on the 15th of every month"), and never one that is written as a word ("every second Friday").
type scheduleWords struct {
	spec    StandingSpec
	until   time.Time // in the zone of the person; zero when the request names no end
	now     time.Time
	request string // as it was made, without the answers
	answers []string
}

func newScheduleWords(s StandingSpec, until time.Time, w When) scheduleWords {
	out := scheduleWords{spec: s, now: w.Now, request: plainDigits(w.Request), answers: w.Answers}
	if tail := RequestWithAnswers("", w.Answers); tail != "" {
		out.request = strings.TrimSuffix(out.request, plainDigits(tail))
	}
	if out.request == "" && s.Calendar != nil {
		out.request = plainDigits(s.Calendar.Said)
	}
	if out.now.IsZero() {
		out.now = time.Now()
	}
	if s.Until != "" {
		loc, err := time.LoadLocation(w.Zone)
		if err != nil {
			loc = time.UTC
		}
		out.until, out.now = until.In(loc), out.now.In(loc)
	}
	return out
}

// timeSaid says whether the person said the time of the calendar: in the request, by the words quoted for it, or in an answer.
func (w scheduleWords) timeSaid() bool {
	at, said := w.spec.Calendar.At, plainDigits(w.spec.Calendar.Said)
	if TimeSaid(at, "", w.request, Taken{}) { // written with a colon
		return true
	}
	if hour, minute, ok := clockPart(at); ok && quoteIsIn(said, w.request) && !splitsANumber(said, w.request) {
		left := w.withoutOthers(said)
		if isTime(left, hour, minute) || len(left) == 1 && left[0].n >= 100 && left[0].n == hour*100+minute {
			return true
		}
	}
	return slices.ContainsFunc(w.answers, func(a string) bool {
		return TimeSaid(at, a, a, Taken{}) || strings.TrimSpace(a) != "" && len(numbersIn(plainDigits(a))) == 0
	})
}

// strangeNumber gives a number of the request that neither the schedule nor its task holds. A schedule that leaves it out is only close to
// the one that was asked for.
func (w scheduleWords) strangeNumber() (int, bool) {
	var said, at string
	if w.spec.Calendar != nil {
		said, at = w.spec.Calendar.Said, w.spec.Calendar.At
	}
	left := w.withoutOthers(w.request)
	// The task explains a number that the words for the time do not hold: "the 5 best offers", and not the 15 it copied from them.
	count := func(numbers []writtenNumber, n int) int {
		return len(slices.DeleteFunc(slices.Clone(numbers), func(x writtenNumber) bool { return x.n != n }))
	}
	when := numbersIn(plainDigits(said))
	for _, n := range numbersIn(plainDigits(w.spec.Task)) {
		if count(left, n.n) > count(when, n.n) {
			left = drop(left, func(x int) bool { return x == n.n })
		}
	}
	hour, minute, timed := clockPart(at)
	switch {
	case !timed: // a period or an event has no time of day, so one that was said is left over
	case TimeSaid(at, "", w.request, Taken{}):
		left = cutTime(left, at)
	default:
		left = w.withoutClock(left, hour, minute)
	}
	if len(left) == 0 {
		return 0, false
	}
	return left[0].n, true
}

// withoutClock drops the numbers a time may be worded with when it is not written with a colon: the hour, and the minutes after or before
// it ("halb 8" and "a quarter to 8" are 07:30 and 07:45, "5 to 9" is 08:55). Each is dropped once.
func (w scheduleWords) withoutClock(left []writtenNumber, hour, minute int) []writtenNumber {
	exact := func(n int) bool { return isHour(n, hour) || hour == 0 && n == 24 || n >= 100 && n == hour*100+minute }
	if minute == 0 {
		// An answer that gives a full hour leaves none for the request: its number is something else.
		if slices.ContainsFunc(w.answers, func(a string) bool { return TimeSaid(w.spec.Calendar.At, a, a, Taken{}) }) {
			return left
		}
		if at := drop(left, exact); len(at) < len(left) {
			return drop(at, func(n int) bool { return n == 0 })
		}
		return left
	}
	at := drop(left, func(n int) bool { return exact(n) || isHour(n, (hour+1)%24) })
	if len(at) == len(left) {
		return left // "on the 15th" is no quarter past nine
	}
	return drop(at, func(n int) bool { return n == minute || n == 60-minute })
}

// weekdayOrdinal is the number of a weekday where the days are counted from Sunday and written with the ordinal sign: 2ª is Monday.
var weekdayOrdinal = regexp.MustCompile(`(?:^|\D)([2-7])\x{AA}`)

var (
	seconds = regexp.MustCompile(`(\b\d{1,2}:\d{2}):00\b`)
	offset  = regexp.MustCompile(`[+\-−](\d{1,2})(?::?(\d{2}))?\b`)
	decimal = regexp.MustCompile(`\b(\d{1,3})[.,](\d{1,2})\b`)
)

// plain is the text without the numbers that are told by the signs around them: the seconds of a time, the offset of the zone ("+5:30") and
// a period in parts of a unit ("1.5").
func (w scheduleWords) plain(text string) string {
	text = seconds.ReplaceAllString(text, "$1")
	if c := w.spec.Calendar; c != nil && c.Zone != "" {
		if loc, err := time.LoadLocation(c.Zone); err == nil {
			_, east := w.now.In(loc).Zone()
			text = offset.ReplaceAllStringFunc(text, func(m string) string {
				at := offset.FindStringSubmatch(m)
				hours, _ := strconv.Atoi(at[1])
				minutes, _ := strconv.Atoi(at[2])
				said := (hours*60 + minutes) * 60
				if !strings.HasPrefix(m, "+") {
					said = -said
				}
				if said != east {
					return m
				}
				return " "
			})
		}
	}
	if w.spec.Every != nil {
		every := w.spec.Every.period()
		text = decimal.ReplaceAllStringFunc(text, func(m string) string {
			n, err := strconv.ParseFloat(strings.Replace(m, ",", ".", 1), 64)
			for _, u := range standingUnits {
				if err == nil && every > 0 && time.Duration(n*float64(u.d)) == every {
					return " "
				}
			}
			return m
		})
	}
	return text
}

// withoutOthers gives the numbers of the text that the schedule explains by something other than its time: the end, the rounds, the period,
// the events, the days and the zone. Each explains one number.
func (w scheduleWords) withoutOthers(text string) []writtenNumber {
	s := w.spec
	left := numbersIn(w.plain(text))
	var days StandingDays
	if s.Calendar != nil {
		days = s.Calendar.Days
	}
	for _, m := range weekdayOrdinal.FindAllStringSubmatch(text, -1) {
		if n, _ := strconv.Atoi(m[1]); slices.Contains(days, n-1) {
			left = drop(left, func(x int) bool { return x == n })
		}
	}
	if !w.until.IsZero() {
		left = w.withoutEnd(left)
	}
	if s.Every != nil {
		every := s.Every.period()
		left = drop(left, func(n int) bool { // "every 24 hours" may be written as a day
			for _, u := range standingUnits {
				if every > 0 && time.Duration(n)*u.d == every {
					return true
				}
			}
			return false
		})
	}
	for _, key := range s.On {
		for _, k := range numbersIn(key) { // permit/42
			left = drop(left, func(n int) bool { return n == k.n })
		}
	}
	counts := []int{s.MaxSlots, s.MaxPerDay}
	if len(days) > 2 {
		counts = append(counts, len(days)) // "5 days a week"; one or two may be the weeks of "every 2 weeks"
	}
	for _, c := range counts {
		if c != 0 {
			left = drop(left, func(n int) bool { return n == c })
		}
	}
	return left
}

// withoutEnd drops the end: its date, with its time of day, or its distance from now ("for the next 2 weeks").
func (w scheduleWords) withoutEnd(left []writtenNumber) []writtenNumber {
	last := w.until
	days := []time.Time{last}
	if last.Hour() == 0 && last.Minute() == 0 {
		days = append(days, last.AddDate(0, 0, -1)) // midnight is the end of the day before
	}
	for _, d := range days {
		rest := TakenDay{Day: d.Day(), Month: int(d.Month()), Year: d.Year()}.cut(left)
		if len(rest) == len(left) {
			continue
		}
		rest = drop(rest, func(n int) bool { return n == d.Year() })
		if clock := last.Format("15:04"); clock != "00:00" {
			rest = cutTime(rest, clock)
		}
		return rest
	}
	rest := drop(left, func(n int) bool {
		if n < 1 || n > 400 {
			return false
		}
		for _, end := range []time.Time{w.now.AddDate(0, 0, n), w.now.AddDate(0, 0, 7*n), w.now.AddDate(0, n, 0), w.now.AddDate(n, 0, 0)} {
			if gap := last.Sub(end); gap > -36*time.Hour && gap < 36*time.Hour {
				return true
			}
		}
		return false
	})
	if len(rest) < len(left) {
		return rest
	}
	return drop(left, func(n int) bool { return n == days[len(days)-1].Year() }) // "until the end of 2026"
}

// drop takes the first number that fits out of the row.
func drop(left []writtenNumber, fits func(int) bool) []writtenNumber {
	if i := slices.IndexFunc(left, func(w writtenNumber) bool { return fits(w.n) }); i >= 0 {
		return cut(left, i, i+1)
	}
	return left
}
