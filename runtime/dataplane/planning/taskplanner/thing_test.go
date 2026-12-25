// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"testing"
	"time"
)

func makingDef(m *Thing) CapabilityDef {
	d := lastingDef(nil)
	d.Outputs, d.OptionalOutputs, d.Internal = []string{"status", "booking_id", "room", "remark"}, []string{"remark"}, []string{"booking_id"}
	d.Makes = m
	return d
}

func TestAThingIsDeclaredWellOrRefused(t *testing.T) {
	for _, m := range []*Thing{
		{Type: "booking", ID: "booking_id"},
		{Type: "booking", ID: "booking_id", Starts: []string{"date", "time"}, Ends: []string{"at"}, Keeps: []string{"note", "room", "remark"}},
		{Type: "stay", ID: "booking_id", Starts: []string{"date"}, Ends: []string{"date"}},
		{Type: "visit", ID: "booking_id", Starts: []string{"room"}, Ends: []string{"remark"}}, // outputs, one that a result may leave out
	} {
		if _, err := NewRegistry(makingDef(m)); err != nil {
			t.Errorf("%+v: %v", m, err)
		}
	}
	for _, c := range []struct {
		why string
		m   Thing
		def func(*CapabilityDef)
	}{
		{"a query", Thing{Type: "booking", ID: "booking_id"}, func(d *CapabilityDef) { d.Kind = KindQuery }},
		{"no type", Thing{ID: "booking_id"}, nil},
		{"a type that is a phrase", Thing{Type: "Table booking", ID: "booking_id"}, nil},
		{"no identifier", Thing{Type: "booking"}, nil},
		{"an identifier that is no output", Thing{Type: "booking", ID: "reference"}, nil},
		{"an identifier that is only an input", Thing{Type: "booking", ID: "note"}, nil},
		{"an identifier that a result may leave out", Thing{Type: "booking", ID: "remark"}, nil},
		{"a time that is no time", Thing{Type: "booking", ID: "booking_id", Starts: []string{"note"}}, nil},
		{"a time of day without a day", Thing{Type: "booking", ID: "booking_id", Starts: []string{"time"}}, nil},
		{"a day of the result with a time of the request", Thing{Type: "booking", ID: "booking_id", Starts: []string{"room", "time"}}, nil},
		{"an end that is no time", Thing{Type: "booking", ID: "booking_id", Starts: []string{"at"}, Ends: []string{"time"}}, nil},
		{"an end without a start", Thing{Type: "booking", ID: "booking_id", Ends: []string{"at"}}, nil},
		{"a kept value that nothing has", Thing{Type: "booking", ID: "booking_id", Keeps: []string{"nope"}}, nil},
		{"a kept value that is internal", Thing{Type: "booking", ID: "booking_id", Keeps: []string{"booking_id"}}, nil},
		{"a kept value named twice", Thing{Type: "booking", ID: "booking_id", Keeps: []string{"note", "note"}}, nil},
		{"too many kept values", Thing{Type: "booking", ID: "booking_id", Keeps: []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"}}, nil},
	} {
		d := makingDef(&c.m)
		if c.def != nil {
			c.def(&d)
		}
		if _, err := NewRegistry(d); err == nil {
			t.Errorf("%s was accepted", c.why)
		}
	}
}

func TestTheIdentifierOfAThingIsAPlainValue(t *testing.T) {
	m := Thing{ID: "booking_id"}
	for result, want := range map[string]string{
		`{"booking_id":"R-7"}`: "R-7", `{"booking_id":42}`: "42", `{"booking_id":" R-7 "}`: " R-7 ", // compared exactly, never tidied
		`{"booking_id":""}`: "", `{"booking_id":null}`: "", `{"booking_id":{"id":"R-7"}}`: "", `{}`: "", `[]`: "", `nonsense`: "",
	} {
		if got, ok := m.Identifier(json.RawMessage(result)); got != want || ok != (want != "") {
			t.Errorf("%s: %q %v, want %q", result, got, ok, want)
		}
	}
}

func TestTheTimeOfAThingIsReadInTheZoneOfTheAccount(t *testing.T) {
	m := Thing{Starts: []string{"date", "time"}, Ends: []string{"at"}}
	at := func(s string) *time.Time {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return &v
	}
	same := func(a, b *time.Time) bool { return (a == nil) == (b == nil) && (a == nil || a.Equal(*b)) }
	for _, c := range []struct {
		input        string
		starts, ends *time.Time
	}{
		{`{"date":"2030-06-15","time":"19:00","at":"2030-06-15T21:30:00"}`, at("2030-06-15T17:00:00Z"), at("2030-06-15T19:30:00Z")},
		{`{"date":"2030-06-15","time":"19:00"}`, at("2030-06-15T17:00:00Z"), nil},
		{`{"date":"2030-06-15","time":"19:00","at":"2030-06-15T18:00:00"}`, at("2030-06-15T17:00:00Z"), nil}, // an end before the start is none
		{`{"date":"2030-06-15","at":"2030-06-15T18:00:00"}`, nil, nil},
		{`{}`, nil, nil},
	} {
		if starts, ends := m.When(json.RawMessage(c.input), json.RawMessage(`{}`), "Europe/Berlin"); !same(starts, c.starts) || !same(ends, c.ends) {
			t.Errorf("%s: %v to %v, want %v to %v", c.input, starts, ends, c.starts, c.ends)
		}
	}
	if starts, ends := (Thing{}).When(json.RawMessage(`{"at":"2030-06-15T18:00:00"}`), nil, "UTC"); starts != nil || ends != nil {
		t.Errorf("a thing that declares no time has %v to %v", starts, ends)
	}
}

// Whole days, and times that the provider assigns.
func TestAThingTakesWholeDaysAndTheTimesOfItsProvider(t *testing.T) {
	for _, c := range []struct {
		why           string
		m             Thing
		input, result string
		want          string // the start and the end in UTC, "-" for none
	}{
		{"a stay ends as the last day begins", Thing{Starts: []string{"in"}, Ends: []string{"out"}}, `{"in":"2030-06-15","out":"2030-06-17"}`, `{}`, "2030-06-14T22:00:00Z 2030-06-16T22:00:00Z"},
		{"one day named twice", Thing{Starts: []string{"in"}, Ends: []string{"out"}}, `{"in":"2030-06-15","out":"2030-06-15"}`, `{}`, "2030-06-14T22:00:00Z 2030-06-15T22:00:00Z"},
		{"one day", Thing{Starts: []string{"day"}}, `{"day":"2030-06-15"}`, `{}`, "2030-06-14T22:00:00Z 2030-06-15T22:00:00Z"},
		{"a day of 25 hours", Thing{Starts: []string{"day"}}, `{"day":"2030-10-27"}`, `{}`, "2030-10-26T22:00:00Z 2030-10-27T23:00:00Z"},
		{"a time until the end of its day", Thing{Starts: []string{"in"}, Ends: []string{"out"}}, `{"in":"2030-06-15T19:00","out":"2030-06-15"}`, `{}`, "2030-06-15T17:00:00Z 2030-06-15T22:00:00Z"},
		{"an end on an earlier day", Thing{Starts: []string{"in"}, Ends: []string{"out"}}, `{"in":"2030-06-15","out":"2030-06-13"}`, `{}`, "2030-06-14T22:00:00Z -"},
		{"times that the provider assigns", Thing{Starts: []string{"from"}, Ends: []string{"to"}}, `{}`, `{"from":"2030-06-15T08:00:00-04:00","to":"2030-06-15T16:00:00"}`, "2030-06-15T12:00:00Z 2030-06-15T14:00:00Z"},
		{"the result wins", Thing{Starts: []string{"at"}}, `{"at":"2030-06-15T18:00:00"}`, `{"at":"2030-06-15T18:30:00"}`, "2030-06-15T16:30:00Z -"},
		{"the request counts when the result has no time", Thing{Starts: []string{"at"}}, `{"at":"2030-06-15T18:00:00"}`, `{"at":"soon"}`, "2030-06-15T16:00:00Z -"},
		{"an end that the result leaves out", Thing{Starts: []string{"from"}, Ends: []string{"to"}}, `{}`, `{"from":"2030-06-15T08:00:00Z"}`, "2030-06-15T08:00:00Z -"},
		{"no readable time", Thing{Starts: []string{"from"}}, `{}`, `{"from":1907748000}`, "- -"},
	} {
		starts, ends := c.m.When(json.RawMessage(c.input), json.RawMessage(c.result), "Europe/Berlin")
		text := func(at *time.Time) string {
			if at == nil {
				return "-"
			}
			return at.UTC().Format(time.RFC3339)
		}
		if got := text(starts) + " " + text(ends); got != c.want {
			t.Errorf("%s: %s, want %s", c.why, got, c.want)
		}
	}
}

func TestAThingKeepsOnlyWhatIsDeclaredAndTheResultWins(t *testing.T) {
	m := Thing{Keeps: []string{"note", "room", "remark", "at"}}
	got := m.Kept(json.RawMessage(`{"note":"window","room":"1","at":null,"secret":"x"}`), json.RawMessage(`{"room":"2","other":"y"}`))
	if len(got) != 2 || string(got["note"]) != `"window"` || string(got["room"]) != `"2"` {
		t.Errorf("kept %s, want the note as asked and the room as given", got)
	}
}
