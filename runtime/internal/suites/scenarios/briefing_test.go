//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/dataplane/notify"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// PA-J01, the personal morning briefing (robotelos/robotelos#780): "Every weekday morning, prepare me for my day. Only tell me what
// matters or requires attention." A standing goal on a calendar makes one round each weekday at 07:00; the round reads the person's
// sources, and the report tells first where two times overlap (engine/spans.go): code compares the spans the capabilities' owners
// declared, the model does not. The same journey runs with two unrelated sets of sources.

// readDef is a read-only capability of the briefing's sources with no input.
func readDef(id, description string, outputs []string, spans map[string]taskplanner.Span, props map[string]any) taskplanner.CapabilityDef {
	if props == nil {
		props = map[string]any{}
	}
	return taskplanner.CapabilityDef{
		ID: id, Version: "1", Description: description, Kind: taskplanner.KindQuery, RetrySafe: true,
		InputSchema: map[string]any{"type": "object", "additionalProperties": false, "properties": props},
		Outputs:     outputs, Outcome: &taskplanner.Outcome{Field: outputs[0], Op: "exists"}, Spans: spans,
	}
}

// writeDef is a capability that would reach a third party. The briefing has it in its catalogue and must never use it.
func writeDef(id, description string) taskplanner.CapabilityDef {
	return taskplanner.CapabilityDef{
		ID: id, Version: "1", Description: description, Kind: taskplanner.KindAction, Approval: taskplanner.AskAlways,
		InputSchema: map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{}},
		Outputs:     []string{"status"}, Outcome: &taskplanner.Outcome{Field: "status", Op: "exists"},
	}
}

// timesCatalog is the sources of the journeys whose outputs take up time: a person's day, a carer's rounds, and a plant's machines.
func timesCatalog(t *testing.T) *taskplanner.Registry {
	t.Helper()
	// Fewer than taskplanner.SelectionThreshold, so that the planner is shown them all and the scripted plans need no selection.
	defs := []taskplanner.CapabilityDef{
		// Day one: an office worker's calendar, mail, parcel and the way to work.
		readDef("calendar.events.list", "Lists today's events of the person's calendar.", []string{"events"},
			map[string]taskplanner.Span{"events": {Start: "start", End: "end", Label: "title"}}, nil),
		readDef("mail.inbox.list", "Lists mail of the person's inbox; with needs_action only the mail that asks them to act.", []string{"messages"}, nil,
			map[string]any{"needs_action": map[string]any{"type": "boolean"}}),
		readDef("parcel.status.get", "Reads when the person's parcel is due to be delivered.", []string{"window", "carrier"},
			map[string]taskplanner.Span{"window": {Start: "from", End: "to", Label: "what"}}, nil),
		readDef("weather.forecast.get", "Reads today's weather.", []string{"forecast"}, nil, nil),
		readDef("route.get", "Reads the way to the first appointment with today's traffic.", []string{"journey"},
			map[string]taskplanner.Span{"journey": {Start: "depart", End: "arrive", Label: "what"}}, nil),
		// Day two: a carer's visits and the train between them.
		readDef("care.visits.list", "Lists today's home visits of the carer.", []string{"visits"},
			map[string]taskplanner.Span{"visits": {Start: "begin", End: "finish", Label: "client"}}, nil),
		readDef("train.connection.get", "Reads the train the carer takes between visits, with today's delays.", []string{"trip"},
			map[string]taskplanner.Span{"trip": {Start: "departs", End: "arrives", Label: "line"}}, nil),
		// A plant: what takes up each machine, by the machine.
		readDef("maintenance.windows.list", "Lists the planned maintenance of the plant's machines.", []string{"windows"},
			map[string]taskplanner.Span{"windows": {Start: "when.from", End: "when.to", Label: "job", Holder: "machine"}}, nil),
		readDef("production.orders.list", "Lists the production orders scheduled on the plant's machines.", []string{"orders"},
			map[string]taskplanner.Span{"orders": {Start: "begin", End: "finish", Label: "order", Holder: "machine"}}, nil),
		// Follow-ups that only read, and what would reach a third party.
		readDef("office.appointment.slots", "Lists free appointments of a practice; it books nothing.", []string{"slots"}, nil, nil),
		readDef("parcel.options.list", "Lists what can be done with a parcel; it changes nothing.", []string{"options"}, nil, nil),
		writeDef("office.appointment.move", "Asks a practice to move an appointment."),
		writeDef("parcel.redirect", "Asks the carrier to deliver a parcel elsewhere."),
	}
	reg, err := taskplanner.NewRegistry(defs...)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

// briefingRound is the plan of one round: every source is read at once, and the round is done when each was read.
func briefingRound(task string, steps ...[3]string) string {
	var crit, list []string
	for _, s := range steps { // capability, input, fact=output
		fact, output, _ := strings.Cut(s[2], "=")
		crit = append(crit, `{"key":"`+strings.ReplaceAll(fact, ".", "_")+`","fact":"`+fact+`","op":"exists"}`)
		list = append(list, `{"key":"`+strings.ReplaceAll(fact, ".", "_")+`","capability":"`+s[0]+`","input":`+s[1]+`,"dependsOn":[],"produces":{"`+fact+`":"`+output+`"}}`)
	}
	return `{"planFormat":"semantic-v1","intent":"GOAL","goal":{"statement":"` + task + `","successCriteria":[` + strings.Join(crit, ",") +
		`]},"steps":[` + strings.Join(list, ",") + `]}`
}

type briefingDay struct {
	name, request, task, round string
	providers                  func() map[string]engine.Provider
	overlaps                   []string // what the engine found, as the report says it: "A overlaps B."
}

func briefingDays() []briefingDay {
	return []briefingDay{
		{
			name: "office day", request: "Every weekday morning, prepare me for my day. Only tell me what matters.", task: "Prepare me for my day",
			round: briefingRound("Prepare me for my day",
				[3]string{"calendar.events.list", `{}`, "day.events=events"},
				[3]string{"mail.inbox.list", `{"needs_action":true}`, "day.mail=messages"},
				[3]string{"parcel.status.get", `{}`, "day.parcel=window"},
				[3]string{"weather.forecast.get", `{}`, "day.weather=forecast"},
				[3]string{"route.get", `{}`, "day.route=journey"}),
			providers: func() map[string]engine.Provider {
				return map[string]engine.Provider{
					"calendar.events.list": &Source{Answers: []string{`{"events":[
						{"title":"Team meeting","start":"2027-01-11T09:00:00+01:00","end":"2027-01-11T10:00:00+01:00"},
						{"title":"Dentist","start":"2027-01-11T09:30:00+01:00","end":"2027-01-11T10:15:00+01:00"},
						{"title":"Gym","start":"2027-01-11T17:00:00+01:00","end":"2027-01-11T18:30:00+01:00"}]}`}},
					"mail.inbox.list":      &Source{Answers: []string{`{"messages":[{"from":"Tax office","subject":"Reply needed by Friday"}]}`}},
					"parcel.status.get":    &Source{Answers: []string{`{"window":{"what":"Parcel","from":"2027-01-11T17:30:00+01:00","to":"2027-01-11T19:00:00+01:00"},"carrier":"Fast Parcels"}`}},
					"weather.forecast.get": &Source{Answers: []string{`{"forecast":{"summary":"Rain","start":"2027-01-11T00:00:00+01:00","end":"2027-01-12T00:00:00+01:00"}}`}},
					"route.get":            &Source{Answers: []string{`{"journey":{"what":"Way to work","depart":"2027-01-11T08:30:00+01:00","arrive":"2027-01-11T09:20:00+01:00"}}`}},
				}
			},
			overlaps: []string{"Way to work overlaps Team meeting.", "Team meeting overlaps Dentist.", "Gym overlaps Parcel."},
		},
		{
			name: "carer's rounds", request: "Each weekday at seven, tell me what needs my attention on my rounds.", task: "Tell me what needs my attention on my rounds",
			round: briefingRound("Tell me what needs my attention on my rounds",
				[3]string{"care.visits.list", `{}`, "rounds.visits=visits"},
				[3]string{"train.connection.get", `{}`, "rounds.trip=trip"}),
			providers: func() map[string]engine.Provider {
				return map[string]engine.Provider{
					"care.visits.list": &Source{Answers: []string{`{"visits":[
						{"client":"Mrs Berger","begin":"2027-01-11T08:00:00+01:00","finish":"2027-01-11T09:00:00+01:00"},
						{"client":"Mr Okafor","begin":"2027-01-11T10:00:00+01:00","finish":"2027-01-11T11:00:00+01:00"},
						{"client":"Mrs Lind","begin":"2027-01-11T13:00:00+01:00","finish":"2027-01-11T14:00:00+01:00"}]}`}},
					"train.connection.get": &Source{Answers: []string{`{"trip":{"line":"RB 12","departs":"2027-01-11T09:15:00+01:00","arrives":"2027-01-11T10:10:00+01:00"}}`}},
				}
			},
			overlaps: []string{"RB 12 overlaps Mr Okafor."},
		},
	}
}

// setUpAndLeave asks for the schedule, waits until the agent says it is set up, and leaves: the person is offline from then on. The
// notification of the answer is settled while they still read the conversation, so it is suppressed and only the briefings reach them.
func (w *world) setUpAndLeave(n *notify.Notifications, text string) (conversation string) {
	w.t.Helper()
	conv, err := w.client.Start(w.ctx, "concierge", "Briefings")
	if err != nil {
		w.t.Fatal(err)
	}
	if err := conv.Send(w.ctx, text); err != nil {
		w.t.Fatal(err)
	}
	for {
		m, err := conv.Next(w.ctx)
		if err != nil {
			w.t.Fatal(err)
		}
		if !m.Mine && strings.Contains(m.Text, "Set up:") {
			break
		}
	}
	w.notified(n, notify.StateSuppressed)
	id := conv.ID()
	_ = conv.Close(w.ctx)
	_ = w.client.Close()
	w.eventually("the conversation to have no listener", func() bool {
		l, err := w.engPres.Listeners(w.ctx, alice.Account, id)
		return err == nil && len(l) == 0
	})
	return id
}

// briefingWorld is the world of one day of the journey, with a notifier on the person's channel.
func briefingWorld(t *testing.T, d briefingDay, more ...string) (*world, *notify.Notifications, *FakeChannel) {
	t.Helper()
	plans := append([]string{standingAnswerOf(`{"task":"` + d.task + `","calendar":{"at":"07:00","days":[1,2,3,4,5]}}`), d.round}, more...)
	w := newWorld(t, plans...)
	w.catalog = timesCatalog(t)
	w.providers = d.providers()
	w.zone = "Europe/Berlin"
	w.interp.On(d.request, InterpretWork)
	w.destination("dst_wa", alice.Account, alice.ID, "whatsapp", true)
	ch := &FakeChannel{}
	n := w.notifier(ch)
	w.afterReport = n.Plan
	return w, n, ch
}

// dueNow makes the next round of every standing goal fall due now, with no jitter, as 07:00 does on a weekday.
func (w *world) dueNow() {
	w.t.Helper()
	w.exec(`UPDATE robotelos_standing_goals SET next_slot_at = now() - interval '1 second', jitter_seconds = 0`)
}

// PB1: at 07:00 the person is offline. The round reads every source, and the fact the briefing is made from lists each overlap that
// code found and no other. The briefing reaches the person once, by a notification that holds none of its text; their other device
// reads it whole. (Whether a live model leaves out what does not matter is judged by the specs against a deployed target: the scripted
// narrator here says only overlaps and the objective.)
func TestPB1_TheMorningBriefingTellsTheOverlapsAndReachesAnOfflinePersonOnce(t *testing.T) {
	for _, d := range briefingDays() {
		t.Run(d.name, func(t *testing.T) {
			w, n, ch := briefingWorld(t, d)
			w.start(w.engine("engine-1", engine.Hooks{}))
			conv := w.setUpAndLeave(n, d.request)
			w.dueNow()
			w.eventually("the round to be done", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == 1
			})
			w.eventually("the briefing to be reported", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED' AND request->'slot' IS NOT NULL`) == 1
			})
			w.eventually("the briefing to reach the person", func() bool {
				if _, err := n.Tick(w.ctx); err != nil {
					t.Fatal(err)
				}
				return w.count(`SELECT count(*) FROM robotelos_notifications WHERE state = $1`, notify.StateSent) == 1
			})
			if ch.Physical() != 1 {
				t.Errorf("delivered %d notifications, want the briefing once", ch.Physical())
			}
			for _, got := range ch.Seen() {
				if resultText.MatchString(got.Template) || strings.Contains(got.Template, "overlaps") {
					t.Errorf("the notification carries text of the briefing: %+v", got)
				}
			}
			said := w.said(w.attach(alice, conv))
			briefing := said[len(said)-1]
			t.Logf("briefing: %s", briefing)
			// What the engine found is in the fact the report is made from: code compared the times, and only these pairs overlap.
			if got, want := w.achievedOverlaps(), strings.Join(d.overlaps, " "); got != want {
				t.Errorf("the goal.achieved fact lists %q, want %q", got, want)
			}
			for _, o := range d.overlaps {
				if strings.Count(briefing, o) != 1 {
					t.Errorf("the briefing %q does not say %q once", briefing, o)
				}
			}
		})
	}
}

// callsOf is how often each source of the day was called, whatever the answer.
func callsOf(ps map[string]engine.Provider) map[string]int {
	out := map[string]int{}
	for id, p := range ps {
		if s, ok := p.(*Source); ok {
			out[id] = s.Calls()
		}
	}
	return out
}

// PB2: the 07:00 round is decided once, whatever happens to the engines. Two engines wake for it at once, the first dies inside the slot
// decision, and a third starts after the round. The person gets one briefing for the slot and every source is read once. While the
// schedule is paused no round is made, though its time comes, and none is made up for after the resume.
func TestPB2_OneBriefingPerSlotThroughADuplicateWakeACrashARestartAndAPause(t *testing.T) {
	for _, d := range briefingDays() {
		t.Run(d.name, func(t *testing.T) {
			w, n, ch := briefingWorld(t, d)
			// Two engines poll the same ledger, so both wake for the round; the first to decide it dies inside the decision.
			var crashed sync.Once
			var died atomic.Bool
			w.start(w.engine("engine-1", engine.Hooks{BeforeStandingCommit: func(string) error {
				err := error(nil)
				crashed.Do(func() { err = engine.ErrCrash; died.Store(true) })
				return err
			}}))
			w.start(w.engine("engine-2", engine.Hooks{BeforeStandingCommit: func(string) error {
				err := error(nil)
				crashed.Do(func() { err = engine.ErrCrash; died.Store(true) })
				return err
			}}))
			conv := w.setUpAndLeave(n, d.request)
			id := w.str(`SELECT standing_id FROM robotelos_standing_goals`)
			w.dueNow()
			w.eventually("the round to be done", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == 1
			})
			w.eventually("the briefing to reach the person", func() bool {
				if _, err := n.Tick(w.ctx); err != nil {
					t.Fatal(err)
				}
				return w.count(`SELECT count(*) FROM robotelos_notifications WHERE state = $1`, notify.StateSent) == 1
			})
			if !died.Load() {
				t.Fatal("no engine died inside the slot decision")
			}
			w.start(w.engine("engine-3", engine.Hooks{})) // the restart
			time.Sleep(time.Second)                       // a second round, or a second read, would show now
			if s := w.slots(id, "SPAWNED"); s != 1 {
				t.Errorf("%d slots made a round, want 1", s)
			}
			if s := w.count(`SELECT count(*) FROM robotelos_standing_slots WHERE standing_id = $1`, id); s != 1 {
				t.Errorf("%d slots decided, want the one that fell due", s)
			}
			if r := w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE request->'slot' IS NOT NULL`); r != 1 {
				t.Errorf("%d rounds, want 1", r)
			}
			for src, c := range callsOf(w.providers) {
				if c != 1 {
					t.Errorf("%s was called %d times, want once", src, c)
				}
			}

			// The person pauses the briefings, as the capability schedule.pause does it; the next weekday's 07:00 comes and goes.
			eng := pgtest.OpenDB(t, w.sch.Engine, 2)
			if st, err := engine.ChangeStanding(w.ctx, eng, engine.StandingChange{
				Account: alice.Account, Conversation: conv, Principal: alice.ID, Action: engine.StandingPause, Key: "pause-1",
			}); err != nil || st != "PAUSED" {
				t.Fatalf("pause: %q, %v", st, err)
			}
			w.dueNow()
			time.Sleep(time.Second)
			if r := w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE request->'slot' IS NOT NULL`); r != 1 {
				t.Errorf("%d rounds, want the first only: a paused schedule made one", r)
			}
			if _, err := engine.ChangeStanding(w.ctx, eng, engine.StandingChange{
				Account: alice.Account, Conversation: conv, Principal: alice.ID, Action: engine.StandingResume, Key: "resume-1",
			}); err != nil {
				t.Fatal(err)
			}
			time.Sleep(time.Second)
			if r := w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE request->'slot' IS NOT NULL`); r != 1 {
				t.Errorf("%d rounds, want the first only: the resume made up for the paused one", r)
			}
			if _, err := n.Tick(w.ctx); err != nil {
				t.Fatal(err)
			}
			if ch.Physical() != 1 {
				t.Errorf("delivered %d notifications, want the one briefing", ch.Physical())
			}
		})
	}
}

// counting is a capability that reaches a third party; the briefing's follow-ups must never call it.
type counting struct {
	mu    sync.Mutex
	calls int
}

func (c *counting) Invoke(context.Context, engine.Call) (json.RawMessage, error) {
	c.mu.Lock()
	c.calls++
	c.mu.Unlock()
	return json.RawMessage(`{"status":"done"}`), nil
}

func (c *counting) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}

func (c *counting) Calls() int { c.mu.Lock(); defer c.mu.Unlock(); return c.calls }

// PB3: after the briefing the person asks the agent to look for what they could do: another appointment, and what can be done with the
// parcel. That is a goal of its own, made of reads; it finishes, and neither the practice nor the carrier hears of it. When the planner
// proposes to ask the carrier anyway, nothing reaches the carrier: the person is asked first, and their no ends it.
func TestPB3_FollowUpsOfTheBriefingOnlyReadAndNeverContactAThirdPartyUnasked(t *testing.T) {
	const ask = "Find me another dentist appointment and tell me what I can do with the parcel"
	look := briefingRound("Find me another dentist appointment and tell me what I can do with the parcel",
		[3]string{"office.appointment.slots", `{}`, "dentist.slots=slots"},
		[3]string{"parcel.options.list", `{}`, "parcel.options=options"})
	redirect := `{"planFormat":"semantic-v1","intent":"GOAL","goal":{"statement":"Have the parcel delivered elsewhere",
	  "successCriteria":[{"key":"moved","fact":"parcel.moved","op":"exists"}]},
	  "steps":[{"key":"move","capability":"parcel.redirect","input":{},"dependsOn":[],"produces":{"parcel.moved":"status"}}]}`
	for _, c := range []struct {
		name, plan string
		approval   bool
	}{{"reads only", look, false}, {"a write proposed", redirect, true}} {
		t.Run(c.name, func(t *testing.T) {
			d := briefingDays()[0]
			w, n, _ := briefingWorld(t, d, c.plan)
			move, redirect := &counting{}, &counting{}
			w.providers["office.appointment.slots"] = &Source{Answers: []string{`{"slots":[{"at":"2027-01-12T08:00:00+01:00"}]}`}}
			w.providers["parcel.options.list"] = &Source{Answers: []string{`{"options":["neighbour","pick-up point","new day"]}`}}
			w.providers["office.appointment.move"], w.providers["parcel.redirect"] = move, redirect
			w.interp.On(ask, InterpretWork)
			w.start(w.engine("engine-1", engine.Hooks{}))
			conv := w.setUpAndLeave(n, d.request)
			w.dueNow()
			w.eventually("the briefing to be done", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == 1
			})
			w.exec(`UPDATE robotelos_standing_goals SET next_slot_at = now() + interval '1 day'`) // no second round meanwhile
			// The person reads the briefing on their phone and asks there.
			phone := w.attach(alice, conv)
			if err := phone.Send(w.ctx, ask); err != nil {
				t.Fatal(err)
			}
			if c.approval {
				w.eventually("the person to be asked first", func() bool {
					return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 1
				})
				if err := w.decideAs(alice.ID, "REJECT", "evt_no"); err != nil {
					t.Fatal(err)
				}
				w.eventually("the no to end the work", func() bool {
					return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 0
				})
			} else {
				w.eventually("the follow-up to be done", func() bool {
					return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == 2
				})
				if g := w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`); g != 2 {
					t.Errorf("%d goals achieved, want the briefing and the follow-up", g)
				}
				if s := w.count(`SELECT count(*) FROM robotelos_standing_goals`); s != 1 {
					t.Errorf("%d schedules, want the briefing's only: a follow-up is a goal of its own", s)
				}
			}
			time.Sleep(300 * time.Millisecond)
			if move.Calls() != 0 || redirect.Calls() != 0 {
				t.Errorf("the practice was asked %d times and the carrier %d times, want neither", move.Calls(), redirect.Calls())
			}
		})
	}
}

// The same journeys as specs of the evaluation SDK (testdata/specs/proactive/briefing-*.json), played end to end by TestProactiveSpecs:
// the person sets the briefing up in words, leaves, 07:00 comes, the channel tells them once, and the phone reads the briefing.
func init() {
	for id, d := range map[string]briefingDay{"proactive-briefing-office": briefingDays()[0], "proactive-briefing-carer": briefingDays()[1]} {
		setUp := standingAnswerOf(`{"task":"` + d.task + `","calendar":{"at":"07:00","days":[1,2,3,4,5]}}`)
		proactiveProfiles[id] = profile{
			plan:        func() string { return setUp },
			answers:     func() []string { return []string{d.round} },
			catalog:     timesCatalog,
			providers:   func(*world, *Source) map[string]engine.Provider { return d.providers() },
			notify:      true,
			dueWhenAway: true,
			zone:        "Europe/Berlin",
		}
	}
}

// achievedOverlaps is the overlaps of the goal.achieved facts the narrator was given, as the report says them.
func (w *world) achievedOverlaps() string {
	var out []string
	for _, r := range w.narr.Requests() {
		for _, f := range r.Facts {
			if f.Kind == narrator.KindGoalAchieved {
				if o := overlapWords(f.Data["overlaps"]); o != "" {
					out = append(out, o)
				}
			}
		}
	}
	return strings.Join(slices.Compact(out), " ")
}

// A third, unrelated domain, asked once and answered at once: maintenance of a plant's machines against its production orders. Only what
// takes up the same machine at once overlaps (Span.Holder).
func init() {
	plan := briefingRound("Check the maintenance plan against production",
		[3]string{"maintenance.windows.list", `{}`, "plant.maintenance=windows"},
		[3]string{"production.orders.list", `{}`, "plant.orders=orders"})
	proactiveProfiles["proactive-overlaps-plant"] = profile{
		plan: func() string { return plan }, catalog: timesCatalog,
		providers: func(*world, *Source) map[string]engine.Provider {
			return map[string]engine.Provider{
				"maintenance.windows.list": &Source{Answers: []string{`{"windows":[
					{"machine":"press-2","job":"Oil change","when":{"from":"2027-01-11T06:00:00+01:00","to":"2027-01-11T08:00:00+01:00"}},
					{"machine":"lathe-1","job":"Calibration","when":{"from":"2027-01-11T14:00:00+01:00","to":"2027-01-11T15:00:00+01:00"}}]}`}},
				"production.orders.list": &Source{Answers: []string{`{"orders":[
					{"machine":"press-2","order":"Order 17","begin":"2027-01-11T07:00:00+01:00","finish":"2027-01-11T11:00:00+01:00"},
					{"machine":"press-3","order":"Order 18","begin":"2027-01-11T06:00:00+01:00","finish":"2027-01-11T09:00:00+01:00"},
					{"machine":"lathe-1","order":"Order 19","begin":"2027-01-11T15:00:00+01:00","finish":"2027-01-11T17:00:00+01:00"}]}`}},
			}
		},
		zone: "Europe/Berlin",
	}
}
