//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"errors"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// A crash after the question of a run without a plan was posted, before that is recorded:
// another process finds the evidence, records it and completes the run, without asking twice.
func TestACrashAfterAPlanlessReportIsRecoveredFromEvidence(t *testing.T) {
	w := plannerWorld(t, AskForTime)
	const report = "r/plan/needs_input"
	var once sync.Once
	crashed := w.start(w.engine("engine-A", engine.Hooks{AfterDispatch: func(key string) error {
		var err error
		if key == report {
			once.Do(func() { err = engine.ErrCrash })
		}
		return err
	}}))
	said := make(chan []string, 1)
	go func() { said <- w.ask("Book a table for two at 19:00", "Quick question") }()
	if err := <-crashed; !errors.Is(err, engine.ErrCrash) {
		t.Fatalf("engine A stopped with %v", err)
	}
	w.start(w.engine("engine-B", engine.Hooks{}))
	<-said
	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	if got := w.str(`SELECT state || ' ' || attempt::text FROM robotelos_engine_operations WHERE op_key = $1`, report); got != "SUCCEEDED 1" {
		t.Errorf("the report is %s, want SUCCEEDED 1: it was found by evidence, not sent again", got)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_conversation_events WHERE event_type = 'robotelos.message' AND event::text LIKE '%Quick question%'`); n != 1 {
		t.Errorf("the conversation has %d questions, want 1", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'INPUT' AND status = 'OPEN'`); n != 1 {
		t.Errorf("%d open questions wait for an answer, want exactly 1", n)
	}
}
