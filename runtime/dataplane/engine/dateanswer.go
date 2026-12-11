// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/inputschema"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// An answer to a question about a date may say which day and which time were meant instead of writing the date
// (docs/architecture/robotelos-agent/DESIGN-TYPED-DATE-ANSWERS.md). The model translates the person's words into a day spec; code works out
// the date, from the instant the answer was recorded and the zone the planning was made with. Nothing is guessed: what is not known is
// refused with its reason, and the person is asked again.

// spokenWhen is a day and a time as the person said them.
type spokenWhen struct {
	Day  *taskplanner.DaySpec `json:"day,omitempty"`
	Time string               `json:"time,omitempty"` // HH:MM on the 24-hour clock
}

// composeDates returns the answer with every day-and-time object of an asked date field written out as the date the contract asks
// for. An object for a field of another kind is left as it is: the contract refuses it. at is the instant the answer was recorded.
//
// doubt says that a day in the answer needs the person's yes before the step is sent: it contradicts the day that is known, or no day is
// known and a wrong date of this capability is not cheap. Code cannot tell whether the person's words named the day or the model made
// it up. A time of day the words of the answer (a.Words) do not show is in doubt too (timeInDoubt).
func composeDates(o Obligation, a ObligationAnswer, def taskplanner.CapabilityDef, at time.Time) (composed ObligationAnswer, doubt bool, err error) {
	props, _ := def.InputSchema["properties"].(map[string]any)
	out := a
	out.Values = maps.Clone(a.Values)
	fault := &InputError{}
	for _, ask := range o.Asks {
		raw := bytes.TrimSpace(a.Values[ask.Field])
		spec, _ := props[ask.Field].(map[string]any)
		format, _ := spec["format"].(string)
		if len(raw) == 0 {
			continue
		}
		// A time of day is judged in every format that holds one, a local time too; only a date is composed.
		doubt = doubt || o.timeInDoubt(ask, format, raw, a.Words)
		if !isDateFormat(format) {
			continue
		}
		// A date written as a string is the model's day as much as a day object is. It stays as written; the contract judges it.
		if raw[0] != '{' {
			doubt = doubt || dayInDoubt(writtenDay(raw), o.knownDay(ask), def)
			continue
		}
		value, said, why := o.composeDate(ask, format, raw, at)
		if why != "" {
			fault.Faults = append(fault.Faults, FieldFault{
				Path: "/" + ask.Field, Code: inputschema.Format, Constraint: constraintOf(def.InputSchema, ask.Field) + "; " + why,
			})
			continue
		}
		doubt = doubt || dayInDoubt(said, o.knownDay(ask), def)
		// A kept time is judged by the words that gave it, as recorded when it was kept.
		if p := o.parts[ask.Field]; p.Unshown && answeredTime(format, raw) == "" {
			doubt = true
		}
		encoded, err := json.Marshal(value)
		if err != nil {
			return ObligationAnswer{}, false, fmt.Errorf("encode the date of %q: %w", ask.Field, err)
		}
		out.Values[ask.Field] = encoded
	}
	if len(fault.Faults) > 0 {
		return ObligationAnswer{}, false, fault
	}
	return out, doubt, nil
}

func isDateFormat(format string) bool { return format == "date" || format == "local-date-time" }

// timeInDoubt says that the time of day an answer gives for a field needs the person's yes (design-time-nobody-said.md, section 4): the
// words of the message do not show it (taskplanner.TimeShown), and it is not the time of the guess on offer, which a yes turns into. Only
// the time part of the guess counts: "yes, but Saturday" keeps its time on another day. Without words no time is judged, as before they
// were kept: a command an older gateway recorded, or a value kept before.
func (o Obligation) timeInDoubt(ask taskplanner.Ask, format string, raw json.RawMessage, words string) bool {
	if strings.TrimSpace(words) == "" {
		return false
	}
	value := answeredTime(format, raw)
	if value == "" {
		return false
	}
	if guess := o.guessedClock(ask); guess != "" && clockOf(value) == guess {
		return false
	}
	return !taskplanner.TimeShown(value, words)
}

// answeredTime is the time of day a value gives for a field of a format that holds one, as written, with its date when it has one; ""
// when it gives none. A zoned date-time is never a time the words can show: it is asked back.
func answeredTime(format string, raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return ""
	}
	if raw[0] == '{' {
		var spoken spokenWhen
		if !isDateFormat(format) || json.Unmarshal(raw, &spoken) != nil {
			return ""
		}
		return spoken.Time
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	switch format {
	case "local-time", "local-date-time", "date-time":
		return s
	}
	return ""
}

// guessedClock is the time of day of the guess that is on offer, as HH:MM, or "" when none is.
func (o Obligation) guessedClock(ask taskplanner.Ask) string {
	var guess string
	if ask.Reason != taskplanner.AskConfirm || json.Unmarshal(ask.Assumed, &guess) != nil {
		return ""
	}
	return clockOf(guess)
}

// clockOf is the time of day of a time or a local date-time as HH:MM, seconds dropped; "" for a value that has none or has a zone.
func clockOf(value string) string {
	if i := strings.IndexAny(value, "T "); i >= 0 {
		value = value[i+1:]
	}
	for _, layout := range []string{"15:04", "15:04:05", "15:04:05.999999999"} {
		if t, err := time.Parse(layout, value); err == nil {
			return t.Format("15:04")
		}
	}
	return ""
}

// dayInDoubt says that a day given for a field needs the person's yes: it is not the known one, and either one is known or a wrong date
// of the capability is not cheap. An empty day is none.
func dayInDoubt(said, known string, def taskplanner.CapabilityDef) bool {
	return said != "" && said != known && (known != "" || !def.WrongDateIsCheap)
}

// writtenDay is the date a string value starts with, or "" when it starts with none.
func writtenDay(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) != nil || len(s) < len(time.DateOnly) {
		return ""
	}
	if _, err := time.Parse(time.DateOnly, s[:len(time.DateOnly)]); err != nil {
		return ""
	}
	return s[:len(time.DateOnly)]
}

// changedDaysInDoubt are the steps of the plan, with the changes made, of which a date changed beside the answer needs a yes. There is
// no guess on offer for a changed value: the known day is the one the person had named for the field. A step that needs approval has
// its question already.
func (e *Engine) changedDaysInDoubt(o Obligation, revised taskplanner.Plan, changes map[string]json.RawMessage) []string {
	var keys []string
	for _, s := range revised.Steps {
		def, ok := e.cfg.Catalog.Lookup(s.Capability)
		var input map[string]json.RawMessage
		if !ok || s.Approval || json.Unmarshal(s.Input, &input) != nil {
			continue
		}
		props, _ := def.InputSchema["properties"].(map[string]any)
		for field, value := range input {
			name := s.Key + "." + field
			if _, changed := changes[name]; !changed {
				continue
			}
			spec, _ := props[field].(map[string]any)
			if format, _ := spec["format"].(string); isDateFormat(format) && dayInDoubt(writtenDay(value), o.OtherDays[name], def) {
				keys = append(keys, s.Key)
				break
			}
		}
	}
	return keys
}

// namedPlanDays are the days the person had named for any field of the plan, by "step.field" (namedDays).
func namedPlanDays(w taskplanner.When, answer json.RawMessage) map[string]string {
	a, err := taskplanner.DecodeAnswer(answer)
	if err != nil || a.Plan == nil {
		return nil
	}
	out := map[string]string{}
	for _, s := range a.Plan.Steps {
		for field := range s.Provenance {
			if day, ok := taskplanner.NamedDay(w, s, field); ok {
				out[s.Key+"."+field] = day
			}
		}
	}
	return out
}

// composeDate writes out one value, or says why it cannot be. said is the day the person said: in the answer, or a day kept before
// (parts); it is empty for a time alone that the known day completes.
func (o Obligation) composeDate(ask taskplanner.Ask, format string, raw []byte, at time.Time) (value, said, why string) {
	var spoken spokenWhen
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&spoken); err != nil {
		return "", "", "the value is not a day and a time"
	}
	// A half kept before (dayparts.go) gives what the answer does not: the time as it was kept, the day counted from the instant it was said.
	clock := spoken.Time
	if clock == "" && format == "local-date-time" {
		clock = o.parts[ask.Field].Time
	}
	switch {
	case format == "date" && spoken.Time != "":
		return "", "", "a date has no time"
	case format == "local-date-time" && clock == "":
		return "", "", "a time is needed"
	case clock != "":
		if !isClock(clock) {
			return "", "", "the time must be HH:MM"
		}
	}
	var day string
	kept, keptOK := o.keptDay(ask)
	if !keptOK && spoken.Day == nil {
		return "", "", "the day cannot be worked out"
	}
	if spoken.Day != nil {
		loc, err := time.LoadLocation(o.Zone)
		if err != nil || o.Zone == "" || at.IsZero() {
			return "", "", "the day cannot be worked out"
		}
		var ok bool
		if day, ok = spoken.Day.Resolve(at.In(loc)); !ok {
			return "", "", "the day is not a real or unambiguous day"
		}
		said = day
	} else if kept != "" {
		// A kept day is a day the person said, and wins over the known one; it is no known day, against which it would never be in doubt.
		day, said = kept, kept
	} else if day = o.knownDay(ask); day == "" {
		return "", "", "a day is needed"
	}
	if format == "date" {
		return day, said, ""
	}
	return day + "T" + clock + ":00", said, ""
}

// knownDay is the day the person need not say again: the date of the guess that is on offer, or the day the person had named when the
// plan was made. Today is never assumed.
func (o Obligation) knownDay(ask taskplanner.Ask) string {
	if ask.Reason == taskplanner.AskConfirm {
		var guess string
		if json.Unmarshal(ask.Assumed, &guess) == nil && len(guess) >= len(time.DateOnly) {
			if _, err := time.Parse(time.DateOnly, guess[:len(time.DateOnly)]); err == nil {
				return guess[:len(time.DateOnly)]
			}
		}
	}
	return o.Days[ask.Field]
}

// take composes the dates of the answer and of the values kept before it, each from the moment it was said, and fills the input of the
// step; doubt is that of composeDates. An answer that gives everything again is used as given, without the kept values. It is what the
// engine does with an answer, and what is tried when the answer is recorded.
func (o Obligation) take(a ObligationAnswer, def taskplanner.CapabilityDef, input json.RawMessage, at time.Time) (filled json.RawMessage, doubt bool, err error) {
	if o.givesEverythingAgain(a) {
		o.Asks, o.kept = o.asked, nil
	}
	composed, doubt, err := composeDates(o, a, def, at)
	if err != nil {
		return nil, false, err
	}
	all := o
	if len(o.kept) > 0 {
		all.Asks = o.asked
	}
	for _, ask := range all.Asks {
		k, ok := o.kept[ask.Field]
		if !ok {
			continue
		}
		one := o
		one.Asks = []taskplanner.Ask{ask}
		earlier, unsure, err := composeDates(one, ObligationAnswer{Values: map[string]json.RawMessage{ask.Field: k.Value}}, def, k.At)
		if err != nil {
			return nil, false, err
		}
		composed.Values[ask.Field] = earlier.Values[ask.Field]
		// A kept time is judged by the words that gave it, as recorded then, never by those of the message that completes the question.
		doubt = doubt || unsure || k.Unshown
	}
	filled, err = all.Fill(composed, def, input)
	return filled, doubt, err
}

// namedDays are the days the person had named for the asked fields of a step, from the answer of the planner that made the plan and the
// time and zone it was asked with.
func namedDays(w taskplanner.When, answer json.RawMessage, step string, asks []taskplanner.Ask) map[string]string {
	a, err := taskplanner.DecodeAnswer(answer)
	if err != nil || a.Plan == nil {
		return nil
	}
	out := map[string]string{}
	for _, s := range a.Plan.Steps {
		if s.Key != step {
			continue
		}
		for _, ask := range asks {
			if day, ok := taskplanner.NamedDay(w, s, ask.Field); ok {
				out[ask.Field] = day
			}
		}
	}
	return out
}

// willRefuse tries, when an answer is recorded, what the engine will do with it, with what the question keeps. It changes nothing. A
// question that keeps no schema, or a step that cannot be found, is left to the engine alone.
func willRefuse(ctx context.Context, tx *sql.Tx, runID string, o Obligation, a ObligationAnswer, at time.Time) (bool, error) {
	if o.Schema == nil || len(o.Asks) == 0 {
		return false, nil
	}
	var raw string
	if err := tx.QueryRowContext(ctx, `SELECT coalesce(plan::text, '') FROM robotelos_engine_runs WHERE run_id = $1`, runID).Scan(&raw); err != nil {
		return false, fmt.Errorf("engine: read the plan of %s: %w", runID, err)
	}
	if raw == "" {
		return false, nil
	}
	var plan taskplanner.Plan
	if err := json.Unmarshal([]byte(raw), &plan); err != nil {
		return false, fmt.Errorf("engine: the plan of %s cannot be read: %w", runID, err)
	}
	for _, s := range plan.Steps {
		if s.Key == o.Task {
			_, _, err := o.take(a, taskplanner.CapabilityDef{ID: o.Asks[0].Capability, InputSchema: o.Schema}, s.Input, at)
			return errors.Is(err, ErrAnswerInvalid), nil
		}
	}
	return false, nil
}
