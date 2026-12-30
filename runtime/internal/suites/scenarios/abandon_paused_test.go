//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/obstest"
)

// Work that stopped by itself (robotelos/robotelos#291): a run PAUSED after a refusal or an outcome that is not known. The person who
// started it can drop it, through the abandon path that already exists; nothing restarts, retries or revises it (#293).

// countingLookups counts the questions for evidence a provider is asked.
type countingLookups struct {
	engine.Provider
	n atomic.Int32
}

func (c *countingLookups) Lookup(ctx context.Context, call engine.Call) (json.RawMessage, bool, error) {
	c.n.Add(1)
	return c.Provider.Lookup(ctx, call)
}

// refusedAndPaused is a conversation whose table was refused in every branch: the run told the person and paused, the goal is ACTIVE.
func refusedAndPaused(t *testing.T) (*world, *talk, *pickyRestaurant, *obstest.Observer) {
	t.Helper()
	w, pk, o := tableWorld(t, func(r *Restaurant) *pickyRestaurant {
		return &pickyRestaurant{Restaurant: r, refuse: map[int]bool{2: true, 3: true}}
	})
	w.interp.On("Forget it", InterpretCancel)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(askTable, "could not")
	w.eventually("the run to pause", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED'`) == 1
	})
	// A refusal with evidence (robotelos/robotelos#293): the run is revisable, so the stop of the person below also proves that taking it
	// up from PAUSED clears the mark in the same UPDATE (the CHECK refuses a run that leaves PAUSED with it set).
	if got := w.revisableOf(); got != "true" {
		t.Fatalf("a run refused with evidence is revisable: %s", got)
	}
	if got := w.str(`SELECT status FROM robotelos_goals`); got != "ACTIVE" {
		t.Fatalf("the goal of a paused run is %s, want ACTIVE", got)
	}
	return w, c, pk, o
}

// notRevisable takes the mark of robotelos/robotelos#293 off every run: a run paused before the mark existed (the migration has no
// backfill) or for an operator is not revisable, and only a stop is about it.
func (w *world) notRevisable() {
	w.t.Helper()
	if _, err := w.admin.ExecContext(w.ctx, `UPDATE robotelos_engine_runs SET revisable = false WHERE status = 'PAUSED'`); err != nil {
		w.t.Fatal(err)
	}
}

// refusedAndPausedForAnOperator is refusedAndPaused with the run not revisable.
func refusedAndPausedForAnOperator(t *testing.T) *world {
	t.Helper()
	w, _, _, _ := refusedAndPaused(t)
	w.notRevisable()
	return w
}

// (a, h) The table was refused and no alternative is left. The person says to cancel it: the goal is abandoned, the run ends as
// cancelled, the person is told once, nothing is sent again, and the end is counted once.
func TestAPausedRunThatWasRefusedCanBeCancelled(t *testing.T) {
	w, c, pk, o := refusedAndPaused(t)
	c.send("Forget it")
	said := c.hear("Stopped")
	if strings.Contains(said[len(said)-1], "Already done") || strings.Contains(said[len(said)-1], "May have been done") {
		t.Errorf("nothing was done, so nothing is said to be: %q", said)
	}
	w.eventually("the run to end as cancelled", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED'`) == 1
	})
	if got := w.revisableOf(); got != "false" {
		t.Errorf("a cancelled run is not revisable: %s", got)
	}
	if got := w.str(`SELECT status FROM robotelos_goals`); got != "ABANDONED" {
		t.Errorf("goal status %s, want ABANDONED", got)
	}
	if got := w.str(`SELECT status || '/' || outcome FROM robotelos_engine_commands`); got != "APPLIED/ABANDONED" {
		t.Errorf("command %s", got)
	}
	if pk.askedFor(2) != 1 || pk.askedFor(3) != 1 {
		t.Errorf("nothing is sent again: two %d, three %d", pk.askedFor(2), pk.askedFor(3))
	}
	if n := w.saidTimes(said, "Stopped"); n != 1 {
		t.Errorf("the person is told once: %d", n)
	}
	if n := o.Count("robotelos.engine.runs", "robotelos.outcome", "cancelled"); n != 1 {
		t.Errorf("the cancelled run is counted %d times, want once", n)
	}
	if n := o.Count("robotelos.engine.runs", "robotelos.outcome", "paused"); n != 1 {
		t.Errorf("the pause is counted %d times, want once", n)
	}
	if bad := o.UnboundedMetricAttributes(); len(bad) != 0 {
		t.Errorf("an attribute of a metric is not on the list: %v", bad)
	}
}

// (d, e) Nothing but a stop is about paused work that is not revisable: a change, a fact that changed, a wait or a go-on records nothing
// for it, and another principal's stop is refused, as for running work.
func TestPausedWorkTakesNoChangeAndNoOtherPersonsStop(t *testing.T) {
	w := refusedAndPausedForAnOperator(t)
	app := w.appDB()
	account, conversation := w.ids()
	run := w.str(`SELECT run_id FROM robotelos_engine_runs`)
	for _, named := range []string{"", run} {
		if _, err := engine.RequestReplan(w.ctx, app, engine.ReplanRequest{AccountID: account, ConversationID: conversation, TriggerEventID: "evt_change" + named, Words: "try 20:00", By: w.starter(), RunID: named}); !errors.Is(err, engine.ErrNothingToChange) {
			t.Errorf("a change of paused work (named %q): %v, want ErrNothingToChange", named, err)
		}
	}
	if _, err := engine.RequestFactChange(w.ctx, app, engine.FactChange{AccountID: account, ConversationID: conversation, EventID: "evt_fact", Fact: "table.status", From: "a", To: "b"}); !errors.Is(err, engine.ErrNothingToChange) {
		t.Errorf("a fact change of paused work: %v, want ErrNothingToChange", err)
	}
	pr := engine.PauseRequest{AccountID: account, ConversationID: conversation, TriggerEventID: "evt_wait", Reason: "wait", By: w.starter()}
	if _, err := engine.RequestSuspend(w.ctx, app, pr); err == nil {
		t.Error("a wait was recorded for paused work")
	}
	if _, err := engine.RequestResume(w.ctx, app, pr); err == nil {
		t.Error("a go-on was recorded for paused work")
	}
	if _, err := engine.RequestAbandon(w.ctx, app, engine.AbandonRequest{AccountID: account, ConversationID: conversation, TriggerEventID: "evt_bob", Reason: "stop", By: "par_bob"}); !errors.Is(err, engine.ErrNotYourWork) {
		t.Errorf("another principal's stop: %v, want ErrNotYourWork", err)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_commands`); n != 0 {
		t.Errorf("%d commands were recorded for paused work, want none", n)
	}
	if got := w.str(`SELECT status FROM robotelos_engine_runs`); got != "PAUSED" {
		t.Errorf("the run is %s, want PAUSED", got)
	}
}

// The revisable counterpart (robotelos/robotelos#293): a run refused with evidence takes a change of its plan from the person who
// started it, once; a fact that changed, a wait, a go-on and another principal's stop or change still record nothing for it. No engine
// runs, so the change stays pending and the run stays paused.
func TestRevisablePausedWorkTakesOnlyTheStartersChange(t *testing.T) {
	w, _ := pausedWithoutEngine(t)
	if got := w.revisableOf(); got != "true" {
		t.Fatalf("a run refused with evidence is revisable: %s", got)
	}
	app := w.appDB()
	account, conversation := w.ids()
	run := w.str(`SELECT run_id FROM robotelos_engine_runs`)
	if _, err := engine.RequestFactChange(w.ctx, app, engine.FactChange{AccountID: account, ConversationID: conversation, EventID: "evt_fact", Fact: "table.status", From: "a", To: "b"}); !errors.Is(err, engine.ErrNothingToChange) {
		t.Errorf("a fact change of revisable paused work: %v, want ErrNothingToChange", err)
	}
	pr := engine.PauseRequest{AccountID: account, ConversationID: conversation, TriggerEventID: "evt_wait", Reason: "wait", By: w.starter()}
	if _, err := engine.RequestSuspend(w.ctx, app, pr); err == nil {
		t.Error("a wait was recorded for revisable paused work")
	}
	if _, err := engine.RequestResume(w.ctx, app, pr); err == nil {
		t.Error("a go-on was recorded for revisable paused work")
	}
	if _, err := engine.RequestAbandon(w.ctx, app, engine.AbandonRequest{AccountID: account, ConversationID: conversation, TriggerEventID: "evt_bob", Reason: "stop", By: "par_bob"}); !errors.Is(err, engine.ErrNotYourWork) {
		t.Errorf("another principal's stop: %v, want ErrNotYourWork", err)
	}
	if _, err := engine.RequestReplan(w.ctx, app, engine.ReplanRequest{AccountID: account, ConversationID: conversation, TriggerEventID: "evt_bob_change", Words: "try 20:00", By: "par_bob"}); !errors.Is(err, engine.ErrNotYourWork) {
		t.Errorf("another principal's change: %v, want ErrNotYourWork", err)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_commands`); n != 0 {
		t.Fatalf("%d commands were recorded before the starter's change, want none", n)
	}
	first, err := engine.RequestReplan(w.ctx, app, engine.ReplanRequest{AccountID: account, ConversationID: conversation, TriggerEventID: "evt_change", Words: "try 20:00", By: w.starter()})
	if err != nil || !first.Created || first.RunID != run {
		t.Fatalf("the starter's change of revisable paused work: %+v %v", first, err)
	}
	if _, err := engine.RequestReplan(w.ctx, app, engine.ReplanRequest{AccountID: account, ConversationID: conversation, TriggerEventID: "evt_change_again", Words: "try 21:00", By: w.starter(), RunID: run}); !errors.Is(err, engine.ErrNothingToChange) {
		t.Errorf("a second change while the first is pending: %v, want ErrNothingToChange", err)
	}
	if got := w.str(`SELECT string_agg(kind || '/' || status, ',') FROM robotelos_engine_commands`); got != "REPLAN/PENDING" {
		t.Errorf("commands %s, want one pending REPLAN", got)
	}
	if got := w.str(`SELECT status || '/' || revisable::text FROM robotelos_engine_runs`); got != "PAUSED/true" {
		t.Errorf("the run is %s, want PAUSED/true until an engine takes the change up", got)
	}
}

// (f, g) The same stop is delivered twice, and the process dies after the report was posted and before its result was recorded: one
// command, one report, and the run ends as cancelled.
func TestACancelOfPausedWorkDeliveredTwiceAndCrashedIsReportedOnce(t *testing.T) {
	w, pk := pausedWithoutEngine(t)
	app := w.appDB()
	account, conversation := w.ids()
	req := engine.AbandonRequest{AccountID: account, ConversationID: conversation, TriggerEventID: "evt_forget", Reason: "never mind", By: w.starter()}
	first, err := engine.RequestAbandon(w.ctx, app, req)
	if err != nil || !first.Created {
		t.Fatalf("%+v %v", first, err)
	}
	if second, err := engine.RequestAbandon(w.ctx, app, req); err != nil || second.Created || second.CommandID != first.CommandID {
		t.Errorf("the same message names the same command: %+v %v", second, err)
	}
	if got := w.str(`SELECT status FROM robotelos_engine_runs`); got != "PAUSED" {
		t.Errorf("recording the stop changes no run: %s", got)
	}
	a := w.start(w.engine("engine-A", crashAt("r/abandon/", true)))
	w.crashed(a)
	w.start(w.engine("engine-B", engine.Hooks{}))
	w.eventually("the run to end as cancelled", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED'`) == 1
	})
	if n := w.saidTimes(nil, "Stopped"); n != 1 {
		t.Errorf("the report is in the conversation %d times, want once", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_commands`); n != 1 {
		t.Errorf("%d commands, want 1", n)
	}
	if pk.askedFor(2) != 1 || pk.askedFor(3) != 1 {
		t.Errorf("nothing is sent again: two %d, three %d", pk.askedFor(2), pk.askedFor(3))
	}
}

// pausedWithoutEngine is refusedAndPaused with the engine stopped once the run has paused, so that a test decides when one runs again.
func pausedWithoutEngine(t *testing.T) (*world, *pickyRestaurant) {
	t.Helper()
	w, pk, _ := tableWorld(t, func(r *Restaurant) *pickyRestaurant {
		return &pickyRestaurant{Restaurant: r, refuse: map[int]bool{2: true, 3: true}}
	})
	ctx, stop := context.WithCancel(w.ctx)
	e := w.engine("engine-0", engine.Hooks{})
	done := make(chan struct{})
	go func() { _ = e.Run(ctx); close(done) }()
	c := w.converse()
	c.say(askTable, "could not")
	w.eventually("the run to pause", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED'`) == 1
	})
	stop()
	<-done
	return w, pk
}

// (b, l) The outcome of the reservation is not known and the run paused. The person cancels: the Operation stays UNKNOWN, it is not sent
// again, the provider is asked for evidence at most once more, and the report says that it may have been done. The run was RUNNING when
// the stop was recorded and paused before the engine applied it: what counts is the state in which it was applied.
func TestAPausedRunWithAnUnknownOutcomeCanBeCancelledAndKeepsTheUnknown(t *testing.T) {
	o := obstest.New(t)
	w := plannerWorld(t, ReserveAnswer)
	w.telemetry = o.Providers
	w.catalog = notRetrySafe(t)
	w.interp.On("Book a table for two at 19:00", InterpretWork).On("Forget it", InterpretCancel)
	pk := &pickyRestaurant{Restaurant: w.rest, fail: map[int]bool{2: true}}
	lookups := &countingLookups{Provider: pk}
	w.providers = map[string]engine.Provider{"restaurant.reserve": lookups, "taxi.book": w.taxi}
	// The first process dies after the reservation was sent: its outcome is not known, and nobody is looking at the run.
	a := w.start(w.engine("engine-A", crashAt("c/", true)))
	c := w.converse()
	c.say("Book a table for two at 19:00", "On it")
	w.crashed(a)
	// The person asks to stop while the run is still RUNNING; then, before any engine applies it, the run pauses on the unknown outcome
	// (as a process that reconciled it without seeing the command would have left it).
	c.send("Forget it")
	w.eventually("the wish to stop to be recorded", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_commands WHERE kind = 'ABANDON' AND status = 'PENDING'`) == 1
	})
	if _, err := w.admin.ExecContext(w.ctx, `UPDATE robotelos_engine_operations SET state = 'UNKNOWN' WHERE op_key LIKE 'c/%'`); err != nil {
		t.Fatal(err)
	}
	if _, err := w.admin.ExecContext(w.ctx, `UPDATE robotelos_engine_runs SET status = 'PAUSED', pause_reason = 'unknown outcome', wake_at = NULL, owner = '', lease_until = NULL`); err != nil {
		t.Fatal(err)
	}
	before := lookups.n.Load()
	w.start(w.engine("engine-B", engine.Hooks{}))
	said := c.hear("Stopped")
	if !strings.Contains(said[len(said)-1], "May have been done") {
		t.Errorf("the person must be told that it may have been done: %q", said)
	}
	w.eventually("the run to end as cancelled", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED'`) == 1
	})
	if got := w.str(`SELECT state FROM robotelos_engine_operations WHERE op_key LIKE 'c/%'`); got != "UNKNOWN" {
		t.Errorf("the reservation is %s, want it to stay UNKNOWN", got)
	}
	if pk.askedFor(2) != 1 {
		t.Errorf("the reservation that may have worked was sent %d times, want once", pk.askedFor(2))
	}
	if n := lookups.n.Load() - before; n > 1 {
		t.Errorf("the provider was asked for evidence %d times after the stop, want at most once", n)
	}
	if got := w.str(`SELECT payload::jsonb ->> 'was_paused' FROM robotelos_engine_commands`); got != "true" {
		t.Errorf("the command does not say the run was paused when it was applied: %q", got)
	}
	if got := w.str(`SELECT status FROM robotelos_goals`); got != "ABANDONED" {
		t.Errorf("goal status %s", got)
	}
	var uncertain []any
	for _, r := range w.narr.Requests() {
		for _, f := range r.Facts {
			if f.Kind == narrator.KindWorkCancelled {
				uncertain, _ = f.Data["uncertain"].([]any)
			}
		}
	}
	if len(uncertain) != 1 {
		t.Errorf("the report names %d uncertain effects, want 1: %v", len(uncertain), uncertain)
	}
	if n := w.saidTimes(said, "Stopped"); n != 1 {
		t.Errorf("the person is told once: %d", n)
	}
	if n := o.Count("robotelos.engine.runs", "robotelos.outcome", "paused"); n != 0 {
		t.Errorf("the cancel of an unknown outcome counted %d more pauses, want none", n)
	}
	if n := o.Count("robotelos.engine.runs", "robotelos.outcome", "cancelled"); n != 1 {
		t.Errorf("the cancelled run is counted %d times, want once", n)
	}
}

// (c) Five pieces of work of one conversation stopped after refusals, and a sixth request is still started: there is no limit of open
// work (ADR 0065 decision 6). The interpreter is told about the five, and one of them is cancelled by words.
func TestManyPiecesOfPausedWorkAreToldAndOneIsCancelled(t *testing.T) {
	w := plannerWorld(t, TableForTwoOrThree)
	pk := &pickyRestaurant{Restaurant: w.rest, refuse: map[int]bool{2: true, 3: true}}
	w.providers = map[string]engine.Provider{"restaurant.reserve": pk, "taxi.book": w.taxi}
	w.interp.On(askTable, InterpretWork).On("Forget the first one", InterpretCancel)
	w.chooser.On("Forget the first one", "g1")
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	const paused = 5
	for i := range paused {
		c.say(askTable, "could not")
		want := i + 1
		w.eventually("the run to pause", func() bool {
			return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED'`) == want
		})
	}
	c.say(askTable, "could not")
	w.eventually("the sixth run to pause", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED'`) == paused+1
	})
	// While the five are revisable (robotelos/robotelos#293) the interpreter is told about them as open work, each of which the person
	// can change by describing it (robotelos/robotelos#855), not as stopped work.
	if works, stopped := w.interp.OpenWorks(), w.interp.OpenStopped(); len(works) == 0 || len(stopped) == 0 || len(works[len(works)-1]) != paused || len(stopped[len(stopped)-1]) != 0 {
		t.Errorf("revisable paused work is open work and nothing stopped: works %v, stopped %v", works, stopped)
	}
	// Not revisable, as a run paused before the mark existed: only a stop is about them, and the interpreter is told about all six.
	w.notRevisable()
	c.send("Forget the first one")
	c.hear("Stopped")
	if seen := w.interp.OpenStopped(); len(seen) == 0 || len(seen[len(seen)-1]) != paused+1 {
		t.Errorf("the interpreter was not told about the %d pieces of paused work: %v", paused+1, seen)
	}
	w.eventually("one run to end as cancelled", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED'`) == 1
	})
	if n := w.count(`SELECT count(*) FROM robotelos_engine_runs`); n != paused+1 {
		t.Errorf("%d runs, want %d: a stop starts no work", n, paused+1)
	}
}

// (j) A run that paused after its goal was achieved (its report failed) is not open work: a stop finds nothing, and a stop recorded for
// it anyway is rejected by the engine without a report, and the run stays as it is.
func TestAPausedRunWhoseGoalIsAchievedIsNotOffered(t *testing.T) {
	w, _ := pausedWithoutEngine(t)
	if _, err := w.admin.ExecContext(w.ctx, `UPDATE robotelos_goals SET status = 'ACHIEVED'`); err != nil {
		t.Fatal(err)
	}
	account, conversation := w.ids()
	items, err := engine.OpenWorkItems(w.ctx, w.appDB(), account, conversation, engine.Owner{})
	if err != nil || len(items) != 0 {
		t.Errorf("open work %+v %v, want none", items, err)
	}
	if _, err := engine.RequestAbandon(w.ctx, w.appDB(), engine.AbandonRequest{AccountID: account, ConversationID: conversation, TriggerEventID: "evt_x", By: w.starter()}); !errors.Is(err, engine.ErrNothingToCancel) {
		t.Errorf("a stop of finished work: %v, want ErrNothingToCancel", err)
	}
	run := w.str(`SELECT run_id FROM robotelos_engine_runs`)
	if _, err := w.admin.ExecContext(w.ctx, `INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind, reason) VALUES ('cmd_late', $1, $2, $3, 'ABANDON', 'stop')`, account, conversation, run); err != nil {
		t.Fatal(err)
	}
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.eventually("the command to be rejected", func() bool {
		return w.str(`SELECT status FROM robotelos_engine_commands`) == "REJECTED"
	})
	time.Sleep(300 * time.Millisecond)
	if got := w.str(`SELECT status FROM robotelos_engine_runs`); got != "PAUSED" {
		t.Errorf("the run is %s, want it to stay PAUSED", got)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'r/cancel/%' OR op_key LIKE 'r/abandon/%'`); n != 0 {
		t.Errorf("%d reports for a stop of a paused run that came too late, want none", n)
	}
}

// (k) A paused run is never spun on: a stop that cannot be applied (here a reason the goal does not take) is tried again after a pause,
// and a stop that was applied before leaves a second, pending one alone.
func TestAPausedRunIsNotSpunOn(t *testing.T) {
	w, _ := pausedWithoutEngine(t)
	account, conversation := w.ids()
	run := w.str(`SELECT run_id FROM robotelos_engine_runs`)
	if _, err := w.admin.ExecContext(w.ctx, `INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind, reason) VALUES ('cmd_long', $1, $2, $3, 'ABANDON', $4)`,
		account, conversation, run, strings.Repeat("x", 501)); err != nil {
		t.Fatal(err)
	}
	epoch := w.count(`SELECT epoch FROM robotelos_engine_runs`)
	w.start(w.engine("engine-1", engine.Hooks{}))
	time.Sleep(2 * time.Second)
	if n := w.count(`SELECT epoch FROM robotelos_engine_runs`) - epoch; n < 1 || n > 4 {
		t.Errorf("the run was claimed %d times in two seconds: want a few tries, not a spin", n)
	}

	w2, _ := pausedWithoutEngine(t)
	account, conversation = w2.ids()
	run = w2.str(`SELECT run_id FROM robotelos_engine_runs`)
	for _, c := range []struct{ id, status string }{{"cmd_old", "APPLIED"}, {"cmd_new", "PENDING"}} {
		if _, err := w2.admin.ExecContext(w2.ctx, `INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind, reason, status) VALUES ($1, $2, $3, $4, 'ABANDON', 'stop', $5)`,
			c.id, account, conversation, run, c.status); err != nil {
			t.Fatal(err)
		}
	}
	epoch = w2.count(`SELECT epoch FROM robotelos_engine_runs`)
	w2.start(w2.engine("engine-1", engine.Hooks{}))
	time.Sleep(1 * time.Second)
	if n := w2.count(`SELECT epoch FROM robotelos_engine_runs`) - epoch; n != 0 {
		t.Errorf("a paused run whose stop was applied before was claimed %d times", n)
	}
}

// (i) A ReAct run that paused can be cancelled too.
func TestAPausedReactRunCanBeCancelled(t *testing.T) {
	w := newWorld(t)
	mock := w.mcpMock()
	w.agents = &fakeAgents{agent: reactAgentWithLimit(0, echoTool)}
	sm := &sequenceStepModel{answers: []func(engine.StepRequest) engine.StepResult{says(budgetAnswer)}}
	w.start(w.reactEngine("engine-1", engine.Hooks{}, sm, mock.withTools))
	runID, convID := w.submitReact("Echo pong-42.")
	w.eventually("the run to pause", func() bool { return w.runStatus(runID) == "PAUSED" })
	by := w.str(`SELECT coalesce((request::jsonb)->'origin'->>'Subject', '') FROM robotelos_engine_runs WHERE run_id = $1`, runID)
	account := w.str(`SELECT account_id FROM robotelos_engine_runs WHERE run_id = $1`, runID)
	if _, err := engine.RequestAbandon(w.ctx, w.appDB(), engine.AbandonRequest{AccountID: account, ConversationID: convID, TriggerEventID: "evt_stop", Reason: "stop", By: by}); err != nil {
		t.Fatal(err)
	}
	w.eventually("the run to end as cancelled", func() bool { return w.runStatus(runID) == "CANCELLED" })
	if n := len(sm.Requests()); n != 0 {
		t.Errorf("the model was asked %d times, want never", n)
	}
}
