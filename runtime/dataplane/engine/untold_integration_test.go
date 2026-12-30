//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"database/sql"
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/steps"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// A question that could not be told (design-lost-question.md, L1b). When the report that asks gives up, the engine marks the open
// questions of the run's steps as untold, in the same transaction, and the run does not pause; a later report that asks and succeeds
// marks them told; the application marks a question told when the agent's reply asked it, and records the message that did.

type untoldRig struct {
	*staleRig
	app *sql.DB
}

func newUntoldRig(t *testing.T) *untoldRig {
	t.Helper()
	r := newStaleRig(t)
	sch := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	// newStaleRig keeps no application connection: the run is submitted again in a schema of this rig's own.
	app := pgtest.OpenDB(t, sch.App, 2)
	id, _, err := Submit(r.ctx, app, Request{AgentID: "agent", Origin: Origin{Principal: "par_test"}, AccountID: "acct_1", ConversationID: "conv_stale", TriggerEventID: "evt_stale", Text: "order it"})
	if err != nil {
		t.Fatal(err)
	}
	r.admin, r.runID = pgtest.OpenDB(t, sch.Admin, 2), id
	cfg := r.e.cfg
	cfg.DB = pgtest.OpenDB(t, sch.Engine, 4)
	cfg.Providers = map[string]Provider{staleEffect: r.provider, ReportCapability: r.provider}
	if r.e, err = New(cfg); err != nil {
		t.Fatal(err)
	}
	return &untoldRig{staleRig: r, app: app}
}

func (r *untoldRig) question(id, step, status string) { r.questionOfRound(id, step, status, 0) }

// questionOfRound is a question of a later round when round is above 1; 0 writes no round, which is round 1.
func (r *untoldRig) questionOfRound(id, step, status string, round int) {
	r.t.Helper()
	payload := `{"ask":[{"step":"s","capability":"shop.order","field":"x","reason":"MISSING"}]}`
	if round > 0 {
		payload = `{"ask":[{"step":"s","capability":"shop.order","field":"x","reason":"MISSING"}],"round":` + strconv.Itoa(round) + `}`
	}
	r.exec(`
		INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, status, request, payload, asked, expires_at, task_key, version, responders)
		VALUES ($1, 'acct_1', 'conv_stale', $2, 'INPUT', $3, 'order it', $5, 1, now() + interval '10 minutes', $4, 1, '{par_alice}')`,
		id, r.runID, status, step, payload)
}

// refusedAnswer records an answer command to the question wait, as the application does: the question is its subject.
func (r *untoldRig) refusedAnswer(cmd, wait string) {
	r.t.Helper()
	r.exec(`
		INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind, subject, payload, status, outcome)
		VALUES ($1, 'acct_1', 'conv_stale', $2, 'ANSWER', $3, '{}', 'REJECTED', 'ANSWER_INVALID')`, cmd, r.runID, wait)
}

func (r *untoldRig) report(key string, state steps.OpState, attempt int) (runState, op) {
	r.t.Helper()
	r.exec(`
		INSERT INTO robotelos_engine_operations (run_id, op_key, account_id, kind, capability, input, requested_digest, idempotency_key, state, attempt, dispatch_epoch)
		VALUES ($1, $2, 'acct_1', 'capability', $3, '{}', 'sha256:x', $1 || '/' || $2, $4, $5, 1)`,
		r.runID, key, ReportCapability, state, attempt)
	r.exec(`UPDATE robotelos_engine_runs SET epoch = 2, owner = 'engine-B', lease_until = now() + interval '1 minute' WHERE run_id = $1`, r.runID)
	st, err := r.e.load(r.ctx, r.runID)
	if err != nil {
		r.t.Fatal(err)
	}
	return st, st.Ops[key]
}

func (r *untoldRig) untold(wait string) string {
	r.t.Helper()
	return r.str(`SELECT (untold_since IS NOT NULL)::text || ':' || coalesce(untold_trigger, '') FROM robotelos_engine_waits WHERE run_id = $1 AND wait_id = '` + wait + `'`)
}

func TestAnAskThatGivesUpMarksTheOpenQuestionsOfTheRunUntold(t *testing.T) {
	r := newUntoldRig(t)
	r.question("w_open", "s", "OPEN")
	r.question("w_done", "t", "RESOLVED")
	r.question("w_planner", "", "OPEN")          // a question of the planner, without a step: not a task obligation
	r.questionOfRound("w_later", "u", "OPEN", 2) // open since the plan was adopted, told with round 2: not what this report was to tell
	r.exec(`UPDATE robotelos_engine_waits SET untold_trigger = 'evt_old' WHERE wait_id = 'w_open'`)
	st, o := r.report(reportOpenInput, steps.StateUnknown, MaxReportAttempts)
	if err := r.e.reconcile(r.ctx, &st, o); err != nil {
		t.Fatal(err)
	}
	if got := r.str(`SELECT state || ':' || error FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = 'r/ask/open'`); !strings.HasPrefix(got, "FAILED:given up after") {
		t.Fatalf("the report is %s, want it given up", got)
	}
	if got := r.untold("w_open"); got != "true:" {
		t.Errorf("the open question is %s, want untold, with the trigger of an earlier telling cleared", got)
	}
	for _, w := range []string{"w_done", "w_planner", "w_later"} {
		if got := r.untold(w); got != "false:" {
			t.Errorf("%s is %s: only the open questions of steps that the report was to tell are marked", w, got)
		}
	}
	if got := r.str(`SELECT status FROM robotelos_engine_runs WHERE run_id = $1`); got != "RUNNING" {
		t.Errorf("run %s, want RUNNING", got)
	}
}

func TestAnotherReportThatGivesUpMarksNothing(t *testing.T) {
	r := newUntoldRig(t)
	r.question("w_open", "s", "OPEN")
	st, o := r.report("r/g/achieved", steps.StateUnknown, MaxReportAttempts)
	if err := r.e.reconcile(r.ctx, &st, o); err != nil {
		t.Fatal(err)
	}
	if got := r.untold("w_open"); got != "false:" {
		t.Errorf("the question is %s after another report gave up, want it told", got)
	}
	// And the run pauses on it, as before.
	st, err := r.e.load(r.ctx, r.runID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.e.step(r.ctx, &st); err != nil {
		t.Fatal(err)
	}
	if got := r.str(`SELECT status || ':' || pause_reason FROM robotelos_engine_runs WHERE run_id = $1`); !strings.HasPrefix(got, "PAUSED:operation r/g/achieved failed") {
		t.Errorf("run %s, want it paused because the report failed", got)
	}
}

func TestAnAskThatSucceedsLaterMarksTheQuestionsOfItsRoundTold(t *testing.T) {
	r := newUntoldRig(t)
	r.question("w_open", "s", "OPEN")
	r.questionOfRound("w_later", "u", "OPEN", 2)
	r.exec(`UPDATE robotelos_engine_waits SET untold_since = now(), untold_trigger = 'evt_1' WHERE run_id = $1`, r.runID)
	st, o := r.report(reportOpenInput, steps.StateDispatching, 1)
	if err := r.e.recordTx(r.ctx, &st, o, 1, steps.StateSucceeded, "", json.RawMessage(`{"event_id":"e"}`), nil, ""); err != nil {
		t.Fatal(err)
	}
	if got := r.untold("w_open"); got != "false:" {
		t.Errorf("the question is %s after it was asked, want it told and without a trigger", got)
	}
	if got := r.untold("w_later"); got != "true:evt_1" {
		t.Errorf("the question of round 2 is %s, want it unchanged: the report of round 1 did not tell it", got)
	}
}

// A question asked again after a refused answer (askAgain) tells that question only: another question of the run that was not told
// stays untold.
func TestAnAskAgainMarksOnlyItsQuestion(t *testing.T) {
	t.Run("posted", func(t *testing.T) {
		r := newUntoldRig(t)
		r.question("w_a", "a", "OPEN")
		r.question("w_b", "b", "OPEN")
		r.exec(`UPDATE robotelos_engine_waits SET untold_since = now() WHERE run_id = $1`, r.runID)
		r.refusedAnswer("cmd_x", "w_a")
		st, o := r.report("r/ask/again/x", steps.StateDispatching, 1)
		if err := r.e.recordTx(r.ctx, &st, o, 1, steps.StateSucceeded, "", json.RawMessage(`{"event_id":"e"}`), nil, ""); err != nil {
			t.Fatal(err)
		}
		if got := r.untold("w_a"); got != "false:" {
			t.Errorf("the question asked again is %s, want it told", got)
		}
		if got := r.untold("w_b"); got != "true:" {
			t.Errorf("the other question is %s, want it still untold", got)
		}
	})
	t.Run("given up", func(t *testing.T) {
		r := newUntoldRig(t)
		r.question("w_a", "a", "OPEN")
		r.question("w_b", "b", "OPEN")
		r.refusedAnswer("cmd_x", "w_a")
		st, o := r.report("r/ask/again/x", steps.StateUnknown, MaxReportAttempts)
		if err := r.e.reconcile(r.ctx, &st, o); err != nil {
			t.Fatal(err)
		}
		if got := r.untold("w_a"); got != "true:" {
			t.Errorf("the question asked again is %s, want it untold", got)
		}
		if got := r.untold("w_b"); got != "false:" {
			t.Errorf("the other question is %s, want it told: this report was not to tell it", got)
		}
	})
}

// A report that asks and fails for good when its outcome is recorded (not after its tries) leaves its questions untold as well.
func TestAnAskThatFailsForGoodWhenRecordedMarksItsQuestionsUntold(t *testing.T) {
	r := newUntoldRig(t)
	r.question("w_open", "s", "OPEN")
	r.questionOfRound("w_later", "u", "OPEN", 2)
	st, o := r.report(reportOpenInput, steps.StateDispatching, 1)
	if err := r.e.recordTx(r.ctx, &st, o, 1, steps.StateFailed, "bad input", nil, nil, ""); err != nil {
		t.Fatal(err)
	}
	if got := r.untold("w_open"); got != "true:" {
		t.Errorf("the question is %s, want it untold", got)
	}
	if got := r.untold("w_later"); got != "false:" {
		t.Errorf("the question of round 2 is %s, want it told", got)
	}
}

func TestAReportThatIsNotAnAskLeavesTheQuestionUntold(t *testing.T) {
	r := newUntoldRig(t)
	r.question("w_open", "s", "OPEN")
	r.exec(`UPDATE robotelos_engine_waits SET untold_since = now() WHERE wait_id = 'w_open'`)
	st, o := r.report("r/pause/1", steps.StateDispatching, 1)
	if err := r.e.recordTx(r.ctx, &st, o, 1, steps.StateSucceeded, "", json.RawMessage(`{"event_id":"e"}`), nil, ""); err != nil {
		t.Fatal(err)
	}
	if got := r.untold("w_open"); got != "true:" {
		t.Errorf("the question is %s, want it still untold", got)
	}
}

func TestTheApplicationMarksAnUntoldQuestionToldOnce(t *testing.T) {
	r := newUntoldRig(t)
	r.question("w_open", "s", "OPEN")
	r.exec(`UPDATE robotelos_engine_waits SET untold_since = now() WHERE wait_id = 'w_open'`)
	open, err := OpenObligations(r.ctx, r.app, "acct_1", "conv_stale")
	if err != nil || len(open) != 1 {
		t.Fatalf("open obligations %+v, %v", open, err)
	}
	o := open[0]
	if o.UntoldSince.IsZero() || o.UntoldTrigger != "" || !o.Untold("evt_1") {
		t.Fatalf("the question reads as %+v, want it untold", o)
	}
	version := r.str(`SELECT version::text FROM robotelos_engine_waits WHERE wait_id = 'w_open' AND run_id = $1`)

	// Another account changes nothing.
	if done, err := MarkTold(r.ctx, r.app, "acct_2", o, "evt_1"); err != nil || done {
		t.Errorf("another account marked it told: %v, %v", done, err)
	}
	if done, err := MarkTold(r.ctx, r.app, "acct_1", o, "evt_1"); err != nil || !done {
		t.Fatalf("mark told: %v, %v", done, err)
	}
	if got := r.untold("w_open"); got != "false:evt_1" {
		t.Errorf("the question is %s, want told by evt_1", got)
	}
	if got := r.str(`SELECT version::text FROM robotelos_engine_waits WHERE wait_id = 'w_open' AND run_id = $1`); got != version {
		t.Errorf("the version moved from %s to %s: an open answer would be stale", version, got)
	}
	// The same read again: the clear finds nothing to do, and it is no error.
	if done, err := MarkTold(r.ctx, r.app, "acct_1", o, "evt_2"); err != nil || done {
		t.Errorf("a second clear: %v, %v; want a no-op", done, err)
	}
	if got := r.untold("w_open"); got != "false:evt_1" {
		t.Errorf("the second clear changed the question: %s", got)
	}

	// Read again: the question is told, and only the message that told it opens the gate again.
	open, err = OpenObligations(r.ctx, r.app, "acct_1", "conv_stale")
	if err != nil || len(open) != 1 {
		t.Fatalf("open obligations %+v, %v", open, err)
	}
	if o := open[0]; !o.UntoldSince.IsZero() || o.UntoldTrigger != "evt_1" || !o.Untold("evt_1") || o.Untold("evt_2") || o.Untold("") {
		t.Errorf("the told question reads as %+v", o)
	}
}

// A refused change asks every open question again, each under the key r/ask/again/<change>/<wait> (changes.go): such a report tells
// exactly that question.
func TestAChangeRefusalAskMarksOnlyItsQuestion(t *testing.T) {
	const key = "r/ask/again/chg_1/w_a"
	t.Run("given up", func(t *testing.T) {
		r := newUntoldRig(t)
		r.question("w_a", "a", "OPEN")
		r.question("w_b", "b", "OPEN")
		st, o := r.report(key, steps.StateUnknown, MaxReportAttempts)
		if err := r.e.reconcile(r.ctx, &st, o); err != nil {
			t.Fatal(err)
		}
		if got := r.untold("w_a"); got != "true:" {
			t.Errorf("the question asked again is %s, want it untold", got)
		}
		if got := r.untold("w_b"); got != "false:" {
			t.Errorf("the other question is %s, want it told", got)
		}
	})
	t.Run("posted", func(t *testing.T) {
		r := newUntoldRig(t)
		r.question("w_a", "a", "OPEN")
		r.question("w_b", "b", "OPEN")
		r.exec(`UPDATE robotelos_engine_waits SET untold_since = now() WHERE run_id = $1`, r.runID)
		st, o := r.report(key, steps.StateDispatching, 1)
		if err := r.e.recordTx(r.ctx, &st, o, 1, steps.StateSucceeded, "", json.RawMessage(`{"event_id":"e"}`), nil, ""); err != nil {
			t.Fatal(err)
		}
		if got := r.untold("w_a"); got != "false:" {
			t.Errorf("the question asked again is %s, want it told", got)
		}
		if got := r.untold("w_b"); got != "true:" {
			t.Errorf("the other question is %s, want it still untold", got)
		}
	})
}

// A report that asks whose key names no question that can be found fails safe: when it gives up, every open question of the run's steps
// is marked untold; when it is posted, none is marked told.
func TestAnAskWhoseScopeIsUnknownFailsSafe(t *testing.T) {
	for _, key := range []string{"r/ask/someday", "r/ask/again/cmd_without_a_command"} {
		t.Run(key, func(t *testing.T) {
			r := newUntoldRig(t)
			r.question("w_a", "a", "OPEN")
			r.questionOfRound("w_b", "b", "OPEN", 2)
			st, o := r.report(key, steps.StateUnknown, MaxReportAttempts)
			if err := r.e.reconcile(r.ctx, &st, o); err != nil {
				t.Fatal(err)
			}
			for _, w := range []string{"w_a", "w_b"} {
				if got := r.untold(w); got != "true:" {
					t.Errorf("%s is %s after the report gave up, want untold", w, got)
				}
			}
			r.exec(`DELETE FROM robotelos_engine_operations WHERE run_id = $1`, r.runID)
			st, o = r.report(key, steps.StateDispatching, 1)
			if err := r.e.recordTx(r.ctx, &st, o, 1, steps.StateSucceeded, "", json.RawMessage(`{"event_id":"e"}`), nil, ""); err != nil {
				t.Fatal(err)
			}
			for _, w := range []string{"w_a", "w_b"} {
				if got := r.untold(w); got != "true:" {
					t.Errorf("%s is %s after a report of unknown scope was posted, want it still untold", w, got)
				}
			}
		})
	}
}

// A question that closes without an answer loses its mark too: it lapses, or the person asks for something else.
func TestAQuestionThatClosesIsNoLongerUntold(t *testing.T) {
	t.Run("lapsed", func(t *testing.T) {
		r := newUntoldRig(t)
		r.question("w_a", "a", "OPEN")
		r.exec(`UPDATE robotelos_engine_waits SET untold_since = now(), expires_at = now() - interval '1 second' WHERE run_id = $1`, r.runID)
		r.exec(`UPDATE robotelos_engine_runs SET epoch = 2, owner = 'engine-B', lease_until = now() + interval '1 minute' WHERE run_id = $1`, r.runID)
		st, err := r.e.load(r.ctx, r.runID)
		if err != nil {
			t.Fatal(err)
		}
		if changed, err := r.e.lapseInputs(r.ctx, &st); err != nil || !changed {
			t.Fatalf("lapse: %v, %v", changed, err)
		}
		if got := r.str(`SELECT status || ':' || (untold_since IS NOT NULL)::text FROM robotelos_engine_waits WHERE run_id = $1`); got != "EXPIRED:false" {
			t.Errorf("the lapsed question is %s, want EXPIRED and no longer untold", got)
		}
	})
	t.Run("cancelled", func(t *testing.T) {
		r := newUntoldRig(t)
		r.question("w_a", "a", "OPEN")
		r.exec(`UPDATE robotelos_engine_waits SET untold_since = now() WHERE run_id = $1`, r.runID)
		if err := CancelWait(r.ctx, r.app, "acct_1", "conv_stale", "w_a", "par_alice"); err != nil {
			t.Fatal(err)
		}
		if got := r.str(`SELECT status || ':' || (untold_since IS NOT NULL)::text FROM robotelos_engine_waits WHERE run_id = $1`); got != "CANCELLED:false" {
			t.Errorf("the cancelled question is %s, want CANCELLED and no longer untold", got)
		}
	})
}
