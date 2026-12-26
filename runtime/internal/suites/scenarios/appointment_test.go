//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/research"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// PA-J08 (robotelos/robotelos#787, ADR 0057), slice 3: the calendar and the appointment. The person brings back what a service answered
// and asks to enter it: the quote is kept in their words, calendar.busy reads only the busy times of that day, and the person is asked
// before appointment.record enters anything, with every overlap of the offered time said first. The appointment is entered only at the
// time the quote offers, never at one the planner wrote, and once, also when the engine goes down right after the calendar took it. Two
// unrelated sources: a dishwasher service offering a free time, and a heating service whose time collides with a busy one, which the
// person then turns down. Nothing is sent to anybody and nothing is booked with the service.

// playedCalendar is the owner's calendar: busy times, and the appointments it entered, once per key.
type playedCalendar struct {
	mu   sync.Mutex
	busy []research.BusyTime
	// around, when set, are busy times as minutes after the midnight of the day asked for, so a spec holds whatever day it runs.
	around [][2]int
	reads  int
	calls  int
	kept   map[string]research.AppointmentRequest
}

func (p *playedCalendar) Busy(_ context.Context, q research.BusyQuery) ([]research.BusyTime, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.reads++
	if q.Owner == "" {
		return nil, errors.New("no owner")
	}
	if len(p.around) > 0 {
		day, err := time.Parse(time.RFC3339, q.From)
		if err != nil {
			return nil, err
		}
		out := make([]research.BusyTime, 0, len(p.around))
		for _, m := range p.around {
			out = append(out, research.BusyTime{
				Start: day.Add(time.Duration(m[0]) * time.Minute).Format(time.RFC3339), End: day.Add(time.Duration(m[1]) * time.Minute).Format(time.RFC3339),
			})
		}
		return out, nil
	}
	return p.busy, nil
}

func (p *playedCalendar) Keep(_ context.Context, a research.AppointmentRequest) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	if p.kept == nil {
		p.kept = map[string]research.AppointmentRequest{}
	}
	p.kept[a.Key] = a
	return "apt-" + a.Key[len(a.Key)-6:], nil
}

func (p *playedCalendar) Kept(_ context.Context, _, key string) (string, bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.kept[key]; !ok {
		return "", false, nil
	}
	return "apt-" + key[len(key)-6:], true, nil
}

func (p *playedCalendar) entered() []research.AppointmentRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]research.AppointmentRequest, 0, len(p.kept))
	for _, a := range p.kept {
		out = append(out, a)
	}
	return out
}

// appointmentCase is one source: what the person brings back, the plan, the calendar, what the question says first and what they answer.
type appointmentCase struct {
	name, ask, statement, provider, price string
	busy                                  []research.BusyTime
	around                                [][2]int // the same busy times as minutes of the day, for the spec
	overlaps                              string   // what the question says before it asks
	yes                                   bool
}

func appointmentCases() []appointmentCase {
	return []appointmentCase{{
		name: "dishwasher", statement: "Enter the repair of the dishwasher", provider: "Kaltwasser", price: "89",
		ask:    "Kaltwasser hat geantwortet: Dienstag um 10:00, 89 EUR. Trag den Termin in meinen Kalender ein, wenn ich da frei bin.",
		busy:   []research.BusyTime{{Start: "2026-12-01T14:00:00+01:00", End: "2026-12-01T15:30:00+01:00"}},
		around: [][2]int{{14 * 60, 15*60 + 30}},
		yes:    true,
	}, {
		name: "boiler", statement: "Enter the repair of the boiler", provider: "Heizfix", price: "35",
		ask:      "Heizfix kann Dienstag um 10:00, Anfahrt 35 EUR. Trag das bitte ein.",
		busy:     []research.BusyTime{{Start: "2026-12-01T09:30:00+01:00", End: "2026-12-01T11:00:00+01:00"}},
		around:   [][2]int{{9*60 + 30, 11 * 60}},
		overlaps: "busy.busy overlaps Heizfix.",
	}}
}

// plan is the planner's answer: the quote from the person's words, the busy times and the appointment, where the planner wrote a time and
// a provider of its own that code drops: an appointment takes them only from the recorded quote.
func (ac appointmentCase) plan() string { return ac.planOn("2026-12-01") }

// planOn is the plan with the Tuesday the person means as day.
func (ac appointmentCase) planOn(day string) string {
	return `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"` + ac.statement + `"},"steps":[` +
		`{"key":"answer","capability":"quotes.record","input":{"provider":"` + ac.provider + `","offered_at":"` + day + `T10:00:00","price":` + ac.price + `,"currency":"EUR"},` +
		`"provenance":{"provider":{"source":"user","confidence":1,"quote":"` + ac.provider + `"},"offered_at":{"source":"user","confidence":1,"quote":"Dienstag um 10:00","day":{"weekday":"tuesday"}},` +
		`"price":{"source":"user","confidence":1,"quote":"` + ac.price + ` EUR"},"currency":{"source":"user","confidence":1,"quote":"EUR"}}},` +
		`{"key":"busy","capability":"calendar.busy","dependsOn":["answer"],"input":{}},` +
		`{"key":"keep","capability":"appointment.record","dependsOn":["busy"],"input":{"at":"` + day + `T14:00:00","with":"Kaltwasser und Partner"},` +
		`"provenance":{"at":{"source":"user","confidence":1,"quote":"Dienstag"},"with":{"source":"inferred","confidence":0.8,"quote":""}}}]}`
}

func appointmentWorld(t *testing.T, ac appointmentCase, cal *playedCalendar) *world {
	t.Helper()
	w := newWorld(t, ac.plan())
	w.catalog = familyCatalog(t)
	w.providers = appointmentProviders(t, cal)
	w.interp.On(ac.ask, InterpretWork).On("Ja", InterpretApprove).On("Nein", InterpretReject)
	clock := &testClock{}
	clock.set(answeredAt)
	w.zone, w.now, w.agent.Now = "Europe/Berlin", func() time.Time { return answeredAt }, clock.now
	return w
}

func appointmentProviders(t *testing.T, cal *playedCalendar) map[string]engine.Provider {
	t.Helper()
	quotes, err := capabilities.NewQuotes("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	berlin, _ := time.LoadLocation("Europe/Berlin")
	busy, err := research.NewBusy(cal, berlin)
	if err != nil {
		t.Fatal(err)
	}
	keep, err := research.NewAppointments(cal, berlin)
	if err != nil {
		t.Fatal(err)
	}
	return map[string]engine.Provider{
		capabilities.QuotesRecord: quotes, capabilities.CalendarBusy: busy, capabilities.AppointmentRecord: keep, "message.send": &Writer{},
	}
}

// The appointment is entered after the person's yes, at the time the quote offers and with who offered it, never at the time or with the
// name the planner wrote; every overlap with a busy time is said before the question. Entered once, after the engine went down right after
// the calendar took it.
func TestPAJ08_TheAppointmentIsEnteredAtTheOfferedTimeOnlyAfterTheYes(t *testing.T) {
	for _, ac := range appointmentCases() {
		t.Run(ac.name, func(t *testing.T) {
			cal := &playedCalendar{busy: ac.busy}
			w := appointmentWorld(t, ac, cal)
			crashed := make(chan struct{})
			first := w.start(w.engine("engine-1", engine.Hooks{AfterDispatch: func(string) error {
				cal.mu.Lock()
				entered := cal.calls
				cal.mu.Unlock()
				if entered == 1 {
					select {
					case <-crashed:
					default:
						close(crashed)
						return engine.ErrCrash // after the calendar entered it, before the engine recorded it
					}
				}
				return nil
			}}))
			c := w.converse()
			// The person named the day and the time in their words; the appointment waits for their yes.
			asked := c.say(ac.ask, "Shall I go ahead with this")
			question := asked[len(asked)-1]
			if ac.overlaps != "" && !strings.HasPrefix(question, ac.overlaps) {
				t.Errorf("the question %q does not say the overlap %q first", question, ac.overlaps)
			}
			if ac.overlaps == "" && strings.Contains(question, "overlaps") {
				t.Errorf("the question names an overlap there is not: %q", question)
			}
			var details map[string]any
			_ = json.Unmarshal([]byte(w.str(`SELECT payload::jsonb->>'details' FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`)), &details)
			if details["at"] != "2026-12-01T10:00:00" || details["with"] != ac.provider {
				t.Errorf("the person is asked about %v: the time and who of the quote", details)
			}
			if _, shown := details["quote_id"]; shown {
				t.Errorf("the person is shown the quote's id: %v", details)
			}
			if n := len(cal.entered()); n != 0 {
				t.Fatalf("%d appointments before the answer", n)
			}
			if !ac.yes {
				c.send("Nein")
				w.eventually("the run to be declined", func() bool {
					return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED'`) == 1
				})
				if n := len(cal.entered()); n != 0 {
					t.Errorf("%d appointments after a no", n)
				}
				return
			}
			c.send("Ja")
			select {
			case err := <-first:
				if !errors.Is(err, engine.ErrCrash) {
					t.Fatalf("the first engine stopped with %v, want the simulated crash", err)
				}
			case <-time.After(30 * time.Second):
				t.Fatal("the first engine did not stop at the appointment")
			}
			w.start(w.engine("engine-2", engine.Hooks{}))
			w.eventually("the run to complete", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
			})
			entered := cal.entered()
			if len(entered) != 1 || entered[0].Start != "2026-12-01T10:00:00+01:00" || entered[0].With != ac.provider || !strings.HasPrefix(entered[0].QuoteID, "quo_") {
				t.Errorf("entered %+v: once, at the offered time, with who offered it, for the recorded quote", entered)
			}
			if cal.calls != 1 {
				t.Errorf("the calendar was asked %d times to enter it; the next engine looks it up", cal.calls)
			}
			if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'message.send'`); n != 0 {
				t.Errorf("%d messages to others", n)
			}
		})
	}
}

// The specs bring the answer back, hear every overlap before the question, answer it, and read back what was entered.
func init() {
	for _, ac := range appointmentCases() {
		proactiveProfiles["proactive-appointment-"+ac.name] = profile{
			plan: func() string {
				// The next Tuesday in Berlin from when the spec runs, as the person means it.
				berlin, _ := time.LoadLocation("Europe/Berlin")
				day := time.Now().In(berlin).AddDate(0, 0, 1)
				for day.Weekday() != time.Tuesday {
					day = day.AddDate(0, 0, 1)
				}
				return ac.planOn(day.Format(time.DateOnly))
			},
			catalog: familyCatalog, zone: "Europe/Berlin",
			replies: map[string]string{"Ja": InterpretApprove, "Nein": InterpretReject},
			providers: func(w *world, _ *Source) map[string]engine.Provider {
				cal := &playedCalendar{around: ac.around}
				berlin, _ := time.LoadLocation("Europe/Berlin")
				w.outside = func() map[string]string {
					var kept []string
					for _, a := range cal.entered() {
						at, _ := time.Parse(time.RFC3339, a.Start)
						kept = append(kept, a.With+"|"+at.In(berlin).Format("Monday 15:04"))
					}
					return map[string]string{"appointment_entered": strings.Join(kept, " ")}
				}
				return appointmentProviders(w.t, cal)
			},
		}
	}
}
