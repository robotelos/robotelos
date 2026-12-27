// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package research

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// Calendar is the owner's calendar (ADR 0057 decisions 7 and 8). Busy gives the times the owner is busy between two instants, and only
// the times: a source that knows titles or people keeps them. Keep enters an appointment under its key, once: asked again with the same
// key, it answers the same id and enters nothing more. Kept says whether one was entered under the key.
type Calendar interface {
	Busy(ctx context.Context, q BusyQuery) ([]BusyTime, error)
	Keep(ctx context.Context, a AppointmentRequest) (id string, err error)
	Kept(ctx context.Context, owner, key string) (id string, found bool, err error)
}

// BusyQuery asks for the busy times of an owner from From until To, both RFC 3339.
type BusyQuery struct {
	Owner string `json:"owner"`
	From  string `json:"from"`
	To    string `json:"to"`
}

// BusyTime is one time the owner is busy, from Start until End, both RFC 3339.
type BusyTime struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

// AppointmentRequest is what a calendar is asked to enter: who comes at what time, for which recorded quote, under the call's key.
type AppointmentRequest struct {
	Key     string `json:"key"`
	Owner   string `json:"owner"`
	QuoteID string `json:"quote_id"`
	With    string `json:"with"`
	Start   string `json:"start"`
}

// localDateTime is the form of an input of the format local-date-time.
const localDateTime = "2006-01-02T15:04:05"

// Busy is the provider of calendar.busy over any Calendar.
type Busy struct {
	calendar Calendar
	zone     *time.Location
}

var _ engine.Provider = (*Busy)(nil)

// NewBusy builds the provider. zone is the person's: the day read is a day there.
func NewBusy(c Calendar, zone *time.Location) (*Busy, error) {
	if c == nil || zone == nil {
		return nil, errors.New("research: calendar.busy needs a calendar and a time zone")
	}
	return &Busy{calendar: c, zone: zone}, nil
}

// Invoke implements engine.Provider. It reads the whole day of the time it is given, keeps of the answer only times that can be read, end
// after they start and touch that day, joins those that overlap or touch, and gives at most capabilities.MaxBusy of them in the order they
// start, in the person's zone.
func (p *Busy) Invoke(ctx context.Context, c engine.Call) (json.RawMessage, error) {
	var in struct {
		On string `json:"on"`
	}
	if err := read(capabilities.CalendarBusy, c, &in); err != nil {
		return nil, err
	}
	if c.Subject == "" {
		return nil, refuse(errors.New("research: only the person whose calendar it is reads it"))
	}
	on, err := time.ParseInLocation(localDateTime, in.On, p.zone)
	if err != nil {
		return nil, refuse(fmt.Errorf("research: the time of the day to read: %w", err))
	}
	from := time.Date(on.Year(), on.Month(), on.Day(), 0, 0, 0, 0, p.zone)
	to := from.AddDate(0, 0, 1)
	got, err := p.calendar.Busy(ctx, BusyQuery{Owner: c.Subject, From: from.Format(time.RFC3339), To: to.Format(time.RFC3339)})
	if err != nil {
		if errors.Is(err, ErrRejected) {
			return nil, refuse(err)
		}
		return nil, fmt.Errorf("research: read the calendar: %w", err)
	}
	type span struct{ start, end time.Time }
	var spans []span
	for _, b := range got {
		start, err1 := time.Parse(time.RFC3339, b.Start)
		end, err2 := time.Parse(time.RFC3339, b.End)
		if err1 != nil || err2 != nil || !end.After(start) || !start.Before(to) || !end.After(from) {
			continue
		}
		spans = append(spans, span{start, end})
	}
	sort.SliceStable(spans, func(i, j int) bool { return spans[i].start.Before(spans[j].start) })
	// Busy times that overlap or touch are one: the person is busy then, and how many things fill that time is not told.
	merged := spans[:0]
	for _, sp := range spans {
		if n := len(merged); n > 0 && !sp.start.After(merged[n-1].end) {
			if sp.end.After(merged[n-1].end) {
				merged[n-1].end = sp.end
			}
			continue
		}
		merged = append(merged, sp)
	}
	spans = merged
	busy := make([]map[string]string, 0, min(len(spans), capabilities.MaxBusy))
	for _, s := range spans[:min(len(spans), capabilities.MaxBusy)] {
		busy = append(busy, map[string]string{"start": s.start.In(p.zone).Format(time.RFC3339), "end": s.end.In(p.zone).Format(time.RFC3339)})
	}
	return encode(map[string]any{"busy": busy, "day": from.Format(time.DateOnly)})
}

// Lookup implements engine.Provider: a read has no effect.
func (p *Busy) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}

// Appointments is the provider of appointment.record over any Calendar.
type Appointments struct {
	calendar Calendar
	zone     *time.Location
}

var _ engine.Provider = (*Appointments)(nil)

// NewAppointments builds the provider. zone is the person's: the time of the appointment is written in it.
func NewAppointments(c Calendar, zone *time.Location) (*Appointments, error) {
	if c == nil || zone == nil {
		return nil, errors.New("research: appointment.record needs a calendar and a time zone")
	}
	return &Appointments{calendar: c, zone: zone}, nil
}

// Invoke implements engine.Provider. It enters the appointment at the time its input gives, once per call key. Which quote and time that
// is, code bound from a recorded quote (the inputs are taskplanner.PortType.Bound), and the person said yes before the call
// (CapabilityDef.Approval); a time the clocks skip in the person's zone is refused.
func (p *Appointments) Invoke(ctx context.Context, c engine.Call) (json.RawMessage, error) {
	var in struct {
		QuoteID string `json:"quote_id"`
		With    string `json:"with"`
		At      string `json:"at"`
	}
	if err := read(capabilities.AppointmentRecord, c, &in); err != nil {
		return nil, err
	}
	if c.Subject == "" {
		return nil, refuse(errors.New("research: only the person whose calendar it is enters an appointment"))
	}
	at, err := time.ParseInLocation(localDateTime, in.At, p.zone)
	if err != nil || at.Format(localDateTime) != in.At {
		return nil, refuse(fmt.Errorf("research: %s is no time in %s", in.At, p.zone))
	}
	with := clean(in.With, maxName)
	if with == "" {
		return nil, refuse(errors.New("research: an appointment names who comes"))
	}
	id, err := p.calendar.Keep(ctx, AppointmentRequest{Key: c.IdempotencyKey, Owner: c.Subject, QuoteID: in.QuoteID, With: with, Start: at.Format(time.RFC3339)})
	if err != nil {
		if errors.Is(err, ErrRejected) {
			return nil, refuse(err)
		}
		return nil, fmt.Errorf("research: enter the appointment: %w", err)
	}
	return appointmentResult(id, with, at)
}

// Lookup implements engine.Provider: the calendar says whether it entered an appointment under the call's key.
func (p *Appointments) Lookup(ctx context.Context, c engine.Call) (json.RawMessage, bool, error) {
	var in struct {
		With string `json:"with"`
		At   string `json:"at"`
	}
	if err := json.Unmarshal(c.Input, &in); err != nil {
		return nil, false, nil //nolint:nilerr // an input that cannot be read was never entered; the call refuses it
	}
	at, err := time.ParseInLocation(localDateTime, in.At, p.zone)
	if err != nil {
		return nil, false, nil //nolint:nilerr // as above
	}
	if c.Subject == "" {
		return nil, false, nil // nobody's calendar: the call refuses it
	}
	id, found, err := p.calendar.Kept(ctx, c.Subject, c.IdempotencyKey)
	if err != nil || !found {
		return nil, false, err
	}
	out, err := appointmentResult(id, clean(in.With, maxName), at)
	return out, err == nil, err
}

func appointmentResult(id, with string, at time.Time) (json.RawMessage, error) {
	if id = clean(id, 80); id == "" {
		return nil, fmt.Errorf("research: %w: the calendar entered an appointment without an id", ErrUnusable)
	}
	return encode(map[string]any{"status": "kept", "appointment_id": id, "with": with, "at": at.Format(time.RFC3339)})
}
