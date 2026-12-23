// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"regexp"
	"strconv"
	"time"
)

// DaySpec is what the model says a day means, in a form that is the same in every language: a weekday (one of the seven identifiers of
// Weekdays, which are the vocabulary of this interface and are never searched for in what a person wrote), a
// number of days from today, or a month and a day with an optional year. The model translates the person's words into it; code works
// out the date. The code holds no word of any language, and the model does no counting, which a small local model does badly.
type DaySpec struct {
	Weekday string `json:"weekday,omitempty"`  // an identifier of Weekdays: the next such day after today
	InDays  *int   `json:"in_days,omitempty"`  // 0 today, 1 tomorrow, and so on; -1 yesterday, for a day that has been
	Month   int    `json:"on_month,omitempty"` // with Day: that date, in Year, or the next one from today when no year is given
	Day     int    `json:"on_day,omitempty"`
	Year    int    `json:"on_year,omitempty"`
}

// Weekdays are the identifiers of the days of the week that the answer schema allows for a DaySpec, in the order of the week.
var Weekdays = []string{"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"}

var weekdayOf = map[string]time.Weekday{
	"monday": time.Monday, "tuesday": time.Tuesday, "wednesday": time.Wednesday, "thursday": time.Thursday,
	"friday": time.Friday, "saturday": time.Saturday, "sunday": time.Sunday,
}

// Resolve gives the calendar day (YYYY-MM-DD) the spec means, counted from the day of now in its own zone. It says false for a spec that
// means nothing or means two things, and for a date that does not exist.
func (d DaySpec) Resolve(now time.Time) (string, bool) { return d.ResolveIn(now, false) }

// ResolveIn is Resolve, and with past the same for a day that has been (Handoff.Past): a weekday is the last such day before today, a
// month and a day without a year the last such date up to today, days are counted back as negative numbers, and a day after today is none.
func (d DaySpec) ResolveIn(now time.Time, past bool) (string, bool) {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	sign := 1
	if past {
		sign = -1
	}
	kinds := 0
	if d.Weekday != "" {
		kinds++
	}
	if d.InDays != nil {
		kinds++
	}
	if d.Month != 0 || d.Day != 0 || d.Year != 0 {
		kinds++
	}
	if kinds != 1 {
		return "", false
	}
	switch {
	case d.Weekday != "":
		want, known := weekdayOf[d.Weekday]
		if !known {
			return "", false
		}
		for i := 1; i <= 7; i++ {
			day := today.AddDate(0, 0, i*sign)
			if day.Weekday() == want {
				return day.Format("2006-01-02"), true
			}
		}
	case d.InDays != nil:
		if n := *d.InDays * sign; n < 0 || n > DayHorizon {
			return "", false
		}
		return today.AddDate(0, 0, *d.InDays).Format("2006-01-02"), true
	default:
		if d.Month < 1 || d.Month > 12 || d.Day < 1 || d.Day > 31 {
			return "", false
		}
		year := d.Year
		if year == 0 {
			year = today.Year()
		}
		day := time.Date(year, time.Month(d.Month), d.Day, 0, 0, 0, 0, time.UTC)
		if int(day.Month()) != d.Month || day.Day() != d.Day {
			return "", false // there is no such date
		}
		if d.Year == 0 && (day.Before(today) && !past || day.After(today) && past) {
			day = day.AddDate(sign, 0, 0)
			if int(day.Month()) != d.Month || day.Day() != d.Day {
				return "", false // 29 February of a year without one
			}
		}
		if past && day.After(today) {
			return "", false
		}
		return day.Format("2006-01-02"), true
	}
	return "", false
}

// ApplyDays puts into every date field of the plan the day its label names (FieldSource.Day), in place of what the model wrote there.
// Where the field holds a time of day as well (local-date-time), the time of the model stays. A label without a day, a spec that
// resolves to nothing, or a value of a format that is not handled leave the model's value as it is: CheckDates and the grounding of the
// quote still judge it.
func ApplyDays(w When, p *PlanAnswer, cat Catalog) {
	if p == nil || w.Now.IsZero() {
		return
	}
	loc, err := time.LoadLocation(w.Zone)
	if err != nil {
		return
	}
	now := w.Now.In(loc)
	for i := range p.Steps {
		def, ok := cat.Lookup(p.Steps[i].Capability)
		if !ok {
			continue
		}
		var in map[string]json.RawMessage
		if json.Unmarshal(p.Steps[i].Input, &in) != nil || in == nil {
			continue
		}
		props, _ := def.InputSchema["properties"].(map[string]any)
		changed := false
		for field, label := range p.Steps[i].Provenance {
			if label.Day == nil {
				continue
			}
			format, _ := props[field].(map[string]any)["format"].(string)
			day, ok := label.Day.ResolveIn(now, def.Handoff.isPast(field))
			if !ok {
				continue
			}
			if label.Day.keepsTheWrittenDate(in[field], label.Quote) {
				continue
			}
			switch format {
			case "date":
				in[field] = json.RawMessage(`"` + day + `"`)
				changed = true
			case "local-date-time":
				var old string
				if json.Unmarshal(in[field], &old) != nil || len(old) < len("2006-01-02T15:04:05") {
					continue
				}
				in[field] = json.RawMessage(`"` + day + old[len("2006-01-02"):] + `"`)
				changed = true
			}
		}
		if changed {
			if out, err := json.Marshal(in); err == nil {
				p.Steps[i].Input = out
			}
		}
	}
}

// keepsTheWrittenDate says whether the date the model wrote stays although the weekday label says otherwise. It stays when it is that
// weekday (the label is an echo of the date the model meant: "June 15, 2030" is a Saturday, "tonight" is today), and when the person
// wrote its day of the month as a number ("am 1. Dezember" and 2026-12-01): then the person gave a date and the model mislabelled it as
// a weekday. Only a weekday that disagrees with the date, with no such number in the words, is counted by code: that is the model
// miscounting. The comparison is of digits and reads no word.
func (d DaySpec) keepsTheWrittenDate(value json.RawMessage, quote string) bool {
	var text string
	if json.Unmarshal(value, &text) != nil || len(text) < len("2006-01-02") {
		return false
	}
	written, err := time.Parse("2006-01-02", text[:len("2006-01-02")])
	if err != nil {
		return false
	}
	if want, known := weekdayOf[d.Weekday]; known && written.Weekday() == want {
		return true
	}
	for _, run := range dayNumber.FindAllString(timeOfDay.ReplaceAllString(quote, " "), -1) {
		if n, err := strconv.Atoi(run); err == nil && n == written.Day() {
			return true
		}
	}
	return false
}

// timeOfDay is a time written with a colon (14:30, 7:05): its numbers are not a day of the month.
var timeOfDay = regexp.MustCompile(`\d{1,2}:\d{2}`)

// dayNumber is a number written in digits, as a whole number of its own.
var dayNumber = regexp.MustCompile(`\d+`)

// NamedDay is the day the person named for a field of a step (YYYY-MM-DD), as ApplyDays takes it: the day of the label, or the written date
// where that stays. The label may have any source: a field that is asked as missing is labelled default although the request names its
// day. What counts is that the label quotes words of the planning request (w.Request); without them it says false. Code reads no word,
// so it cannot tell whether the quoted words name a day: a model that quotes other words of the request beside a day is believed.
func NamedDay(w When, s AnswerStep, field string) (string, bool) {
	label := s.Provenance[field]
	if label.Day == nil || w.Now.IsZero() || !quoteIsIn(label.Quote, w.Request) {
		return "", false
	}
	loc, err := time.LoadLocation(w.Zone)
	if err != nil {
		return "", false
	}
	day, ok := label.Day.Resolve(w.Now.In(loc))
	if !ok {
		return "", false
	}
	var in map[string]json.RawMessage
	var written string
	if json.Unmarshal(s.Input, &in) == nil && label.Day.keepsTheWrittenDate(in[field], label.Quote) && json.Unmarshal(in[field], &written) == nil {
		return written[:len("2006-01-02")], true // keepsTheWrittenDate has read a date at the start
	}
	return day, true
}
