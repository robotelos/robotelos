//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/notify"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// A capability may declare that the person is told when the thing it made starts (taskplanner.Thing.Tells, robotelos/robotelos#943).
// The scenarios use two things that have nothing in common, so that what they show is the rule and not one capability: a note with a
// time the person gives, and a parcel whose time the provider assigns.

type tellingCase struct {
	name, capability, request, plan, answer, value string
}

func tellingCases() []tellingCase {
	return []tellingCase{
		{
			name: "note", capability: "note.remind", request: "Remind me to call Anna on the first of March 2031 at nine", value: "Call Anna",
			plan: `{"planFormat":"semantic-v1","intent":"GOAL","goal":{"statement":"Remind me to call Anna",
			  "successCriteria":[{"key":"set","fact":"note.set","op":"exists"}]},
			  "steps":[{"key":"remind","capability":"note.remind","input":{"text":"Call Anna","at":"2031-03-01T09:00:00"},"dependsOn":[],"produces":{"note.set":"status"}}]}`,
			answer: `{"status":"created","note_id":"N-1"}`,
		},
		{
			name: "parcel", capability: "parcel.hold", request: "Have my parcel held at the station", value: "the blue parcel",
			plan: `{"planFormat":"semantic-v1","intent":"GOAL","goal":{"statement":"Have the parcel held",
			  "successCriteria":[{"key":"held","fact":"parcel.held","op":"exists"}]},
			  "steps":[{"key":"hold","capability":"parcel.hold","input":{"parcel":"the blue parcel"},"dependsOn":[],"produces":{"parcel.held":"status"}}]}`,
			answer: `{"status":"held","hold_id":"H-7","ready_at":"2031-03-01T09:00:00Z"}`,
		},
	}
}

func tellingCatalog(t *testing.T) *taskplanner.Registry {
	t.Helper()
	defs := append(RestaurantRegistry().List(),
		taskplanner.CapabilityDef{
			ID: "note.remind", Version: "1", Description: "Keeps a note for the user for a local date and time.", Kind: taskplanner.KindAction, RetrySafe: true,
			Approval: taskplanner.AskNever,
			InputSchema: map[string]any{"type": "object", "additionalProperties": false, "required": []any{"text", "at"},
				"properties": map[string]any{
					"text": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 200.0},
					"at":   map[string]any{"type": "string", "format": "local-date-time"}}},
			Outputs: []string{"status", "note_id"}, Internal: []string{"note_id"}, Outcome: &taskplanner.Outcome{Field: "status", Op: "exists"},
			Makes: &taskplanner.Thing{Type: "note", ID: "note_id", Starts: []string{"at"}, Keeps: []string{"text"}, Tells: true},
		},
		taskplanner.CapabilityDef{
			ID: "parcel.hold", Version: "1", Description: "Has a parcel held at a station until it can be fetched.", Kind: taskplanner.KindAction, RetrySafe: true,
			Approval: taskplanner.AskNever,
			InputSchema: map[string]any{"type": "object", "additionalProperties": false, "required": []any{"parcel"},
				"properties": map[string]any{"parcel": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 64.0}}},
			Outputs: []string{"status", "hold_id", "ready_at"}, Internal: []string{"hold_id"}, Outcome: &taskplanner.Outcome{Field: "status", Op: "exists"},
			Makes: &taskplanner.Thing{Type: "parcel_hold", ID: "hold_id", Starts: []string{"ready_at"}, Keeps: []string{"parcel"}, Tells: true},
		})
	reg, err := taskplanner.NewRegistry(defs...)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

// tellingWorld is a world in which the case's capability works, with a channel that reaches the person when they are away.
func tellingWorld(t *testing.T, cases ...tellingCase) (*world, *notify.Notifications, *FakeChannel) {
	t.Helper()
	plans := make([]string, len(cases))
	for i, c := range cases {
		plans[i] = c.plan
	}
	w := newWorld(t, plans...)
	w.catalog = tellingCatalog(t)
	w.providers = map[string]engine.Provider{}
	for _, c := range cases {
		w.interp.On(c.request, InterpretWork)
		if _, ok := w.providers[c.capability]; !ok {
			w.providers[c.capability] = &Source{Answers: []string{c.answer}}
		}
	}
	w.destination("dst_wa", alice.Account, alice.ID, "whatsapp", true)
	ch := &FakeChannel{}
	n := w.notifier(ch)
	w.afterReport = n.Plan
	return w, n, ch
}

// tellings is how many tellings have the decision; an empty decision counts the open ones.
func (w *world) tellings(decision string) int {
	w.t.Helper()
	if decision == "" {
		return w.count(`SELECT count(*) FROM robotelos_tellings WHERE decision IS NULL`)
	}
	return w.count(`SELECT count(*) FROM robotelos_tellings WHERE decision = $1`, decision)
}

// toldWith is how many messages of the conversation hold the text.
func (w *world) toldWith(conversation, text string) int {
	w.t.Helper()
	return w.count(`SELECT count(*) FROM robotelos_conversation_events
		WHERE conversation_id = $1 AND event_type = 'robotelos.message' AND event::text LIKE '%' || $2 || '%'`, conversation, text)
}

// dueSince makes every open telling due, as long ago as given.
func (w *world) dueSince(ago time.Duration) {
	w.t.Helper()
	w.exec(`UPDATE robotelos_tellings SET due_at = now() - make_interval(secs => $1) WHERE decision IS NULL`, ago.Seconds())
}

// setAndLeave asks for the case's thing, waits until it is made and the person is away, and returns the conversation.
func (w *world) setAndLeave(n *notify.Notifications, c tellingCase) string {
	w.t.Helper()
	conv := w.leaveAfterAck(c.request)
	w.eventually("the thing to be made", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1 && w.tellings("") == 1
	})
	w.notified(n, notify.StateSent) // the result of the request itself
	return conv
}

// TL1: the thing is made, and nothing is told before its time. When the time has come the person is told once, in the conversation it
// was asked in, with what they recognise it by; the notifier reaches them once for it. Two engines work side by side.
func TestTL1_APersonIsToldOnceWhenTheThingTheyAskedForStarts(t *testing.T) {
	for _, c := range tellingCases() {
		t.Run(c.name, func(t *testing.T) {
			w, n, ch := tellingWorld(t, c)
			w.start(w.engine("engine-1", engine.Hooks{}))
			w.start(w.engine("engine-2", engine.Hooks{}))
			conv := w.setAndLeave(n, c)
			time.Sleep(500 * time.Millisecond)
			if got := w.toldWith(conv, "Due:"); got != 0 {
				t.Fatalf("told %d times before the time had come", got)
			}
			w.dueSince(time.Second)
			w.eventually("the person to be told", func() bool { return w.toldWith(conv, "Due: "+c.value) == 1 })
			w.eventually("the telling to reach the person", func() bool {
				if _, err := n.Tick(w.ctx); err != nil {
					t.Fatal(err)
				}
				return ch.Physical() == 2
			})
			time.Sleep(700 * time.Millisecond) // a second message would show now
			if got := w.toldWith(conv, "Due:"); got != 1 {
				t.Errorf("told %d times, want once", got)
			}
			if _, err := n.Tick(w.ctx); err != nil {
				t.Fatal(err)
			}
			if ch.Physical() != 2 {
				t.Errorf("delivered %d notifications, want one for the result and one for the telling", ch.Physical())
			}
			if n := w.count(`SELECT count(*) FROM robotelos_notifications x JOIN robotelos_engine_operations o
				ON o.input::jsonb ->> 'event_id' = x.event_id WHERE o.op_key = 'r/plan/notice'`); n != 1 {
				t.Errorf("%d notification intents for the telling, want 1", n)
			}
			if told, open := w.tellings("TOLD"), w.tellings(""); told != 1 || open != 0 {
				t.Errorf("%d told and %d open, want 1 and 0", told, open)
			}
			if n := w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE request::jsonb -> 'notice' -> 'telling' IS NOT NULL AND status = 'COMPLETED'`); n != 1 {
				t.Errorf("%d runs told it, want 1", n)
			}
			for _, got := range ch.Seen() {
				if strings.Contains(got.Template, c.value) {
					t.Errorf("the notification carries what the person wrote: %+v", got)
				}
			}
		})
	}
}

// TL2: the engine dies inside the decision about a telling, after the run was made and before the commit. Nothing of it is kept, and
// the next engine tells the person exactly once.
func TestTL2_ACrashInsideTheDecisionKeepsNothingAndTheNextEngineTellsOnce(t *testing.T) {
	c := tellingCases()[0]
	w, n, _ := tellingWorld(t, c)
	w.noThings = true // a telling does not need things to be kept
	var crashed sync.Once
	died := w.start(w.engine("engine-1", engine.Hooks{BeforeTellingCommit: func(string) error {
		err := error(nil)
		crashed.Do(func() { err = engine.ErrCrash })
		return err
	}}))
	conv := w.setAndLeave(n, c)
	w.dueSince(time.Second)
	if err := <-died; !errors.Is(err, engine.ErrCrash) {
		t.Fatalf("the first engine ended with %v, want the crash", err)
	}
	if open, runs := w.tellings(""), w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE request::jsonb -> 'notice' IS NOT NULL`); open != 1 || runs != 0 {
		t.Fatalf("%d tellings open and %d runs kept from the crashed decision, want 1 and 0", open, runs)
	}
	w.start(w.engine("engine-2", engine.Hooks{}))
	w.eventually("the person to be told", func() bool { return w.toldWith(conv, "Due: "+c.value) == 1 })
	time.Sleep(700 * time.Millisecond)
	if got := w.toldWith(conv, "Due:"); got != 1 {
		t.Errorf("told %d times, want once", got)
	}
}

// TL3: two people of one account each ask for a note. When both are due, each is told their own in their own conversation, and neither
// conversation holds the other's.
func TestTL3_TwoPeopleOfOneAccountAreEachToldOnlyTheirOwn(t *testing.T) {
	mine := tellingCases()[0]
	theirs := mine
	theirs.request, theirs.value = "Remind me to water the plants on the first of March 2031 at nine", "Water the plants"
	theirs.plan = strings.NewReplacer("Call Anna", "Water the plants", "call Anna", "water the plants").Replace(mine.plan)
	w, _, _ := tellingWorld(t, mine, theirs)
	w.providers[mine.capability] = &Source{Answers: []string{mine.answer, `{"status":"created","note_id":"N-2"}`}}
	w.start(w.engine("engine-1", engine.Hooks{}))

	convA, err := w.client.Start(w.ctx, "concierge", "Notes")
	if err != nil {
		t.Fatal(err)
	}
	if err := convA.Send(w.ctx, mine.request); err != nil {
		t.Fatal(err)
	}
	w.eventually("the first note to be made", func() bool { return w.tellings("") == 1 })
	convB, err := telephoneScenarioClient(t, w, bob, "text").Start(w.ctx, "concierge", "Notes")
	if err != nil {
		t.Fatal(err)
	}
	if err := convB.Send(w.ctx, theirs.request); err != nil {
		t.Fatal(err)
	}
	w.eventually("the second note to be made", func() bool { return w.tellings("") == 2 })
	if n := w.count(`SELECT count(DISTINCT owner_id) FROM robotelos_tellings`); n != 2 {
		t.Fatalf("the tellings belong to %d people, want 2", n)
	}
	w.dueSince(time.Second)
	w.eventually("both to be told", func() bool {
		return w.toldWith(convA.ID(), "Due: "+mine.value) == 1 && w.toldWith(convB.ID(), "Due: "+theirs.value) == 1
	})
	time.Sleep(500 * time.Millisecond)
	if a, b := w.toldWith(convA.ID(), theirs.value), w.toldWith(convB.ID(), mine.value); a != 0 || b != 0 {
		t.Errorf("a conversation holds the other person's note: %d in the first, %d in the second", a, b)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_tellings g JOIN robotelos_engine_runs r ON r.run_id = g.notice_run_id
		WHERE r.request::jsonb -> 'origin' ->> 'Subject' = g.owner_id AND r.conversation_id IN ($1, $2)`, convA.ID(), convB.ID()); n != 2 {
		t.Errorf("%d tellings were told for their owner in their conversation, want 2", n)
	}
}

// TL4: nothing could act when the time came, and it is found later than the window allows. The person is told all the same, once, and
// is told that it is late.
func TestTL4_ATellingFoundLateIsToldOnceAndSaysSo(t *testing.T) {
	c := tellingCases()[0]
	w, n, _ := tellingWorld(t, c)
	ctx, stop := context.WithCancel(w.ctx)
	stopped := make(chan error, 1)
	go func() { stopped <- w.engine("engine-1", engine.Hooks{}).Run(ctx) }()
	conv := w.setAndLeave(n, c)
	stop()
	<-stopped
	w.dueSince(3 * time.Hour)
	w.exec(`UPDATE robotelos_tellings SET created_at = now() - interval '4 hours'`) // it was made before its time, long ago
	w.start(w.engine("engine-2", engine.Hooks{}))
	w.eventually("the person to be told", func() bool { return w.toldWith(conv, "Due: "+c.value) == 1 })
	time.Sleep(700 * time.Millisecond)
	if got, late := w.toldWith(conv, "Due:"), w.toldWith(conv, "this comes late"); got != 1 || late != 1 {
		t.Errorf("told %d times, %d of them as late, want 1 and 1", got, late)
	}
	if n := w.tellings("TOLD_LATE"); n != 1 {
		t.Errorf("%d tellings are recorded as told late, want 1", n)
	}
	fact := w.str(`SELECT input::text FROM robotelos_engine_operations WHERE op_key = 'r/plan/notice'`)
	if !strings.Contains(fact, `"late":true`) || !strings.Contains(fact, `"at":"2031-03-01 09:00"`) {
		t.Errorf("the fact %s does not say that it is late and when it was due", fact)
	}
}
