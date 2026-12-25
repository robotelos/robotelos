// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"testing"
	"time"
)

func berlin(t *testing.T, s string) time.Time {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	v, err := time.ParseInLocation("2006-01-02 15:04", s, loc)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

var weekdays = []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday}

// A weekday calendar falls due at its local time on the next weekday, skipping the weekend, and never at the time it is asked from.
func TestACalendarFallsDueOnItsNextDay(t *testing.T) {
	c := Calendar{At: "07:00", Days: weekdays, Zone: "Europe/Berlin"}
	cases := []struct{ from, want string }{
		{"2026-12-21 06:59", "2026-12-21 07:00"}, // Monday before seven
		{"2026-12-21 07:00", "2026-12-22 07:00"}, // strictly after
		{"2026-12-25 08:00", "2026-12-28 07:00"}, // Friday after seven: Monday
		{"2026-12-26 12:00", "2026-12-28 07:00"}, // Saturday
	}
	for _, k := range cases {
		if got := c.after(berlin(t, k.from)); !got.Equal(berlin(t, k.want)) {
			t.Errorf("after %s: %s, want %s", k.from, got, k.want)
		}
	}
	if got := (Calendar{At: "23:30", Zone: "UTC"}).after(time.Date(2026, 1, 1, 23, 30, 0, 0, time.UTC)); !got.Equal(time.Date(2026, 1, 2, 23, 30, 0, 0, time.UTC)) {
		t.Errorf("every day: %s", got)
	}
}

// Across both changes of daylight saving time the slot stays at the local hour the person said.
func TestACalendarKeepsItsLocalHourAcrossDaylightSavingTime(t *testing.T) {
	c := Calendar{At: "07:00", Zone: "Europe/Berlin"}
	spring := c.after(berlin(t, "2027-03-27 08:00")) // the clocks go forward in the night to Sunday 28 March
	if want := berlin(t, "2027-03-28 07:00"); !spring.Equal(want) || spring.Sub(berlin(t, "2027-03-27 07:00")) != 23*time.Hour {
		t.Errorf("spring: %s, want %s, 23 hours after the day before", spring, want)
	}
	autumn := c.after(berlin(t, "2027-10-30 08:00")) // the clocks go back in the night to Sunday 31 October
	if want := berlin(t, "2027-10-31 07:00"); !autumn.Equal(want) || autumn.Sub(berlin(t, "2027-10-30 07:00")) != 25*time.Hour {
		t.Errorf("autumn: %s, want %s, 25 hours after the day before", autumn, want)
	}
	// A local time that the spring change skips falls due just after the skip, once.
	skipped := Calendar{At: "02:30", Zone: "Europe/Berlin"}.after(berlin(t, "2027-03-27 03:00"))
	if want := berlin(t, "2027-03-28 03:30"); !skipped.Equal(want) {
		t.Errorf("a skipped local time: %s, want %s", skipped, want)
	}
}

func TestACalendarIsChecked(t *testing.T) {
	good := Calendar{At: "07:00", Days: weekdays, Zone: "Europe/Berlin"}
	if err := good.check(); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]Calendar{
		"time":     {At: "7 o'clock", Zone: "UTC"},
		"hour":     {At: "25:00", Zone: "UTC"},
		"no zone":  {At: "07:00"},
		"zone":     {At: "07:00", Zone: "Mars/Olympus"},
		"day":      {At: "07:00", Zone: "UTC", Days: []time.Weekday{7}},
		"repeated": {At: "07:00", Zone: "UTC", Days: []time.Weekday{1, 1}},
	} {
		if c.check() == nil {
			t.Errorf("%s: a bad calendar passed", name)
		}
	}
}

// After an absence, "latest" keeps the true latest slot of the calendar and at most most-1 before it, numbered as if none was skipped.
func TestDueSlotsLatestByACalendar(t *testing.T) {
	c := Calendar{At: "07:00", Days: weekdays, Zone: "Europe/Berlin"}
	next := berlin(t, "2026-12-21 07:00")                                                                      // Monday
	got := dueSlotsLatestBy(next, 1, c.after, berlin(t, "2027-01-04 09:00"), berlin(t, "2027-06-01 00:00"), 2) // two weeks later, Monday
	if len(got) != 2 || got[1].N != 11 || !got[1].Due.Equal(berlin(t, "2027-01-04 07:00")) || !got[0].Due.Equal(berlin(t, "2027-01-01 07:00")) {
		t.Fatalf("got %+v, want slots 10 and 11 on Friday 1 and Monday 4 January", got)
	}
	if all := dueSlotsBy(next, 1, c.after, berlin(t, "2026-12-23 09:00"), berlin(t, "2027-06-01 00:00"), 64); len(all) != 3 {
		t.Errorf("Monday to Wednesday: %d slots, want 3", len(all))
	}
	if dueSlotsLatestBy(next, 1, c.after, berlin(t, "2026-12-21 06:00"), berlin(t, "2027-06-01 00:00"), 2) != nil {
		t.Error("a slot that is not due yet was listed")
	}
}
