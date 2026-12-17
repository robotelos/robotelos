//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/internal/pgtest"
)

// A step that would make again what an earlier run of the conversation made with the same capability and the same input, for the same
// person, is not sent: the person is asked whether they want it again (robotelos#56, createRepeatableOp). These tests read the detection
// and the key at the engine, with the ledger rows written by hand.

const (
	repeatConv       = "conv_1"
	repeatInput      = `{"party_size":"2"}`
	repAlice, repBob = "par_alice", "par_bob"
	acct1, acct2     = "acct_1", "acct_2"
	repeatAgainOp    = "book_again"
)

// repeatCatalog is the supersede catalog with a query and a booking that waits for a yes.
func repeatCatalog() staleCatalog {
	c := supersedeCatalog(true)
	find := c["table.book"]
	find.ID, find.Kind = "table.find", taskplanner.KindQuery
	asked := c["table.book"]
	asked.ID, asked.RequiresApproval = "table.book_asked", true
	c[find.ID], c[asked.ID] = find, asked
	return c
}

func newRepeatWorld(t *testing.T) *supersedeWorld {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	sch := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	e, err := New(Config{
		DB: pgtest.OpenDB(t, sch.Engine, 4), Owner: "engine-R", Model: staleModel{}, Policy: staleAllow{},
		Catalog: repeatCatalog(), Providers: map[string]Provider{}, Progress: ProgressPolicy{Off: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	return &supersedeWorld{t: t, ctx: ctx, e: e, admin: pgtest.OpenDB(t, sch.Admin, 2), app: pgtest.OpenDB(t, sch.App, 2)}
}

// runAs submits a new run of a conversation started by subject.
func (w *supersedeWorld) runAs(account, conversation, subject string) *runState {
	w.t.Helper()
	w.n++
	id, _, err := Submit(w.ctx, w.app, Request{AccountID: account, ConversationID: conversation, TriggerEventID: fmt.Sprintf("evt_%d", w.n), Text: "x",
		Origin: Origin{Subject: subject}})
	if err != nil {
		w.t.Fatal(err)
	}
	return w.reload(id)
}

// onePlan is a plan of one step, as the run holds it in memory.
func onePlan(stepKey, capability, input string) *taskplanner.Plan {
	return &taskplanner.Plan{Steps: []taskplanner.Step{{Key: stepKey, Capability: capability, Input: json.RawMessage(input)}}}
}

// earlier writes, in a run of its own, the step book of capability with input and how it ended. state CANCELLED_UNSENT is a cancel before
// it was ever sent.
func (w *supersedeWorld) earlier(account, conversation, subject, capability, input, state string) *runState {
	w.t.Helper()
	st := w.runAs(account, conversation, subject)
	st.Plan = onePlan("book", capability, input)
	if err := w.step(st, opKeyFor(st.Plan, "cap:book"), capability, input, state, `{"status":"confirmed","reservation_id":"R1"}`); err != nil {
		w.t.Fatal(err)
	}
	return st
}

// repeat decides the step of the run's plan as executing does for a planned action, after reading the run again.
func (w *supersedeWorld) repeat(runID string, plan *taskplanner.Plan) (*runState, error) {
	w.t.Helper()
	st := w.reload(runID)
	st.Plan = plan
	s := plan.Steps[0]
	def, ok := w.e.cfg.Catalog.Lookup(s.Capability)
	if !ok {
		w.t.Fatalf("no capability %s", s.Capability)
	}
	key := opKeyFor(plan, "cap:"+s.Key)
	return st, w.e.createRepeatableOp(w.ctx, st, op{Key: key, Kind: "capability", Capability: s.Capability, Input: s.Input}, def, s.Key)
}

func (w *supersedeWorld) countOf(q string, args ...any) int {
	w.t.Helper()
	var n int
	if err := w.admin.QueryRowContext(w.ctx, q, args...).Scan(&n); err != nil {
		w.t.Fatalf("%s: %v", q, err)
	}
	return n
}

func (w *supersedeWorld) strOf(q string, args ...any) string {
	w.t.Helper()
	var s string
	if err := w.admin.QueryRowContext(w.ctx, q, args...).Scan(&s); err != nil {
		w.t.Fatalf("%s: %v", q, err)
	}
	return s
}

// stepOps counts the operations of the run that are not the system's reports.
func (w *supersedeWorld) stepOps(runID string) int {
	return w.countOf(`SELECT count(*) FROM robotelos_engine_operations WHERE run_id = $1 AND op_key LIKE 'c/%'`, runID)
}

func (w *supersedeWorld) approvals(runID string) int {
	return w.countOf(`SELECT count(*) FROM robotelos_engine_waits WHERE run_id = $1 AND kind = 'APPROVAL'`, runID)
}

// answer resolves the newest approval of the run as the person said.
func (w *supersedeWorld) answer(runID, resolution string) string {
	w.t.Helper()
	id := w.strOf(`SELECT wait_id FROM robotelos_engine_waits WHERE run_id = $1 AND kind = 'APPROVAL' ORDER BY created_at DESC, wait_id LIMIT 1`, runID)
	if _, err := w.admin.ExecContext(w.ctx, `UPDATE robotelos_engine_waits SET status = 'RESOLVED', resolution = $2 WHERE wait_id = $1`, id, resolution); err != nil {
		w.t.Fatal(err)
	}
	return id
}

// plainKey is the key the provider is sent for the step without any suffix.
func plainKey(st *runState, opKey, input string) string {
	return idemKeyFor(st, opKey, digestOf(json.RawMessage(input)))
}

func (w *supersedeWorld) succeed(runID, opKey string) {
	w.t.Helper()
	if _, err := w.admin.ExecContext(w.ctx, `UPDATE robotelos_engine_operations SET state = 'SUCCEEDED', attempt = 1, dispatch_epoch = 1,
		result = '{"status":"confirmed","reservation_id":"R9"}', result_digest = 'sha256:00' WHERE run_id = $1 AND op_key = $2`, runID, opKey); err != nil {
		w.t.Fatal(err)
	}
}

// The same booking in a new run with another step key is not written: the person is asked, in one decision, with a question that is a
// report like any other and a wait that carries the repeat marker. A second decision while the question is open writes nothing more.
func TestARepeatOfAnEarlierBookingAsksAndWritesNoOperation(t *testing.T) {
	w := newRepeatWorld(t)
	w.earlier(acct1, repeatConv, repAlice, "table.book", repeatInput, "SUCCEEDED")
	b := w.runAs(acct1, repeatConv, repAlice)
	plan := onePlan(repeatAgainOp, "table.book", repeatInput)
	if _, err := w.repeat(b.ID, plan); err != nil {
		t.Fatal(err)
	}
	if n := w.stepOps(b.ID); n != 0 {
		t.Fatalf("%d step operations were written, want 0: the booking waits for the person", n)
	}
	if n := w.approvals(b.ID); n != 1 {
		t.Fatalf("%d approvals, want 1", n)
	}
	got := w.strOf(`SELECT status || '|' || node_key || '|' || fingerprint || '|' || (payload::jsonb ? 'repeat_of')::text FROM robotelos_engine_waits WHERE run_id = $1`, b.ID)
	want := "OPEN|await:" + repeatAgainOp + "|" + taskplanner.ApprovalFingerprint(*plan, plan.Steps[0]) + "|true"
	if got != want {
		t.Errorf("the question is %q, want %q", got, want)
	}
	report := w.strOf(`SELECT input::text FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = $2 AND capability = $3`,
		b.ID, approvalReportKey(repeatAgainOp, 0), ReportCapability)
	if !strings.Contains(report, `"repeat":true`) || !strings.Contains(report, "approval.requested") {
		t.Errorf("the question's report does not say that it asks about a repeat: %s", report)
	}
	if strings.Contains(report, "repeat_of") {
		t.Errorf("the report shows the engine's pin: %s", report)
	}
	if _, err := w.repeat(b.ID, plan); err != nil {
		t.Fatal(err)
	}
	if n, ops := w.approvals(b.ID), w.stepOps(b.ID); n != 1 || ops != 0 {
		t.Errorf("a second decision while the question is open made %d approvals and %d operations, want 1 and 0", n, ops)
	}
}

// A yes makes a new booking: its key ends with the id of the question that was answered, so it differs from every earlier key even with the
// same step key, and three yeses in a row are three keys. A retry of the decision keeps the key.
func TestAYesToTheRepeatQuestionSendsANewKeyEndingInTheQuestion(t *testing.T) {
	for _, stepKey := range []string{repeatAgainOp, "book"} {
		t.Run(stepKey, func(t *testing.T) {
			w := newRepeatWorld(t)
			a := w.earlier(acct1, repeatConv, repAlice, "table.book", repeatInput, "SUCCEEDED")
			keys := map[string]bool{w.keyOf(a.ID, opKeyFor(a.Plan, "cap:book")): true}
			for i := range 2 {
				r := w.runAs(acct1, repeatConv, repAlice)
				plan := onePlan(stepKey, "table.book", repeatInput)
				opKey := opKeyFor(plan, "cap:"+stepKey)
				if _, err := w.repeat(r.ID, plan); err != nil {
					t.Fatal(err)
				}
				wait := w.answer(r.ID, "APPROVED")
				st, err := w.repeat(r.ID, plan)
				if err != nil {
					t.Fatal(err)
				}
				want := plainKey(st, opKey, repeatInput) + "/" + wait
				if got := w.keyOf(r.ID, opKey); got != want {
					t.Fatalf("yes %d: key %q, want %q", i+1, got, want)
				}
				if _, err := w.repeat(r.ID, plan); err != nil {
					t.Fatal(err)
				}
				if got := w.keyOf(r.ID, opKey); got != want || w.stepOps(r.ID) != 1 {
					t.Errorf("yes %d: a retry changed the key to %q or wrote another operation", i+1, got)
				}
				keys[want] = true
				w.succeed(r.ID, opKey)
			}
			if len(keys) != 3 {
				t.Errorf("three bookings have %d distinct keys, want 3: %v", len(keys), keys)
			}
		})
	}
}

// What is not asked about: a booking of another account, of another person, of another conversation, of the same run, one that failed or
// was never sent, a query, a capability that waits for a yes anyway, a step that waits for a yes, and another input. Each is written at once.
func TestARepeatIsAskedOnlyForASucceededActionOfTheSamePersonAndLedger(t *testing.T) {
	for name, c := range map[string]struct {
		account, conversation, subject, capability, input, state string
		sameRun, approval                                        bool
	}{
		"another account":      {account: acct2},
		"another person":       {subject: repBob},
		"another conversation": {conversation: "conv_2"},
		"the same run":         {sameRun: true},
		"an earlier failure":   {state: "FAILED"},
		"never sent":           {state: "CANCELLED_UNSENT"},
		"a query":              {capability: "table.find"},
		"a yes anyway":         {capability: "table.book_asked"},
		"a step with a yes":    {approval: true},
		"another input":        {input: `{"party_size":"3"}`},
	} {
		t.Run(name, func(t *testing.T) {
			w := newRepeatWorld(t)
			pick := func(v, def string) string {
				if v == "" {
					return def
				}
				return v
			}
			capability := pick(c.capability, "table.book")
			a := w.earlier(pick(c.account, acct1), pick(c.conversation, repeatConv), pick(c.subject, repAlice), capability, repeatInput, pick(c.state, "SUCCEEDED"))
			runID := w.runAs(acct1, repeatConv, repAlice).ID
			if c.sameRun {
				runID = a.ID
			}
			plan := onePlan(repeatAgainOp, capability, pick(c.input, repeatInput))
			plan.Steps[0].Approval = c.approval
			st, err := w.repeat(runID, plan)
			if err != nil {
				t.Fatal(err)
			}
			if n := w.approvals(runID); n != 0 {
				t.Errorf("%d questions, want none", n)
			}
			opKey := opKeyFor(plan, "cap:"+repeatAgainOp)
			if got, want := w.keyOf(runID, opKey), plainKey(st, opKey, pick(c.input, repeatInput)); got != want {
				t.Errorf("key %q, want the plain key %q", got, want)
			}
		})
	}
}

// An earlier same booking of another run whose outcome is not settled, or that was sent and then cancelled, holds the step back as uncertain:
// no question and nothing written.
func TestAnUnsettledEarlierSameBookingHoldsTheStepWithoutAQuestion(t *testing.T) {
	for _, state := range []string{"AUTHORIZED", "DISPATCHING", "UNKNOWN", "CANCELLED"} {
		t.Run(state, func(t *testing.T) {
			w := newRepeatWorld(t)
			w.earlier(acct1, repeatConv, repAlice, "table.book", repeatInput, state)
			b := w.runAs(acct1, repeatConv, repAlice)
			_, err := w.repeat(b.ID, onePlan(repeatAgainOp, "table.book", repeatInput))
			if !errors.Is(err, errRepeatUncertain) {
				t.Fatalf("err = %v, want errRepeatUncertain", err)
			}
			if n, ops := w.approvals(b.ID), w.stepOps(b.ID); n != 0 || ops != 0 {
				t.Errorf("%d questions and %d operations, want none", n, ops)
			}
		})
	}
}

// A booking whose cancel succeeded is no repeat: the rebooking is written at once, and with the same step key on the released key (/1). A
// cancel that is open, unknown, refused or sent and cancelled holds the rebooking back as the release rule does, without a question.
func TestAnEarlierBookingWithACancelIsReleasedOrHeldWithoutAQuestion(t *testing.T) {
	for _, state := range []string{"SUCCEEDED", "AUTHORIZED", "UNKNOWN", "FAILED", "CANCELLED"} {
		t.Run(state, func(t *testing.T) {
			w := newRepeatWorld(t)
			a := w.earlier(acct1, repeatConv, repAlice, "table.book", repeatInput, "SUCCEEDED")
			first := w.keyOf(a.ID, opKeyFor(a.Plan, "cap:book"))
			w.cancel(acct1, "R1", state)
			b := w.runAs(acct1, repeatConv, repAlice)
			plan := onePlan("book", "table.book", repeatInput)
			_, err := w.repeat(b.ID, plan)
			if n := w.approvals(b.ID); n != 0 {
				t.Errorf("%d questions, want none", n)
			}
			if state != "SUCCEEDED" {
				if !errors.Is(err, errSupersedeUnknown) || w.stepOps(b.ID) != 0 {
					t.Errorf("err = %v with %d operations, want errSupersedeUnknown and none", err, w.stepOps(b.ID))
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := w.keyOf(b.ID, opKeyFor(plan, "cap:book")); got != first+"/1" {
				t.Errorf("the rebooking has key %q, want %q", got, first+"/1")
			}
		})
	}
}

// An ordinary yes of the step's node (a yes to an Approval, which the fingerprint does not tell apart) never answers the repeat question, and
// neither does a repeat yes whose pinned input is not the input the step would send now: the person is asked, and nothing is written.
func TestOnlyARepeatYesForThisInputAnswersTheRepeatQuestion(t *testing.T) {
	t.Run("an ordinary yes", func(t *testing.T) {
		w := newRepeatWorld(t)
		w.earlier(acct1, repeatConv, repAlice, "table.book", repeatInput, "SUCCEEDED")
		b := w.runAs(acct1, repeatConv, repAlice)
		plan := onePlan(repeatAgainOp, "table.book", repeatInput)
		node := "await:" + repeatAgainOp
		if _, err := w.admin.ExecContext(w.ctx, `
			INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, request, payload, asked, expires_at, node_key, fingerprint, status, resolution)
			VALUES ($1, $2, $3, $4, 'APPROVAL', 'x', '{"what":"Books a table"}', 1, now() + interval '1 hour', $5, $6, 'RESOLVED', 'APPROVED')`,
			approvalWaitID(b.ID, node, 0), acct1, repeatConv, b.ID, node, taskplanner.ApprovalFingerprint(*plan, plan.Steps[0])); err != nil {
			t.Fatal(err)
		}
		if _, err := w.repeat(b.ID, plan); err != nil {
			t.Fatal(err)
		}
		if n, ops := w.approvals(b.ID), w.stepOps(b.ID); n != 2 || ops != 0 {
			t.Errorf("%d approvals and %d operations, want 2 (the ordinary one and the question) and 0", n, ops)
		}
	})
	t.Run("a yes for another input", func(t *testing.T) {
		w := newRepeatWorld(t)
		w.earlier(acct1, repeatConv, repAlice, "table.book", repeatInput, "SUCCEEDED")
		b := w.runAs(acct1, repeatConv, repAlice)
		plan := onePlan(repeatAgainOp, "table.book", repeatInput)
		if _, err := w.repeat(b.ID, plan); err != nil {
			t.Fatal(err)
		}
		wait := w.answer(b.ID, "APPROVED")
		if _, err := w.admin.ExecContext(w.ctx, `UPDATE robotelos_engine_waits SET payload = jsonb_set(payload::jsonb, '{repeat_of,digest}', '"sha256:00"')::json WHERE wait_id = $1`, wait); err != nil {
			t.Fatal(err)
		}
		if _, err := w.repeat(b.ID, plan); err != nil {
			t.Fatal(err)
		}
		if n, ops := w.approvals(b.ID), w.stepOps(b.ID); n != 2 || ops != 0 {
			t.Errorf("%d approvals and %d operations, want 2 and 0", n, ops)
		}
	})
}
