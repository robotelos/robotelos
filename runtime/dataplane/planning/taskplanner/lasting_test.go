// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

func lastingDef(l *Lasting) CapabilityDef {
	return CapabilityDef{
		ID: "table.book", Version: "1", Description: "Books a table.", Kind: KindAction, Approval: AskUnattended,
		InputSchema: map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{
			"date": map[string]any{"type": "string", "format": "date"},
			"time": map[string]any{"type": "string", "format": "local-time"},
			"at":   map[string]any{"type": "string", "format": "local-date-time"},
			"note": map[string]any{"type": "string"},
		}},
		Outputs: []string{"status", "booking_id"},
		Outcome: &Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"confirmed"`)},
		Lasting: l,
	}
}

func cancelled() Outcome {
	return Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"cancelled"`)}
}

func TestALastingEffectIsDeclaredWellOrRefused(t *testing.T) {
	good := []*Lasting{
		{Key: "booking/{booking_id}", Until: []string{"date", "time"}, Undone: cancelled()},
		{Key: "booking/{booking_id}", Until: []string{"at"}, Undone: Outcome{Field: "gone", Op: "exists"}},
	}
	for _, l := range good {
		if _, err := NewRegistry(lastingDef(l)); err != nil {
			t.Errorf("%+v: %v", l, err)
		}
	}
	for _, c := range []struct {
		why string
		l   *Lasting
		def func(*CapabilityDef)
	}{
		{"a query", &Lasting{Key: "b/{booking_id}", Until: []string{"at"}, Undone: cancelled()}, func(d *CapabilityDef) { d.Kind = KindQuery }},
		{"no key", &Lasting{Until: []string{"at"}, Undone: cancelled()}, nil},
		{"a key without a part", &Lasting{Key: "booking", Until: []string{"at"}, Undone: cancelled()}, nil},
		{"a key that names no output", &Lasting{Key: "b/{nope}", Until: []string{"at"}, Undone: cancelled()}, nil},
		{"no time", &Lasting{Key: "b/{booking_id}", Undone: cancelled()}, nil},
		{"a time that is no time", &Lasting{Key: "b/{booking_id}", Until: []string{"note"}, Undone: cancelled()}, nil},
		{"a time of day without a day", &Lasting{Key: "b/{booking_id}", Until: []string{"time"}, Undone: cancelled()}, nil},
		{"the day and time the wrong way", &Lasting{Key: "b/{booking_id}", Until: []string{"time", "date"}, Undone: cancelled()}, nil},
		{"an unknown operator", &Lasting{Key: "b/{booking_id}", Until: []string{"at"}, Undone: Outcome{Field: "status", Op: "lt", Value: json.RawMessage(`1`)}}, nil},
		{"equals without a value", &Lasting{Key: "b/{booking_id}", Until: []string{"at"}, Undone: Outcome{Field: "status", Op: "equals"}}, nil},
		{"exists with a value", &Lasting{Key: "b/{booking_id}", Until: []string{"at"}, Undone: Outcome{Field: "status", Op: "exists", Value: json.RawMessage(`1`)}}, nil},
		{"no field", &Lasting{Key: "b/{booking_id}", Until: []string{"at"}, Undone: Outcome{Op: "exists"}}, nil},
		{"a key that is too long", &Lasting{Key: strings.Repeat("x", 200) + "{booking_id}", Until: []string{"at"}, Undone: cancelled()}, nil},
	} {
		d := lastingDef(c.l)
		if c.def != nil {
			c.def(&d)
		}
		if _, err := NewRegistry(d); err == nil {
			t.Errorf("%s was accepted", c.why)
		}
	}
}

func TestTheKeyOfAnEffectComesFromItsResult(t *testing.T) {
	l := Lasting{Key: "booking/{booking_id}/{status}"}
	for result, want := range map[string]string{
		`{"booking_id":"R-7","status":"confirmed"}`: "booking/R-7/confirmed",
		`{"booking_id":42,"status":"confirmed"}`:    "booking/42/confirmed",
	} {
		if got, ok := l.EffectKey(json.RawMessage(result)); !ok || got != want {
			t.Errorf("%s: %q %v, want %q", result, got, ok, want)
		}
	}
	for _, result := range []string{`{"status":"confirmed"}`, `{"booking_id":"","status":"x"}`, `{"booking_id":{"a":1},"status":"x"}`, `not json`, `{"booking_id":"` + strings.Repeat("r", 200) + `","status":"x"}`} {
		if got, ok := l.EffectKey(json.RawMessage(result)); ok {
			t.Errorf("%s: %q was made", result, got)
		}
	}
}

func TestTheTimeOfAnEffectComesFromItsTypedInputInTheZoneOfTheAccount(t *testing.T) {
	berlin, _ := time.LoadLocation("Europe/Berlin")
	two := Lasting{Until: []string{"date", "time"}}
	one := Lasting{Until: []string{"at"}}
	for _, c := range []struct {
		l     Lasting
		input string
		want  time.Time
	}{
		{two, `{"date":"2030-06-15","time":"19:00","party_size":2}`, time.Date(2030, 6, 15, 19, 0, 0, 0, berlin)},
		{one, `{"at":"2030-12-24T18:30"}`, time.Date(2030, 12, 24, 18, 30, 0, 0, berlin)},
		{one, `{"at":"2030-12-24T18:30:15"}`, time.Date(2030, 12, 24, 18, 30, 15, 0, berlin)},
	} {
		got, ok := c.l.EffectUntil(json.RawMessage(c.input), "Europe/Berlin")
		if !ok || !got.Equal(c.want) {
			t.Errorf("%s: %v %v, want %v", c.input, got, ok, c.want)
		}
	}
	for _, input := range []string{`{"date":"2030-06-15"}`, `{"date":"2030-06-15","time":"7pm"}`, `{"date":15,"time":"19:00"}`, `not json`} {
		if got, ok := two.EffectUntil(json.RawMessage(input), "Europe/Berlin"); ok {
			t.Errorf("%s: %v was derived", input, got)
		}
	}
	if _, ok := two.EffectUntil(json.RawMessage(`{"date":"2030-06-15","time":"19:00"}`), "Mars/Olympus"); ok {
		t.Error("a zone that does not exist gave a time")
	}
	if _, ok := (Lasting{}).EffectUntil(json.RawMessage(`{}`), "UTC"); ok {
		t.Error("no inputs gave a time")
	}
}

func TestAnObservedValueSaysWhetherTheEffectWasUndone(t *testing.T) {
	eq := Lasting{Undone: cancelled()}
	ex := Lasting{Undone: Outcome{Field: "cancelled_at", Op: "exists"}}
	for _, c := range []struct {
		l     Lasting
		value string
		want  bool
	}{
		{eq, `{"status":"cancelled"}`, true},
		{eq, `{"status":"confirmed"}`, false},
		{eq, `{"state":"cancelled"}`, false},
		{eq, `not json`, false},
		{ex, `{"cancelled_at":"2030-06-15T10:00:00Z"}`, true},
		{ex, `{"status":"cancelled"}`, false},
	} {
		if got := c.l.UndoneBy(json.RawMessage(c.value)); got != c.want {
			t.Errorf("%s: %v, want %v", c.value, got, c.want)
		}
	}
}

// A capability that makes a thing says once what the thing is identified by and when it takes place.
func TestALastingEffectIsReadFromTheThingItIsAbout(t *testing.T) {
	made := func(l Lasting, m Thing) CapabilityDef {
		d := lastingDef(&l)
		d.Outputs = append(d.Outputs, "other_id", "starts")
		d.Makes = &m
		return d
	}
	table := func(starts ...string) Thing { return Thing{Type: "table", ID: "booking_id", Starts: starts} }

	for _, c := range []struct {
		why   string
		d     CapabilityDef
		key   string
		until []string
	}{
		{"nothing is said twice", made(Lasting{Undone: cancelled()}, table("date", "time")), "table/{booking_id}", []string{"date", "time"}},
		{"the provider reports under a name of its own", made(Lasting{Key: "booking/{booking_id}", Undone: cancelled()}, table("at")), "booking/{booking_id}", []string{"at"}},
		{"both are said and agree", made(Lasting{Key: "booking/{booking_id}", Until: []string{"at"}, Undone: cancelled()}, table("at")), "booking/{booking_id}", []string{"at"}},
		{"the provider assigns the start", made(Lasting{Until: []string{"at"}, Undone: cancelled()}, table("starts")), "table/{booking_id}", []string{"at"}},
	} {
		given := *c.d.Lasting
		reg, err := NewRegistry(c.d)
		if err != nil {
			t.Errorf("%s: %v", c.why, err)
			continue
		}
		got, _ := reg.Lookup(c.d.ID)
		if got.Lasting.Key != c.key || !slices.Equal(got.Lasting.Until, c.until) {
			t.Errorf("%s: %q until %v, want %q until %v", c.why, got.Lasting.Key, got.Lasting.Until, c.key, c.until)
		}
		if listed := reg.List()[0].Lasting; listed.Key != c.key {
			t.Errorf("%s: the list has the key %q", c.why, listed.Key)
		}
		if c.d.Lasting.Key != given.Key || !slices.Equal(c.d.Lasting.Until, given.Until) {
			t.Errorf("%s: the declaration of the caller was changed", c.why)
		}
	}

	for _, c := range []struct {
		d    CapabilityDef
		want string
	}{
		{made(Lasting{Key: "booking/{other_id}", Undone: cancelled()}, table("at")), "booking_id"},
		{made(Lasting{Key: "booking/{booking_id}/{other_id}", Undone: cancelled()}, table("at")), "booking_id"},
		{made(Lasting{Until: []string{"date", "time"}, Undone: cancelled()}, table("at")), "starts"},
		{made(Lasting{Undone: cancelled()}, table("starts")), "time"}, // a time from the result does not say until when, so the declaration has to
		{made(Lasting{Undone: cancelled()}, table()), "time"},
	} {
		if _, err := NewRegistry(c.d); err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), c.d.ID) {
			t.Errorf("%+v of %+v: %v, want a refusal that names %s and %q", *c.d.Lasting, *c.d.Makes, err, c.d.ID, c.want)
		}
	}
}
