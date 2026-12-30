// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package research

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

type playedCalendar struct {
	busy  []BusyTime
	asked []BusyQuery
	kept  map[string]AppointmentRequest
	fail  error
}

func (p *playedCalendar) Busy(_ context.Context, q BusyQuery) ([]BusyTime, error) {
	p.asked = append(p.asked, q)
	return p.busy, p.fail
}

func (p *playedCalendar) Keep(_ context.Context, a AppointmentRequest) (string, error) {
	if p.fail != nil {
		return "", p.fail
	}
	if p.kept == nil {
		p.kept = map[string]AppointmentRequest{}
	}
	p.kept[a.Key] = a
	return "apt-" + a.Key, nil
}

func (p *playedCalendar) Kept(_ context.Context, _, key string) (string, bool, error) {
	_, ok := p.kept[key]
	if !ok {
		return "", false, nil
	}
	return "apt-" + key, true, nil
}

// The whole day of the time given is read, in the person's zone; only times that can be read and touch that day are given, in order, and
// never what the source adds to them.
func TestTheBusyTimesOfTheDayAreReadInThePersonsZone(t *testing.T) {
	cal := &playedCalendar{busy: []BusyTime{
		{Start: "2027-01-12T14:00:00Z", End: "2027-01-12T15:00:00Z"},
		{Start: "2027-01-12T09:30:00+01:00", End: "2027-01-12T11:00:00+01:00"},
		{Start: "2027-01-12T10:00:00+01:00", End: "2027-01-12T10:30:00+01:00"}, // within the one before: one busy time
		{Start: "2027-01-12T11:00:00+01:00", End: "2027-01-12T11:15:00+01:00"}, // touches it: one busy time
		{Start: "2027-01-11T22:00:00+01:00", End: "2027-01-12T01:00:00+01:00"}, // over midnight: touches the day
		{Start: "2027-01-13T09:00:00+01:00", End: "2027-01-13T10:00:00+01:00"}, // another day
		{Start: "2027-01-11T08:00:00+01:00", End: "2027-01-11T09:00:00+01:00"}, // the day before
		{Start: "2027-01-12T12:00:00+01:00", End: "2027-01-12T12:00:00+01:00"}, // ends as it starts
		{Start: "noon", End: "2027-01-12T13:00:00+01:00"},
	}}
	p, err := NewBusy(cal, berlin)
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.Invoke(context.Background(), engine.Call{Capability: capabilities.CalendarBusy, Input: json.RawMessage(`{"on":"2027-01-12T10:00:00"}`), Principal: "p_1"})
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Busy []BusyTime `json:"busy"`
		Day  string     `json:"day"`
	}
	_ = json.Unmarshal(out, &got)
	want := []BusyTime{
		{Start: "2027-01-11T22:00:00+01:00", End: "2027-01-12T01:00:00+01:00"},
		{Start: "2027-01-12T09:30:00+01:00", End: "2027-01-12T11:15:00+01:00"},
		{Start: "2027-01-12T15:00:00+01:00", End: "2027-01-12T16:00:00+01:00"},
	}
	if got.Day != "2027-01-12" || !reflect.DeepEqual(got.Busy, want) {
		t.Errorf("busy = %+v on %s", got.Busy, got.Day)
	}
	if q := cal.asked[0]; q != (BusyQuery{Owner: "p_1", From: "2027-01-12T00:00:00+01:00", To: "2027-01-13T00:00:00+01:00"}) {
		t.Errorf("asked %+v", q)
	}
	if _, err := p.Invoke(context.Background(), engine.Call{Capability: capabilities.CalendarBusy, Input: json.RawMessage(`{"on":"2027-01-12T10:00:00"}`)}); !errors.Is(err, engine.ErrRefused) {
		t.Errorf("nobody's calendar: %v", err)
	}
	cal.fail = ErrRejected
	if _, err := p.Invoke(context.Background(), engine.Call{Capability: capabilities.CalendarBusy, Input: json.RawMessage(`{"on":"2027-01-12T10:00:00"}`), Principal: "p_1"}); !errors.Is(err, engine.ErrRefused) {
		t.Errorf("a rejected read: %v", err)
	}
}

// An appointment is entered once per call key at the time given in the person's zone; a lookup finds it after a crash, and a time the
// clocks skip is refused.
func TestAnAppointmentIsEnteredOnceAtTheTimeGiven(t *testing.T) {
	cal := &playedCalendar{}
	p, err := NewAppointments(cal, berlin)
	if err != nil {
		t.Fatal(err)
	}
	call := engine.Call{Capability: capabilities.AppointmentRecord, Input: json.RawMessage(`{"quote_id":"quo_1","with":" Kaltwasser ","at":"2027-07-13T10:00:00"}`), Principal: "p_1", IdempotencyKey: "k1"}
	if _, found, err := p.Lookup(context.Background(), call); found || err != nil {
		t.Errorf("before: %v, %v", found, err)
	}
	out, err := p.Invoke(context.Background(), call)
	if err != nil {
		t.Fatal(err)
	}
	again, found, err := p.Lookup(context.Background(), call)
	if err != nil || !found || string(again) != string(out) {
		t.Errorf("lookup = %s, %v, %v; want %s", again, found, err, out)
	}
	if _, found, err := p.Lookup(context.Background(), engine.Call{Capability: call.Capability, Input: call.Input, IdempotencyKey: "k1"}); found || err != nil {
		t.Errorf("a lookup for nobody's calendar: %v, %v", found, err)
	}
	var got map[string]any
	_ = json.Unmarshal(out, &got)
	if want := map[string]any{"status": "kept", "appointment_id": "apt-k1", "with": "Kaltwasser", "at": "2027-07-13T10:00:00+02:00"}; !reflect.DeepEqual(got, want) {
		t.Errorf("result %v", got)
	}
	if a := cal.kept["k1"]; a.Start != "2027-07-13T10:00:00+02:00" || a.QuoteID != "quo_1" || a.Owner != "p_1" {
		t.Errorf("entered %+v", a)
	}
	for name, c := range map[string]engine.Call{
		"a time the clocks skip": {Capability: capabilities.AppointmentRecord, Input: json.RawMessage(`{"quote_id":"quo_1","with":"Kaltwasser","at":"2027-03-28T02:30:00"}`), Principal: "p_1"},
		"nobody's calendar":      {Capability: capabilities.AppointmentRecord, Input: call.Input},
		"another capability":     {Capability: capabilities.CalendarBusy, Input: call.Input, Principal: "p_1"},
		"nobody comes":           {Capability: capabilities.AppointmentRecord, Input: json.RawMessage(`{"quote_id":"quo_1","with":"  ","at":"2027-07-13T10:00:00"}`), Principal: "p_1"},
	} {
		if _, err := p.Invoke(context.Background(), c); !errors.Is(err, engine.ErrRefused) {
			t.Errorf("%s: %v", name, err)
		}
	}
	cal.fail = errors.New("down")
	if _, err := p.Invoke(context.Background(), call); err == nil || errors.Is(err, engine.ErrRefused) {
		t.Errorf("a calendar that is down: %v, want an error that is tried again", err)
	}
}
