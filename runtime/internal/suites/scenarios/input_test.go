//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"strings"
	"testing"

	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// talk is one conversation with the concierge, kept open over several turns.
type talk struct {
	w    *world
	conv *robotelos.Conversation
}

func (w *world) converse() *talk {
	w.t.Helper()
	conv, err := w.client.Start(w.ctx, "concierge", "Dinner")
	if err != nil {
		w.t.Fatal(err)
	}
	return &talk{w: w, conv: conv}
}

// say sends text and returns what the agent said up to and including the first message that
// contains until.
func (c *talk) say(text, until string) []string {
	c.w.t.Helper()
	if err := c.conv.Send(c.w.ctx, text); err != nil {
		c.w.t.Fatal(err)
	}
	var said []string
	for {
		m, err := c.conv.Next(c.w.ctx)
		if err != nil {
			c.w.t.Fatalf("waiting for %q after %v: %v", until, said, err)
		}
		if m.Mine {
			continue
		}
		said = append(said, m.Text)
		if strings.Contains(m.Text, until) {
			return said
		}
	}
}

// hear returns what the agent says next, up to and including the first message that contains until,
// without sending anything.
func (c *talk) hear(until string) []string {
	c.w.t.Helper()
	var said []string
	for {
		m, err := c.conv.Next(c.w.ctx)
		if err != nil {
			c.w.t.Fatalf("waiting for %q after %v: %v", until, said, err)
		}
		if m.Mine {
			continue
		}
		said = append(said, m.Text)
		if strings.Contains(m.Text, until) {
			return said
		}
	}
}

func inputWorld(t *testing.T, planner ...string) *world {
	t.Helper()
	w := plannerWorld(t, planner...)
	w.interp.On("Book a table for two", InterpretWork).On("at 19:00", InterpretAnswer).On("maybe", InterpretAnswer)
	return w
}

func (w *world) waits(status string) int {
	w.t.Helper()
	return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE status = $1`, status)
}

// A question that was asked is answered in the next message: the planner gets the request
// and the answer together, the plan is made and the table is booked.
func TestAnAnswerToAQuestionIsPlannedTogetherWithTheRequest(t *testing.T) {
	w := inputWorld(t, AskForTime, ReserveAnswer)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say("Book a table for two", "Quick question")
	w.eventually("the question to be open", func() bool { return w.waits("OPEN") == 1 })

	said := c.say("at 19:00", "Done:")
	if len(said) < 2 {
		t.Fatalf("the agent said %q", said)
	}
	w.eventually("the second run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 2
	})
	if n, _ := w.rest.Counts(); n != 1 {
		t.Errorf("%d reservations, want exactly 1", n)
	}
	if w.waits("RESOLVED") != 1 || w.waits("OPEN") != 0 {
		t.Errorf("the answered question is closed: resolved %d, open %d", w.waits("RESOLVED"), w.waits("OPEN"))
	}
	second := w.str(`SELECT o.input::text FROM robotelos_engine_operations o JOIN robotelos_engine_runs r USING (run_id)
		WHERE o.op_key = 'm1' AND r.request::text LIKE '%at 19:00%'`)
	if !strings.Contains(second, `Book a table for two\nat 19:00`) {
		t.Errorf("the planner must be given the request and the answer together:\n%s", second)
	}
	if got := w.interp.OpenInputs(); len(got) == 0 || len(got[len(got)-1]) == 0 {
		t.Errorf("the interpreter must be told that a question is open: %v", got)
	}
}

// A person who does not give the value is asked twice and then left alone: no third question,
// no goal, no effect.
func TestAQuestionIsAskedTwiceAndThenTheRunIsBlocked(t *testing.T) {
	w := inputWorld(t, AskForTime, AskForTime, AskForTime)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say("Book a table for two", "Quick question")
	w.eventually("the first question to be open", func() bool { return w.waits("OPEN") == 1 })
	c.say("maybe", "Quick question")
	w.eventually("the second question to be open", func() bool { return w.waits("OPEN") == 1 && w.waits("RESOLVED") == 1 })

	said := c.say("maybe", "cannot")
	if strings.Contains(said[len(said)-1], "Quick question") {
		t.Errorf("no third question: %q", said)
	}
	w.eventually("the third run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 3
	})
	if w.waits("OPEN") != 0 || w.waits("RESOLVED") != 2 {
		t.Errorf("open %d resolved %d: a blocked run leaves nothing open", w.waits("OPEN"), w.waits("RESOLVED"))
	}
	if n := w.count(`SELECT count(*) FROM robotelos_goals`); n != 0 {
		t.Errorf("%d goals", n)
	}
	if n, inv := w.rest.Counts(); n != 0 || inv != 0 {
		t.Errorf("the provider was called (%d, %d)", n, inv)
	}
	if w.factOf("plan.blocked") == nil {
		t.Error("the narrator was not told that the limit was reached")
	}
}

// Someone who changes the subject is not answering: the open question lapses and the new request
// is planned on its own.
func TestANewRequestInsteadOfAnAnswerClosesTheQuestion(t *testing.T) {
	w := inputWorld(t, AskForTime, ReserveAnswer)
	w.interp.On("Book a table for two at 19:00", InterpretWork)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say("Book a table for two", "Quick question")
	w.eventually("the question to be open", func() bool { return w.waits("OPEN") == 1 })

	c.say("Book a table for two at 19:00", "Done:")
	w.eventually("the new run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 2
	})
	if w.waits("CANCELLED") != 1 || w.waits("OPEN") != 0 {
		t.Errorf("cancelled %d open %d", w.waits("CANCELLED"), w.waits("OPEN"))
	}
	if n, _ := w.rest.Counts(); n != 1 {
		t.Errorf("%d reservations, want exactly 1", n)
	}
}

// A question that was not answered in time lapses: it is not offered to the interpreter, and a
// late "at 19:00" is not bound to a request nobody remembers.
func TestAQuestionThatLapsedIsNotOfferedToTheInterpreter(t *testing.T) {
	w := inputWorld(t, AskForTime, AskForTime)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say("Book a table for two", "Quick question")
	w.eventually("the question to be open", func() bool { return w.waits("OPEN") == 1 })
	if _, err := w.admin.Exec(`UPDATE robotelos_engine_waits SET expires_at = now() - interval '1 minute'`); err != nil {
		t.Fatal(err)
	}
	c.say("at 19:00", "Quick question")
	// The interpreter may be asked more than once about the late turn (an act the context does not allow is corrected once); in none of those
	// calls is the lapsed question offered.
	got := w.interp.OpenInputs()
	if len(got) < 2 {
		t.Fatalf("the late turn was not interpreted: %v", got)
	}
	for i, offered := range got[1:] {
		if len(offered) != 0 {
			t.Errorf("call %d after the question lapsed was offered %v", i+2, offered)
		}
	}
}

func (w *world) factOf(kind string) map[string]any {
	w.t.Helper()
	for _, r := range w.narr.Requests() {
		for _, f := range r.Facts {
			if f.Kind == kind {
				return f.Data
			}
		}
	}
	return nil
}

// send sends text and returns at once: for a turn to which the agent itself says nothing because the engine tells the person (a stop, a wait).
func (c *talk) send(text string) {
	c.w.t.Helper()
	if err := c.conv.Send(c.w.ctx, text); err != nil {
		c.w.t.Fatal(err)
	}
}
