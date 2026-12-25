// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"errors"
	"fmt"
	"slices"
	"time"
	_ "time/tzdata" // the zone of a calendar must load on every host
)

// Calendar is the schedule of a standing goal that falls due by the calendar (robotelos/robotelos#780): at a local time of day, on
// some days of the week, in a named time zone. A slot is due at that local time, so a change of daylight saving time keeps the
// hour the person said. A local time that does not exist on a day (the hour skipped in spring) falls due at the same distance after
// the skip, as Go's time.Date normalises it; a local time that exists twice (the hour repeated in autumn) falls due at its first.
type Calendar struct {
	// At is the local time of day, "15:04".
	At string `json:"at"`
	// Days are the days of the week, 0 (Sunday) to 6; empty is every day.
	Days []time.Weekday `json:"days,omitempty"`
	// Zone is an IANA time zone name, such as "Europe/Berlin".
	Zone string `json:"zone"`
}

// check says what is wrong with the calendar, if anything.
func (c Calendar) check() error {
	if _, err := time.Parse("15:04", c.At); err != nil {
		return fmt.Errorf("engine: the time of day %q of a calendar is not hh:mm", c.At)
	}
	if c.Zone == "" {
		return errors.New("engine: a calendar names its time zone")
	}
	if _, err := time.LoadLocation(c.Zone); err != nil {
		return fmt.Errorf("engine: the time zone %q of a calendar is unknown", c.Zone)
	}
	seen := map[time.Weekday]bool{}
	for _, d := range c.Days {
		if d < time.Sunday || d > time.Saturday || seen[d] {
			return errors.New("engine: the days of a calendar are distinct days of the week, 0 to 6")
		}
		seen[d] = true
	}
	return nil
}

// after is the first time the calendar falls due strictly after t. A checked calendar falls due within eight days.
func (c Calendar) after(t time.Time) time.Time {
	loc, err := time.LoadLocation(c.Zone)
	if err != nil {
		loc = time.UTC // never reached for a checked calendar
	}
	at, _ := time.Parse("15:04", c.At)
	local := t.In(loc)
	for i := range 9 {
		d := local.AddDate(0, 0, i)
		due := time.Date(d.Year(), d.Month(), d.Day(), at.Hour(), at.Minute(), 0, 0, loc)
		if due.After(t) && (len(c.Days) == 0 || slices.Contains(c.Days, due.Weekday())) {
			return due
		}
	}
	return t.Add(24 * time.Hour) // unreachable for a checked calendar
}
