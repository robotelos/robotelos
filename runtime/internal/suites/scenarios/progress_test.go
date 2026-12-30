//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/transport"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// Progress scenarios (docs/architecture/protocol-slice-multimodal.md, part A): a client that
// listens sees what a longer run is doing, as live lines written once; a client that does
// not listen costs nothing; and a status line can never stop the work.

const tripTurn = "Book a table for two at 19:00 and a taxi at 18:30"

// trip is a world whose model plans a table and a taxi.
func trip(t *testing.T) *world {
	w := newWorld(t, TripProposal)
	w.interp.On(tripTurn, InterpretWork)
	return w
}

type liveLines struct {
	mu     sync.Mutex
	frames []protocol.EphemeralFrame
}

func (l *liveLines) add(f protocol.EphemeralFrame) {
	l.mu.Lock()
	l.frames = append(l.frames, f)
	l.mu.Unlock()
}

func (l *liveLines) keys() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []string
	for _, f := range l.frames {
		out = append(out, f.Key[strings.LastIndex(f.Key, "/")+1:])
	}
	return out
}

func (l *liveLines) texts() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []string
	for _, f := range l.frames {
		p, _ := f.Progress()
		out = append(out, p.Text)
	}
	return out
}

// listen asks as a person who listens: it returns what the agent said (committed) and the
// live lines that arrived.
func (w *world) listen(text, until string) ([]string, *liveLines) {
	w.t.Helper()
	conv, err := w.client.Start(w.ctx, "concierge", "Trip")
	if err != nil {
		w.t.Fatal(err)
	}
	lines := &liveLines{}
	go func() {
		for f := range conv.Ephemeral() {
			lines.add(f)
		}
	}()
	// The server must know this client as a listener before the run starts.
	w.eventually("the listener to be recorded", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_presence WHERE ephemeral`) >= 1
	})
	if err := conv.Send(w.ctx, text); err != nil {
		w.t.Fatal(err)
	}
	var said []string
	for {
		m, err := conv.Next(w.ctx)
		if err != nil {
			w.t.Fatalf("waiting for %q after %v: %v", until, said, err)
		}
		if m.Mine {
			continue
		}
		said = append(said, m.Text)
		if strings.Contains(m.Text, until) {
			return said, lines
		}
	}
}

func TestProgress_AListenerSeesTheRunUnfold(t *testing.T) {
	w := trip(t)
	w.start(w.engine("engine-1", engine.Hooks{}))

	said, lines := w.listen(tripTurn, "Done:")
	w.eventually("both progress lines", func() bool { return len(lines.keys()) == 2 })

	if got := strings.Join(lines.keys(), ","); got != "plan,step1" {
		t.Errorf("lines %s: the plan comes first, then the first step; the last step is the result", got)
	}
	if got := lines.texts(); got[0] != "Here is the plan, I am starting." || got[1] != "Done with reserve, moving on." {
		t.Errorf("texts %q", got)
	}
	// The committed conversation holds the acknowledgement and the result, and no progress.
	if len(said) != 2 || !strings.Contains(said[0], "On it") {
		t.Errorf("said %q", said)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_conversation_events WHERE event_type = 'robotelos.message' AND event::text LIKE '%moving on%'`); n != 0 {
		t.Errorf("%d progress lines were stored in the conversation", n)
	}
	// Each line was written once, and each effect happened once.
	if n := w.narr.CallsWithKind("progress.plan_ready") + w.narr.CallsWithKind("progress.step_done"); n != 2 {
		t.Errorf("the narrator wrote %d progress lines, want 2", n)
	}
	if r, _ := w.rest.Counts(); r != 1 {
		t.Errorf("%d tables", r)
	}
	if r, _ := w.taxi.Counts(); r != 1 {
		t.Errorf("%d taxis", r)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'p/%'`); n != 2 {
		t.Errorf("%d progress operations, want 2", n)
	}
}

// Nobody listens: no model is asked for a line, nothing is sent, the work is unaffected.
func TestProgress_NobodyListeningCostsNothing(t *testing.T) {
	w := trip(t)
	w.start(w.engine("engine-1", engine.Hooks{}))

	// A client that did not ask for live lines: not a listener.
	x, y := transport.Pipe()
	go func() { _ = w.srv.Serve(w.ctx, y, alice) }()
	c := client.New(x)
	t.Cleanup(func() { _ = c.Close() })
	if _, err := c.Initialize(w.ctx, protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "plain"}}); err != nil {
		t.Fatal(err)
	}
	rcp, err := c.CreateConversation(w.ctx, "create-trip", "concierge", "Trip")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.SendText(w.ctx, rcp.ConversationID, "send-trip", tripTurn); err != nil {
		t.Fatal(err)
	}
	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	if n := w.narr.CallsWithKind("progress.plan_ready") + w.narr.CallsWithKind("progress.step_done"); n != 0 {
		t.Errorf("the narrator wrote %d lines nobody could read", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'p/%' AND result::text LIKE '%no_listeners%'`); n != 2 {
		t.Errorf("%d progress operations were skipped for lack of a listener, want 2", n)
	}
	if r, _ := w.taxi.Counts(); r != 1 {
		t.Errorf("%d taxis", r)
	}
}

// The model cannot write the lines: the work still finishes, and the user still gets the result.
func TestProgress_ANarratorFailureNeverStopsTheWork(t *testing.T) {
	w := trip(t)
	w.narr.FailFor("progress.plan_ready").FailFor("progress.step_done")
	w.start(w.engine("engine-1", engine.Hooks{}))

	said, lines := w.listen(tripTurn, "Done:")
	time.Sleep(500 * time.Millisecond)
	if len(said) != 2 || len(lines.keys()) != 0 {
		t.Errorf("said %q, lines %v", said, lines.keys())
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`); n != 1 {
		t.Errorf("%d runs completed", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE state <> 'SUCCEEDED'`); n != 0 {
		t.Errorf("%d operations did not succeed: a status line must not leave a failed operation", n)
	}
}

// A run of one step is over before a status line would be read.
func TestProgress_OneStepRunsReportNothing(t *testing.T) {
	w := newWorld(t, ReserveProposal)
	w.start(w.engine("engine-1", engine.Hooks{}))
	said, lines := w.listen("Book a table for two at 19:00", "Done:")
	if len(said) != 2 || len(lines.keys()) != 0 {
		t.Errorf("said %q, lines %v", said, lines.keys())
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'p/%'`); n != 0 {
		t.Errorf("%d progress operations for a run of one step", n)
	}
}

// The process dies right after it sent a line: its successor must not send it again.
func TestProgress_ACrashNeverRepeatsALine(t *testing.T) {
	w := trip(t)
	var once sync.Once
	crashed := w.start(w.engine("engine-A", engine.Hooks{AfterDispatch: func(key string) error {
		if strings.HasPrefix(key, "p/") {
			var err error
			once.Do(func() { err = engine.ErrCrash })
			return err
		}
		return nil
	}}))
	type result struct {
		said  []string
		lines *liveLines
	}
	out := make(chan result, 1)
	go func() { s, l := w.listen(tripTurn, "Done:"); out <- result{s, l} }()
	select {
	case <-crashed:
	case <-time.After(20 * time.Second):
		t.Fatal("engine A never reached the crash point")
	}
	w.start(w.engine("engine-B", engine.Hooks{}))
	r := <-out
	time.Sleep(500 * time.Millisecond)
	plans := 0
	for _, k := range r.lines.keys() {
		if k == "plan" {
			plans++
		}
	}
	if plans > 1 {
		t.Errorf("the plan line was sent %d times", plans)
	}
	if len(r.said) != 2 {
		t.Errorf("said %q", r.said)
	}
	if e := w.count(`SELECT epoch FROM robotelos_engine_runs`); e < 2 {
		t.Errorf("epoch %d: a second process must have taken over", e)
	}
}
