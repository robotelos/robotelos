//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

// A question that could not be told is told with the next turn (design-lost-question.md, L1b). The report that asks gives up, the run
// sleeps on its question, and the person's next message, whatever it says, gets the question from the agent's own turn; a turn that
// answers, stops, waits or goes on does not. The reply that asks it marks the question told and records the message; when that message
// is processed again, its reply asks again.

const (
	untoldRequest = "Book a table for two at 19:00"
	untoldAnswer  = "four people"
)

// untoldTalk is a conversation whose question could not be told: the narrator cannot write a plan.needs_input fact until it is healed.
func untoldTalk(t *testing.T) (*world, *talk) {
	t.Helper()
	w := plannerWorld(t, GuessedParty, ReserveAnswer)
	w.narr.FailFor(narrator.KindPlanNeedsInput)
	w.interp.On(untoldRequest, InterpretWork).On(untoldAnswer, InterpretValues("party_size", "4"))
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(untoldRequest, "On it")
	w.eventually("the question to be marked untold", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'INPUT' AND status = 'OPEN' AND untold_since IS NOT NULL`) == 1
	})
	return w, c
}

// carried counts the narrator requests for the turn with these words that carried the question.
func (w *world) carried(turn string) int {
	n := 0
	for _, r := range w.narr.Requests() {
		mine, asks := false, false
		for _, f := range r.Facts {
			mine = mine || (f.Kind == narrator.KindUserMessage && f.Data["text"] == turn)
			asks = asks || f.Kind == narrator.KindPlanNeedsInput
		}
		if mine && asks {
			n++
		}
	}
	return n
}

// untoldState is the question's marks: whether it is untold, and the message that told it.
func (w *world) untoldState() string {
	return w.str(`SELECT (untold_since IS NOT NULL)::text || ':' || coalesce(untold_trigger, '') FROM robotelos_engine_waits WHERE kind = 'INPUT' AND task_key <> ''
		   AND run_id = (SELECT run_id FROM robotelos_engine_operations WHERE op_key = 'r/ask/open' AND state = 'FAILED')`)
}

// lastTrigger is the message of the newest turn.
func (w *world) lastTrigger() string {
	return w.str(`SELECT trigger_event_id FROM robotelos_agent_turns WHERE kind = 'reply' ORDER BY created_at DESC, turn_id DESC LIMIT 1`)
}

// firstRunCompleted waits for the run that asked to complete after the answer.
func (w *world) firstRunCompleted() {
	w.t.Helper()
	run := w.str(`SELECT run_id FROM robotelos_engine_operations WHERE op_key = 'r/ask/open' AND state = 'FAILED'`)
	deadline := time.Now().Add(20 * time.Second)
	for w.str(`SELECT status FROM robotelos_engine_runs WHERE run_id = $1`, run) != "COMPLETED" {
		if time.Now().After(deadline) {
			w.t.Fatalf("the run that asked did not complete:\n%s", w.liveState())
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func TestAnUntoldQuestionIsToldWithTheNextMessage(t *testing.T) {
	for _, tc := range []struct{ name, say, interpretation string }{
		{"plain", "hello there", InterpretChat()},
		// A second request that gives every value (ReserveAnswer finds its values in these words): its run asks nothing of its own.
		{"work", "Book a table for two at 19:00 please, tonight", InterpretWork},
		{"silent", "hmm", InterpretSilent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, c := untoldTalk(t)
			w.interp.On(tc.say, tc.interpretation)
			w.narr.Heal(narrator.KindPlanNeedsInput)
			said := c.say(tc.say, "Quick question")
			// The reply is committed after the mark is cleared; wait for the turn itself, not only for a message.
			w.eventually("the turn to carry the question and mark it told", func() bool {
				return w.carried(tc.say) == 1 && strings.HasPrefix(w.untoldState(), "false:evt_")
			})
			if n := w.carried(tc.say); n != 1 {
				t.Errorf("the turn %q carried the question %d times: %q", tc.say, n, said)
			}
			if got, want := w.untoldState(), "false:"+w.lastTrigger(); got != want {
				t.Errorf("the question is %s after the reply asked it, want %s", got, want)
			}
			c.send(untoldAnswer)
			w.firstRunCompleted()
			if n, _ := w.rest.Counts(); n < 1 {
				t.Errorf("%d tables: the answer did not continue the run", n)
			}
		})
	}
}

func TestAnAnswerAStopOrAWaitDoesNotCarryTheUntoldQuestion(t *testing.T) {
	t.Run("answer", func(t *testing.T) {
		w, c := untoldTalk(t)
		w.narr.Heal(narrator.KindPlanNeedsInput)
		c.send(untoldAnswer)
		c.hear("Done:")
		if n := w.carried(untoldAnswer); n != 0 {
			t.Errorf("the answer carried the question %d times", n)
		}
		// The run completes with its ask report given up; the engine oracle checks at the end that no question is left marked untold.
		w.firstRunCompleted()
		if got := w.untoldState(); got != "false:" {
			t.Errorf("the answered question is %s, want it no longer marked untold", got)
		}
	})
	t.Run("cancel", func(t *testing.T) {
		const stop = "never mind"
		w, c := untoldTalk(t)
		w.interp.On(stop, InterpretCancel)
		w.narr.Heal(narrator.KindPlanNeedsInput)
		c.send(stop)
		c.hear("Stopped")
		if n := w.carried(stop); n != 0 {
			t.Errorf("the stop carried the question %d times", n)
		}
		w.eventually("the question to close", func() bool {
			return w.str(`SELECT status FROM robotelos_engine_waits WHERE kind = 'INPUT'`) == "CANCELLED"
		})
		if got := w.str(`SELECT (untold_since IS NOT NULL)::text FROM robotelos_engine_waits WHERE kind = 'INPUT'`); got != "false" {
			t.Errorf("the cancelled question is still marked untold (%s)", got)
		}
	})
	t.Run("suspend and resume", func(t *testing.T) {
		const hold, goOn = "wait a moment", "go on now"
		w, c := untoldTalk(t)
		w.interp.On(hold, InterpretSuspend).On(goOn, InterpretResume)
		w.narr.Heal(narrator.KindPlanNeedsInput)
		c.send(hold)
		c.hear("Paused")
		c.send(goOn)
		c.hear("Going on")
		if n := w.carried(hold) + w.carried(goOn); n != 0 {
			t.Errorf("the wish to wait or to go on carried the question %d times", n)
		}
		if got := w.untoldState(); got != "true:" {
			t.Errorf("the question is %s, want it still untold", got)
		}
	})
}

// The same message, processed again after its reply cleared the mark (a lost lease, a reply made again): the gate reopens, and the
// second clear is a no-op.
func TestAMessageProcessedAgainAsksTheQuestionAgain(t *testing.T) {
	const hello = "hello there"
	w, c := untoldTalk(t)
	w.interp.On(hello, InterpretChat())
	w.narr.Heal(narrator.KindPlanNeedsInput)
	c.say(hello, "Quick question")
	trigger := w.lastTrigger()
	if got := w.untoldState(); got != "false:"+trigger {
		t.Fatalf("the question is %s after the first reply", got)
	}

	conversation := w.str(`SELECT conversation_id FROM robotelos_engine_runs WHERE run_id = (SELECT run_id FROM robotelos_engine_operations WHERE op_key = 'r/ask/open')`)
	var history []protocol.Event
	if err := w.conv.View(store.AsSystem(w.ctx), conversation, func(r store.Reader) error {
		ev, ok := r.Event(trigger)
		if !ok {
			t.Fatalf("the message %s is not in the conversation", trigger)
		}
		history = r.Messages(ev.Seq)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	turn, err := w.agent.Reply(w.ctx, history)
	if err != nil || turn.Silent || len(turn.Parts) == 0 || !strings.Contains(*turn.Parts[0].Text, "Quick question") {
		t.Fatalf("the reply made again: %+v, %v; want it to ask the question", turn, err)
	}
	if n := w.carried(hello); n != 2 {
		t.Errorf("the question was carried %d times, want 2", n)
	}
	if got := w.untoldState(); got != "false:"+trigger {
		t.Errorf("the second clear changed the question: %s", got)
	}
}

// The turn that carries the question cannot be written: it is written without it, and the question stays untold.
func TestAReplyThatCannotCarryTheQuestionIsWrittenWithoutIt(t *testing.T) {
	const hello = "hello there"
	w, c := untoldTalk(t)
	w.interp.On(hello, InterpretChat())
	said := c.say(hello, "Hello!")
	if strings.Contains(strings.Join(said, " "), "could not answer") {
		t.Errorf("the turn failed: %q", said)
	}
	if w.carried(hello) == 0 {
		t.Error("the turn did not try to carry the question")
	}
	if got := w.untoldState(); got != "true:" {
		t.Errorf("the question is %s, want it still untold", got)
	}
}

// Nobody writes: the question lapses as before, and the person is told.
func TestAnUntoldQuestionThatIsNotAnsweredLapses(t *testing.T) {
	w, c := untoldTalk(t)
	if _, err := w.admin.ExecContext(w.ctx, `UPDATE robotelos_engine_waits SET expires_at = now() - interval '1 second' WHERE kind = 'INPUT' AND status = 'OPEN'`); err != nil {
		t.Fatal(err)
	}
	if _, err := w.admin.ExecContext(w.ctx, `UPDATE robotelos_engine_runs SET wake_at = now() WHERE status = 'RUNNING'`); err != nil {
		t.Fatal(err)
	}
	c.hear("did not get an answer in time")
	if got := w.str(`SELECT status || ':' || (untold_since IS NOT NULL)::text FROM robotelos_engine_waits WHERE kind = 'INPUT'`); got != "EXPIRED:false" {
		t.Errorf("the question is %s, want EXPIRED and no longer marked untold", got)
	}
}

// Two questions could not be told. A refused answer to one asks that one again, which tells it; the other stays untold, and the next
// plain turn carries it.
func TestAQuestionAskedAgainTellsOnlyThatQuestion(t *testing.T) {
	const request, tooMany, hello = "Book a table at 19:00 and a taxi", "ninety nine people", "hello there"
	w := plannerWorld(t, TwoOpen)
	w.narr.FailFor(narrator.KindPlanNeedsInput)
	w.interp.On(request, InterpretWork).On(tooMany, InterpretValues("party_size", "99")).On(hello, InterpretChat())
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(request, "On it")
	w.eventually("both questions to be marked untold", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'INPUT' AND status = 'OPEN' AND untold_since IS NOT NULL`) == 2
	})
	state := func(step string) string {
		return w.str(`SELECT (untold_since IS NOT NULL)::text || ':' || coalesce(untold_trigger, '') FROM robotelos_engine_waits WHERE kind = 'INPUT' AND status = 'OPEN' AND task_key = $1`, step)
	}

	w.narr.Heal(narrator.KindPlanNeedsInput)
	c.send(tooMany)
	w.eventually("the refused answer to be asked again", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'r/ask/again/%' AND state = 'SUCCEEDED'`) == 1
	})
	if got := state("reserve"); got != "false:" {
		t.Errorf("the question asked again is %s, want it told", got)
	}
	if got := state("taxi"); got != "true:" {
		t.Fatalf("the other question is %s, want it still untold", got)
	}

	// The answer turn and the report that asks again are still on their way: wait for the plain turn itself, not for a message.
	c.send(hello)
	w.eventually("the plain turn to carry the question", func() bool { return w.carried(hello) == 1 })
	w.eventually("the plain turn to mark it told", func() bool { return strings.HasPrefix(state("taxi"), "false:evt_") })
	if got, want := state("taxi"), "false:"+w.lastTrigger(); got != want {
		t.Errorf("the other question is %s after the plain turn asked it, want %s", got, want)
	}
}
