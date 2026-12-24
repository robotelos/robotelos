//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// A round of a schedule acts for the person who set it up and reports to the conversation they set it up in
// (robotelos/robotelos#920). Once they left it or were removed, no round reads in their name or posts there.

// leftSources are two unrelated sources a round can read.
var leftSources = []struct {
	name, plan, capability, task string
	source                       func() *Source
}{
	{"price", briefPlan(), "shop.price.get", "Brief us on the camera price", func() *Source { return &Source{Answers: prices(900)} }},
	{"permit", briefItemPlan(), "catalog.item.get", "Brief us on the permit", func() *Source { return &Source{Answers: []string{`{"status":"in_review"}`}} }},
}

// groupWithBob is a group that alice owns and bob has joined, each with their own view of it.
func (w *world) groupWithBob() (alices, bobs *robotelos.Conversation) {
	w.t.Helper()
	alices, err := w.client.StartGroup(w.ctx, "Flat", "concierge")
	if err != nil {
		w.t.Fatal(err)
	}
	return alices, w.bobJoins(alices)
}

func (w *world) bobJoins(group *robotelos.Conversation) *robotelos.Conversation {
	w.t.Helper()
	if err := group.Invite(w.ctx, bob.ID, ""); err != nil {
		w.t.Fatal(err)
	}
	theirs, err := telephoneScenarioClient(w.t, w, bob, "text").Join(w.ctx, group.ID())
	if err != nil {
		w.t.Fatal(err)
	}
	return theirs
}

// roundNow makes the next round of a schedule due.
func (w *world) roundNow(id string) {
	w.exec(`UPDATE robotelos_standing_goals SET next_slot_at = now() - interval '1 second' WHERE standing_id = $1`, id)
}

func by(subject string) func(*engine.Standing) {
	return func(s *engine.Standing) { s.Origin = engine.Origin{Subject: subject} }
}

func (w *world) roundsDone(n int) {
	w.t.Helper()
	w.eventually("the rounds to be done", func() bool { return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == n })
	w.eventually("the runs to end", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status NOT IN ('COMPLETED', 'CANCELLED')`) == 0
	})
}

// LE1: while bob is in the group his round is made. After he left, or was removed, the next one asks no model, reads nothing and posts
// nothing, whether time or an event made it due, and the schedule rests. The one alice set up in the same group goes on.
func TestLE1_ARoundIsNotMadeForAPersonWhoLeft(t *testing.T) {
	for _, src := range leftSources {
		for _, gone := range []string{"leaves", "is removed"} {
			for _, start := range []string{"time", "event"} {
				t.Run(src.name+"/"+gone+"/"+start, func(t *testing.T) {
					source := src.source()
					w, _ := standingRig(t, src.plan, map[string]engine.Provider{src.capability: source})
					mine, theirs := w.groupWithBob()
					version := int64(0)
					due := func() { w.roundNow("std_bob") }
					if start == "event" {
						w.standOn("std_bob", mine.ID(), src.task, []string{"door/1"}, by(bob.ID))
						due = func() { version++; w.observe(event("door/1", version)) }
					} else {
						w.stand("std_bob", mine.ID(), 6*time.Hour, 9*24*time.Hour, func(s *engine.Standing) { by(bob.ID)(s); s.Text = src.task })
					}
					w.stand("std_alice", mine.ID(), 6*time.Hour, 9*24*time.Hour, func(s *engine.Standing) { by(alice.ID)(s); s.Text = src.task + ", too" })
					w.start(w.engine("engine-1", engine.Hooks{}))
					due()
					w.roundsDone(1)

					var err error
					if gone == "leaves" {
						err = theirs.Leave(w.ctx)
					} else {
						err = mine.Remove(w.ctx, bob.ID)
					}
					if err != nil {
						t.Fatal(err)
					}
					calls, reads, posts := w.model.Calls(), source.Reads(), w.saidTimes(nil, "")
					due()
					w.eventually("the schedule to rest", func() bool { return w.standingState("std_bob") == "PAUSED/left" })
					time.Sleep(300 * time.Millisecond) // a report would show now
					if w.model.Calls() != calls || source.Reads() != reads || w.saidTimes(nil, "") != posts {
						t.Errorf("after bob was gone: %d model calls, %d reads, %d messages more, want none",
							w.model.Calls()-calls, source.Reads()-reads, w.saidTimes(nil, "")-posts)
					}
					w.roundNow("std_alice")
					w.roundsDone(2)
					if got := w.standingState("std_alice"); got != "ACTIVE/" {
						t.Errorf("the schedule of alice is %s, want it to go on", got)
					}
					w.roundsInOrder("std_bob")
				})
			}
		}
	}
}

// LE2: a round that waits in the queue when its person leaves is not made either: who is there counts when the round begins, not when it
// fell due. A person who left before the engine came back is treated the same.
func TestLE2_ARoundThatWaitsWhenItsPersonLeavesIsNotMade(t *testing.T) {
	for _, src := range leftSources {
		t.Run(src.name, func(t *testing.T) {
			source := src.source()
			w, _ := standingRig(t, src.plan, map[string]engine.Provider{src.capability: source})
			group, theirs := w.groupWithBob()
			w.stand("std_bob", group.ID(), 6*time.Hour, 9*24*time.Hour, func(s *engine.Standing) { by(bob.ID)(s); s.Text = src.task })
			w.roundNow("std_bob")
			if made, err := w.engine("engine-1", engine.Hooks{}).SpawnDue(w.ctx); err != nil || !made {
				t.Fatalf("spawn: %v %v", made, err)
			}
			if err := theirs.Leave(w.ctx); err != nil {
				t.Fatal(err)
			}
			w.start(w.engine("engine-2", engine.Hooks{}))
			w.eventually("the schedule to rest", func() bool { return w.standingState("std_bob") == "PAUSED/left" })
			if w.model.Calls() != 0 || source.Reads() != 0 || w.saidTimes(nil, "") != 0 {
				t.Errorf("%d model calls, %d reads, %d messages, want none", w.model.Calls(), source.Reads(), w.saidTimes(nil, ""))
			}
		})
	}
}

// LE3: bob, who left, finds the schedule in a conversation of his own and cannot resume it from there, but may end it; back in the group he
// resumes it and its rounds are made again. Nobody else may.
func TestLE3_TheScheduleGoesOnOnceThePersonIsBack(t *testing.T) {
	for _, src := range leftSources {
		t.Run(src.name, func(t *testing.T) {
			source := src.source()
			w, _ := standingRig(t, src.plan, map[string]engine.Provider{src.capability: source})
			group, theirs := w.groupWithBob()
			w.stand("std_bob", group.ID(), 6*time.Hour, 9*24*time.Hour, func(s *engine.Standing) { by(bob.ID)(s); s.Text = src.task })
			own, err := telephoneScenarioClient(t, w, bob, "text").Start(w.ctx, "concierge", "Mine")
			if err != nil {
				t.Fatal(err)
			}
			if err := theirs.Leave(w.ctx); err != nil {
				t.Fatal(err)
			}
			w.start(w.engine("engine-1", engine.Hooks{}))
			w.roundNow("std_bob")
			w.eventually("the schedule to rest", func() bool { return w.standingState("std_bob") == "PAUSED/left" })

			s := w.schedules()
			resume := func(conv, subject, key string) error {
				_, err := s.Invoke(w.ctx, engine.Call{
					AccountID: alice.Account, ConversationID: conv, Subject: subject,
					Capability: capabilities.ScheduleResume, Input: []byte(`{"task":"Brief us"}`), IdempotencyKey: key,
				})
				return err
			}
			if err := resume(own.ID(), bob.ID, "k1"); !isRefused(err, engine.ErrStandingLeft) {
				t.Errorf("bob resumes it from outside: %v, want it refused because he left", err)
			}
			if err := resume(group.ID(), alice.ID, "k2"); !isRefused(err, engine.ErrStandingNotFound) {
				t.Errorf("alice resumes bob's: %v, want not found", err)
			}
			if got := w.standingState("std_bob"); got != "PAUSED/left" {
				t.Fatalf("the refused changes left it %s", got)
			}
			w.bobJoins(group)
			if err := resume(own.ID(), bob.ID, "k3"); err != nil {
				t.Fatalf("bob is back and resumes it: %v", err)
			}
			w.roundNow("std_bob")
			w.roundsDone(1)
			if source.Reads() != 1 {
				t.Errorf("%d reads, want the one of the round after he came back", source.Reads())
			}
		})
	}
}
