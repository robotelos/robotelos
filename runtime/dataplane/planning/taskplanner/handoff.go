// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"
)

// Handoff says that the required inputs of a capability are what the person comes back with after they did something themselves, outside
// the system: they sent the letter that an earlier step drafted, and later they have the answer (robotelos/robotelos#783). The owner of
// the capability declares it; the model cannot.
//
// A step of such a capability does not hold the steps before it, as an ordinary missing value does. They run first, and the person is
// asked when the step is reached, with what was prepared. The question then stays open for days, the person is reminded of it a bounded
// number of times, and the goal is not achieved until the step has the values and its outcome holds.
type Handoff struct {
	// WithinSeconds is how long the person has, from the moment they are asked. After it the question lapses as any question does.
	WithinSeconds int64 `json:"withinSeconds"`
	// RemindSeconds is the time between two reminders; zero reminds never.
	RemindSeconds int64 `json:"remindSeconds,omitempty"`
	// MaxReminders is how many reminders there are at most.
	MaxReminders int `json:"maxReminders,omitempty"`
	// Past names the date inputs that say when something happened ("when did you send it?"): "on Monday" is then the last Monday, and
	// "yesterday" a day like any other. Without it a day is one to come, as for a booking.
	Past []string `json:"past,omitempty"`
}

// isPast says whether the field is a day that has been. It holds for no field without a handoff.
func (h *Handoff) isPast(field string) bool { return h != nil && slices.Contains(h.Past, field) }

// broughtBack are the inputs that only the person can give after a handoff: the required ones that no step can produce.
func broughtBack(d CapabilityDef) []string {
	if d.Handoff == nil {
		return nil
	}
	return slices.DeleteFunc(requiredFields(d.InputSchema), func(field string) bool {
		port, typed := d.InputTypes[field]
		return typed && !port.FromPerson
	})
}

// leaveOpen takes out of the handoff steps of the plan every value the person comes back with, unless the request shows that they gave it
// already (a valid value labelled as theirs, with words of the request), and marks it as open. Whatever else the model wrote there, a
// placeholder or its own idea of a result, is about something that has not happened yet.
func leaveOpen(p *PlanAnswer, cat Catalog, request string) {
	p.Steps = slices.Clone(p.Steps)
	for i := range p.Steps {
		s := &p.Steps[i]
		def, ok := cat.Lookup(s.Capability)
		if !ok || def.Handoff == nil {
			continue
		}
		given := map[string]bool{}
		for _, slot := range ClassifySlotsFor(def, s.Input, s.Provenance, request) {
			label := s.Provenance[slot.Field]
			given[slot.Field] = slot.Status == SlotFilled && label.Source == SourceUser && quoteIsIn(label.Quote, request)
		}
		input := inputObject(s.Input)
		s.Provenance = maps.Clone(s.Provenance)
		for _, field := range broughtBack(def) {
			if !given[field] {
				delete(input, field)
				delete(s.Provenance, field)
				s.Open = append(s.Open, field)
			}
		}
		slices.Sort(s.Open)
		if raw, err := json.Marshal(input); err == nil {
			s.Input = raw
		}
	}
}

// The bounds of a handoff. A person is not reminded more often than every hour, whatever an owner declares.
const (
	MaxHandoffWithin = MaxWatchHorizon
	MinHandoffRemind = time.Hour
	MaxHandoffRemind = 20
)

// Within is how long the person has.
func (h Handoff) Within() time.Duration { return time.Duration(h.WithinSeconds) * time.Second }

// ReminderAt is when reminder k (from 1) is due for a question that was asked at the time asked.
func (h Handoff) ReminderAt(asked time.Time, k int) time.Time {
	return asked.Add(time.Duration(k) * time.Duration(h.RemindSeconds) * time.Second)
}

// RemindersDue is the number of the latest reminder that is due at now for a question that was asked at the time asked, zero when none
// is. Reminders that were missed meanwhile are not made up for: only the latest counts.
func (h Handoff) RemindersDue(asked, now time.Time) int {
	if h.RemindSeconds <= 0 || !now.After(asked) {
		return 0
	}
	return int(min(int64(now.Sub(asked)/time.Second)/h.RemindSeconds, int64(h.MaxReminders)))
}

func checkHandoff(d CapabilityDef) error {
	h := d.Handoff
	days := dayFields(d)
	for _, field := range h.Past {
		if !days[field] {
			return fmt.Errorf("a handoff names the input %q as a day that has been, and it is no date", field)
		}
	}
	switch {
	case len(broughtBack(d)) == 0:
		return errors.New("a handoff needs a required input: it is what the person comes back with")
	case h.WithinSeconds <= 0 || h.WithinSeconds > int64(MaxHandoffWithin/time.Second):
		return fmt.Errorf("a handoff must be open for more than zero seconds and at most %s", MaxHandoffWithin)
	case (h.RemindSeconds == 0) != (h.MaxReminders == 0):
		return errors.New("reminders of a handoff need both a period and a number")
	case h.RemindSeconds == 0:
		return nil
	case h.RemindSeconds < int64(MinHandoffRemind/time.Second):
		return fmt.Errorf("the reminders of a handoff must be at least %s apart", MinHandoffRemind)
	case h.MaxReminders < 0 || h.MaxReminders > MaxHandoffRemind:
		return fmt.Errorf("a handoff has at most %d reminders", MaxHandoffRemind)
	case h.RemindSeconds >= h.WithinSeconds/int64(h.MaxReminders):
		return errors.New("the last reminder of a handoff must come before the question lapses")
	}
	return nil
}
