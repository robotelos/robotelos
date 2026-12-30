//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	robotelos "github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// Every goal reaches the owner's own conversation as a state event that a client can show (ADR 0064, robotelos/robotelos#594 slice 1,
// plan 3.79): one per goal under a random handle, appended when what a client sees changed, never where others read along.

type goalEvent struct {
	key, id string
	content protocol.GoalContent
}

// goalEvents are the latest goal events of the conversation.
func (w *world) goalEvents(conversation string) []goalEvent {
	w.t.Helper()
	var out []goalEvent
	err := w.conv.View(store.WithAccount(w.ctx, "acct_1"), conversation, func(r store.Reader) error {
		for _, se := range r.State() {
			if se.Event.Type != protocol.TypeGoal {
				continue
			}
			e := goalEvent{key: *se.Event.StateKey, id: se.Event.EventID}
			if err := json.Unmarshal(se.Event.Content, &e.content); err != nil {
				return fmt.Errorf("read a goal event: %w", err)
			}
			out = append(out, e)
		}
		return nil
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return out
}

// goalEvent waits until the conversation has one goal event in the state, and returns it.
func (w *world) goalEvent(conversation, state string) goalEvent {
	w.t.Helper()
	var found goalEvent
	w.eventually("a goal told as "+state, func() bool {
		for _, e := range w.goalEvents(conversation) {
			if e.content.State == state {
				found = e
				return true
			}
		}
		return false
	})
	return found
}

// appended counts every goal event of the conversation, the superseded ones too.
func (w *world) appended(conversation string) int {
	w.t.Helper()
	return w.count(`SELECT count(*) FROM robotelos_conversation_events WHERE conversation_id = $1 AND event_type = 'robotelos.goal'`, conversation)
}

// goalsTold waits until nothing is left to tell.
func (w *world) goalsTold() {
	w.t.Helper()
	w.eventually("every change to be told", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_goal_marks WHERE published < version`) == 0
	})
}

// EV1: a goal that waits for a yes and then runs through is told under one handle, with its question while it waits, and no internal id.
// Telling it again appends nothing.
func TestEV1_AGoalIsToldAsItGoesUnderOneHandle(t *testing.T) {
	w, _ := approvalWorld(t, RideAfterTable)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	if err := c.conv.Send(w.ctx, askRide); err != nil {
		t.Fatal(err)
	}
	conv := c.conv.ID()

	waiting := w.goalEvent(conv, "NEEDS_APPROVAL")
	if waiting.content.Kind != protocol.GoalKindWork || waiting.content.Name != "A table, then a taxi" || waiting.content.Done != 1 || waiting.content.Left != 1 {
		t.Errorf("told %+v", waiting.content)
	}
	if len(waiting.content.Questions) != 1 || !strings.HasPrefix(waiting.content.Questions[0], "ask_") || !strings.HasPrefix(waiting.key, "gl_") {
		t.Errorf("the handles: %q of %q", waiting.content.Questions, waiting.key)
	}
	raw, err := json.Marshal(waiting.content)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{w.str(`SELECT run_id FROM robotelos_engine_runs`), w.str(`SELECT goal_id FROM robotelos_engine_runs`), w.str(`SELECT wait_id FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`), "acct_1"} {
		if strings.Contains(string(raw)+waiting.key, id) {
			t.Errorf("the event shows %s: %s", id, raw)
		}
	}

	if err := w.decide("APPROVE", "evt_yes"); err != nil {
		t.Fatal(err)
	}
	done := w.goalEvent(conv, "ACHIEVED")
	if done.key != waiting.key || done.content.Revision <= waiting.content.Revision || done.content.Done != 2 || len(done.content.Questions) != 0 {
		t.Errorf("then %+v under %s, first under %s", done.content, done.key, waiting.key)
	}
	if n := len(w.goalEvents(conv)); n != 1 {
		t.Errorf("%d goals told, want one", n)
	}

	w.goalsTold()
	before := w.appended(conv)
	w.exec(`UPDATE robotelos_goal_marks SET published = 0`) // as after a crash between the append and the record of it
	w.goalsTold()
	w.exec(`UPDATE robotelos_goal_marks SET version = version + 1`) // a change that no client sees
	w.goalsTold()
	if after := w.appended(conv); after != before {
		t.Errorf("telling the same again appended %d events", after-before)
	}
}

// EV2: work that repeats is told as its own kind, with when it falls due.
func TestEV2_AScheduleIsToldWithItsNextRound(t *testing.T) {
	const says = "Tell me the status of the permit every two hours"
	w := setupWorld(t, []string{says}, standingAnswerOf(`{"task":"Tell me the status of the permit","everySeconds":7200}`))
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(says, "Set up:")
	e := w.goalEvent(c.conv.ID(), "REPEATS")
	if e.content.Kind != protocol.GoalKindStanding || e.content.Name != "Tell me the status of the permit" || e.content.Next == "" {
		t.Errorf("told %+v", e.content)
	}
}

// EV3: where another person reads along, no goal is told, and the goal is told in the person's own conversations only.
func TestEV3_NoGoalIsToldWhereOthersReadAlong(t *testing.T) {
	w, _ := approvalWorld(t, RideAfterTable)
	w.start(w.engine("engine-1", engine.Hooks{}))
	group, err := w.client.StartGroup(w.ctx, "Friends", "concierge")
	if err != nil {
		t.Fatal(err)
	}
	if err := group.Invite(w.ctx, bob.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := telephoneScenarioClient(t, w, bob, "text").Join(w.ctx, group.ID()); err != nil {
		t.Fatal(err)
	}
	g := &talk{w: w, conv: group}
	if err := group.Send(w.ctx, askRide, robotelos.Mention(groupAgent(t, g))); err != nil {
		t.Fatal(err)
	}
	w.eventually("the approval to be open", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 1
	})
	w.goalsTold()
	if n := w.appended(group.ID()); n != 0 {
		t.Errorf("%d goal events where others read along", n)
	}
}

// EV8: a group is a group also while the owner is alone in it: who is asked in later would read the goals.
func TestEV8_NoGoalIsToldIntoAGroupTheOwnerIsAloneIn(t *testing.T) {
	w, _ := approvalWorld(t, RideAfterTable)
	w.start(w.engine("engine-1", engine.Hooks{}))
	group, err := w.client.StartGroup(w.ctx, "Friends", "concierge")
	if err != nil {
		t.Fatal(err)
	}
	g := &talk{w: w, conv: group}
	if err := group.Send(w.ctx, askRide, robotelos.Mention(groupAgent(t, g))); err != nil {
		t.Fatal(err)
	}
	w.eventually("the approval to be open", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 1
	})
	w.goalsTold()
	if n := w.appended(group.ID()); n != 0 {
		t.Errorf("%d goal events in a group", n)
	}
}

// EV4: a request that asks for a missing value before it has a plan is told as waiting for an answer, and the run that takes the answer
// keeps the handle.
func TestEV4_TheAnswerToAQuestionKeepsTheHandle(t *testing.T) {
	w := inputWorld(t, AskForTime, ReserveAnswer)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say("Book a table for two", "Quick question")
	asked := w.goalEvent(c.conv.ID(), "NEEDS_ANSWER")
	if len(asked.content.Questions) != 1 {
		t.Errorf("told %+v", asked.content)
	}
	c.say("at 19:00", "Done:")
	done := w.goalEvent(c.conv.ID(), "ACHIEVED")
	if done.key != asked.key || len(w.goalEvents(c.conv.ID())) != 1 {
		t.Errorf("asked under %s, done under %s, %d goals", asked.key, done.key, len(w.goalEvents(c.conv.ID())))
	}
}

// EV5: completing one goal does not change what is told of another that waits for a yes (robotelos/robotelos#594 acceptance).
func TestEV5_CompletingOneGoalLeavesTheOtherWaiting(t *testing.T) {
	w, _ := approvalWorld(t, RideAfterTable)
	w.model = NewScriptedModel(RideAfterTable, strings.ReplaceAll(ReserveAnswer, "2030-06-15", "2030-07-01"))
	const second = "Book a table for two on 2030-07-01 at 19:00"
	w.interp.On(second, InterpretWork)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	if err := c.conv.Send(w.ctx, askRide); err != nil {
		t.Fatal(err)
	}
	waiting := w.goalEvent(c.conv.ID(), "NEEDS_APPROVAL")
	if err := c.conv.Send(w.ctx, second); err != nil {
		t.Fatal(err)
	}
	done := w.goalEvent(c.conv.ID(), "ACHIEVED")
	w.goalsTold()
	for _, e := range w.goalEvents(c.conv.ID()) {
		if e.key == waiting.key && (e.content.State != "NEEDS_APPROVAL" || e.id != waiting.id) {
			t.Errorf("the waiting goal changed: %+v", e.content)
		}
	}
	if done.key == waiting.key {
		t.Error("two goals under one handle")
	}
}

// EV6: a booking that the restaurant answers later is read again and again; the goal is not told anew with each reading, and where the
// owner's goals are told no other agent's and no ownerless one is.
func TestEV6_ReadingAgainAndAgainAppendsNoEvent(t *testing.T) {
	w, _, status := laterCancelWorld(t, standing("requested"), standing("cancelled"), standing("requested"), 3600)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	if err := c.conv.Send(w.ctx, "Book a table for two at 19:00"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the restaurant to be asked twice", func() bool { return status.calls.Load() >= 2 })
	w.goalsTold()
	before := w.appended(c.conv.ID())
	w.eventually("the restaurant to be asked three times more", func() bool { return status.calls.Load() >= 5 })
	w.goalsTold()
	if after := w.appended(c.conv.ID()); after != before || len(w.goalEvents(c.conv.ID())) != 1 {
		t.Errorf("%d events became %d with %d goals: %+v", before, after, len(w.goalEvents(c.conv.ID())), w.goalEvents(c.conv.ID()))
	}
}

// EV7: a goal that is not the owner's to show is not told: one that was told as open and is not listed anymore is told as gone.
func TestEV7_AGoalThatIsNotListedAnymoreIsTakenAway(t *testing.T) {
	w, _ := approvalWorld(t, RideAfterTable)
	w.model = NewScriptedModel(RideAfterTable, strings.ReplaceAll(ReserveAnswer, "2030-06-15", "2030-07-01"))
	const second = "Book a table for two on 2030-07-01 at 19:00"
	w.interp.On(second, InterpretWork)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	if err := c.conv.Send(w.ctx, askRide); err != nil {
		t.Fatal(err)
	}
	conv := c.conv.ID()
	waiting := w.goalEvent(conv, "NEEDS_APPROVAL")
	if err := c.conv.Send(w.ctx, second); err != nil {
		t.Fatal(err)
	}
	w.goalEvent(conv, "ACHIEVED")
	w.goalsTold()
	// The run that waits is made the work of another agent in the same conversation: it is not this owner's to show.
	run := w.str(`SELECT run_id FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`)
	owner := w.str(`SELECT owner_agent FROM robotelos_engine_runs WHERE run_id = $1`, run)
	w.exec(`UPDATE robotelos_engine_runs SET owner_agent = 'butler' WHERE run_id = $1`, run)
	w.exec(`UPDATE robotelos_goal_marks SET version = version + 1 WHERE agent_id = $1`, owner)
	gone := w.goalEvent(conv, protocol.GoalStateGone)
	if gone.key != waiting.key || len(gone.content.Questions) != 0 {
		t.Errorf("told %+v under %s, first under %s", gone.content, gone.key, waiting.key)
	}
	w.exec(`UPDATE robotelos_engine_runs SET owner_agent = $1 WHERE run_id = $2`, owner, run) // the oracle checks the owner at the end
}

// rollOver ends the segment's lifetime and sends a message, which makes the client go on in the successor, and returns that.
func (w *world) rollOver(c *talk, segment string) string {
	w.t.Helper()
	w.exec(`UPDATE robotelos_conversations SET segment_ends_at = now() - interval '1 second' WHERE conversation_id = $1`, segment)
	if err := c.conv.Send(w.ctx, "Thank you"); err != nil {
		w.t.Fatal(err)
	}
	var next string
	w.eventually("the successor to be linked", func() bool {
		next = w.str(`SELECT coalesce((SELECT event -> 'content' ->> 'successor' FROM robotelos_conversation_events
			WHERE conversation_id = $1 AND event_type = 'robotelos.conversation' AND event -> 'content' ->> 'successor' IS NOT NULL LIMIT 1), '')`, segment)
		return next != ""
	})
	return next
}

// EV9: when the conversation goes on in a new segment, the goals are told there under the same handles, also after a second time,
// without any change of the goals.
func TestEV9_TheGoalsAreToldInTheSegmentThatFollows(t *testing.T) {
	const says = "Tell me the status of the permit every two hours"
	w := setupWorld(t, []string{says}, standingAnswerOf(`{"task":"Tell me the status of the permit","everySeconds":7200}`))
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(says, "Set up:")
	segment := c.conv.ID()
	first := w.goalEvent(segment, "REPEATS")
	w.goalsTold()
	for range 2 {
		segment = w.rollOver(c, segment)
		next := w.goalEvent(segment, "REPEATS")
		if next.key != first.key || next.content.Name != first.content.Name {
			t.Errorf("told %+v under %s, first under %s", next.content, next.key, first.key)
		}
		w.goalsTold()
	}
}
