// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"fmt"
	"sort"
	"time"
)

// Days of a plan (DESIGN-LANGUAGE-FREE-DAYS.md). The code holds no word of any language: which day a request means is read by the model,
// from the calendar of the call (RenderPlanning), in whatever language the request is written. What the code checks is the shape of the
// day it gets, which needs no word: it parses, it is not before today and it is not beyond a horizon, in the zone of the account.

// CodeDate marks a date in the plan that cannot be right. Its detail says the limit it breaks.
const CodeDate Code = "DATE"

// DayHorizon is how many days ahead a day of a plan may be: five years (1826 days), for a booking made long ahead; a year that is a typing slip
// is still refused.
const DayHorizon = 1826

// When is the context of a request: what the person wrote, and the time and zone it was
// written in. It is what the planner's checks of a plan need beyond the catalog.
type When struct {
	Request string
	Now     time.Time
	Zone    string
	Answers []string // what the person answered so far: the last lines of Request (RequestWithAnswers)
	// Earlier is what the person said before the change that Request is, in a revision: their first request and what was agreed since. A
	// value that is planned again is theirs when it is said there.
	Earlier string
}

// CheckDates faults every date field of the plan that falls before today or after the horizon; for the day of something that has happened
// (Handoff.Past), after today or before the horizon. It speaks only when the time and the zone
// are known.
func CheckDates(w When, p Proposal, cat Catalog) []Issue {
	if w.Now.IsZero() {
		return nil
	}
	loc, err := time.LoadLocation(w.Zone)
	if err != nil {
		return nil
	}
	today := w.Now.In(loc).Format("2006-01-02")
	last := w.Now.In(loc).AddDate(0, 0, DayHorizon).Format("2006-01-02")
	first := w.Now.In(loc).AddDate(0, 0, -DayHorizon).Format("2006-01-02")
	var issues []Issue
	for i, s := range p.Steps {
		def, ok := cat.Lookup(s.Capability)
		if !ok {
			continue
		}
		var in map[string]any
		if json.Unmarshal(s.Input, &in) != nil {
			continue
		}
		props, _ := def.InputSchema["properties"].(map[string]any)
		for field, spec := range props {
			format, _ := spec.(map[string]any)["format"].(string)
			value, _ := in[field].(string)
			got, ok := dayOf(format, value, loc)
			if !ok {
				continue
			}
			path := fmt.Sprintf("steps[%d].input/%s", i, field)
			from, to := today, last
			if def.Handoff.isPast(field) {
				from, to = first, today
			}
			switch {
			case got < from:
				issues = append(issues, Issue{Code: CodeDate, Path: path, Detail: "NOT BEFORE " + from})
			case got > to:
				issues = append(issues, Issue{Code: CodeDate, Path: path, Detail: "NOT AFTER " + to})
			}
		}
	}
	sort.Slice(issues, func(a, b int) bool { return issues[a].Path < issues[b].Path })
	return issues
}

// dayOf returns the calendar day of a value of a date format, in the account's zone.
func dayOf(format, value string, loc *time.Location) (string, bool) {
	switch format {
	case "date":
		if t, err := time.Parse("2006-01-02", value); err == nil {
			return t.Format("2006-01-02"), true
		}
	case "local-date-time":
		if t, err := time.Parse("2006-01-02T15:04:05", value); err == nil {
			return t.Format("2006-01-02"), true
		}
	case "date-time":
		if t, err := time.Parse(time.RFC3339, value); err == nil {
			return t.In(loc).Format("2006-01-02"), true
		}
	}
	return "", false
}
