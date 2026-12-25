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
		if starts, ends := m.When(json.RawMessage(c.input), "Europe/Berlin"); !same(starts, c.starts) || !same(ends, c.ends) {
			t.Errorf("%s: %v to %v, want %v to %v", c.input, starts, ends, c.starts, c.ends)
		}
	}
	if starts, ends := (Thing{}).When(json.RawMessage(`{"at":"2030-06-15T18:00:00"}`), "UTC"); starts != nil || ends != nil {
		t.Errorf("a thing that declares no time has %v to %v", starts, ends)
	}
}

func TestAThingKeepsOnlyWhatIsDeclaredAndTheResultWins(t *testing.T) {
	m := Thing{Keeps: []string{"note", "room", "remark", "at"}}
	got := m.Kept(json.RawMessage(`{"note":"window","room":"1","at":null,"secret":"x"}`), json.RawMessage(`{"room":"2","other":"y"}`))
	if len(got) != 2 || string(got["note"]) != `"window"` || string(got["room"]) != `"2"` {
		t.Errorf("kept %s, want the note as asked and the room as given", got)
	}
}
