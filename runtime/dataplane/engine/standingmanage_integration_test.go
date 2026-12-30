//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// The changes a person makes to their schedules in words (robotelos/robotelos#829), at the level of the ledger: every refusal, the
// idempotency of a repeated call, and a resume after the budget.

type manageRig struct {
	t     *testing.T
	ctx   context.Context
	app   *sql.DB
	eng   *sql.DB
	admin *sql.DB
}

func newManageRig(t *testing.T) *manageRig {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	sch := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	return &manageRig{t: t, ctx: ctx, app: pgtest.OpenDB(t, sch.App, 2), eng: pgtest.OpenDB(t, sch.Engine, 2), admin: pgtest.OpenDB(t, sch.Admin, 2)}
}

func (r *manageRig) stand(id, text string, tune func(*Standing)) {
	r.t.Helper()
	s := Standing{ID: id, AgentID: "agent", Origin: Origin{Subject: "par_test"}, AccountID: "acct_1", ConversationID: "conv_1", Text: text, Every: time.Hour, Until: time.Now().Add(24 * time.Hour)}
	if tune != nil {
		tune(&s)
	}
	if _, err := Stand(r.ctx, r.app, s); err != nil {
		r.t.Fatal(err)
	}
}

func (r *manageRig) change(words, action string, more int, key string) (string, error) {
	return ChangeStanding(r.ctx, r.eng, StandingChange{Account: "acct_1", Conversation: "conv_1", Subject: "par_test", Words: words, Action: action, More: more, Key: key})
}

func TestChangeStandingRefusesWhatItCannotDo(t *testing.T) {
	r := newManageRig(t)
	r.stand("std_price", "Tell me the camera price", nil)
	r.stand("std_price2", "Tell me the lens price", nil)
	for name, c := range map[string]StandingChange{
		"no key":       {Account: "acct_1", Conversation: "conv_1", Action: StandingPause},
		"no account":   {Conversation: "conv_1", Action: StandingPause, Key: "k"},
		"no such verb": {Account: "acct_1", Conversation: "conv_1", Action: "rename", Key: "k"},
		"too many":     {Account: "acct_1", Conversation: "conv_1", Action: StandingResume, More: 1001, Key: "k"},
		"negative":     {Account: "acct_1", Conversation: "conv_1", Action: StandingResume, More: -1, Key: "k"},
	} {
		if _, err := ChangeStanding(r.ctx, r.eng, c); err == nil {
			t.Errorf("%s: the change was made", name)
		}
	}
	if _, err := r.change("price", StandingPause, 0, "k1"); !errors.Is(err, ErrStandingAmbiguous) {
		t.Errorf("two matches: %v, want ambiguous", err)
	}
	if _, err := r.change("weather", StandingPause, 0, "k2"); !errors.Is(err, ErrStandingNotFound) {
		t.Errorf("no match: %v, want not found", err)
	}
	if got, err := r.change("camera", StandingEnd, 0, "k3"); err != nil || got != "ENDED" {
		t.Fatalf("end: %q %v", got, err)
	}
	if _, err := r.change("camera", StandingResume, 0, "k4"); !errors.Is(err, ErrStandingEnded) {
		t.Errorf("resume of an ended schedule: %v, want ended", err)
	}
	if _, err := r.change("camera", StandingPause, 0, "k5"); !errors.Is(err, ErrStandingNotFound) {
		t.Errorf("pause of an ended schedule: %v, want not found", err)
	}
}

func TestChangeStandingIsIdempotentByTheKeyOfTheCall(t *testing.T) {
	r := newManageRig(t)
	r.stand("std_permit", "Tell me the status of the permit", func(s *Standing) {
		s.Every, s.Calendar = 0, &Calendar{At: "07:00", Days: []time.Weekday{time.Monday}, Zone: "Europe/Berlin"}
		s.Until = time.Now().Add(9 * 24 * time.Hour) // a Monday comes before the end
	})
	if got, err := r.change("permit", StandingPause, 0, "p1"); err != nil || got != "PAUSED" {
		t.Fatalf("pause: %q %v", got, err)
	}
	if got, err := r.change("permit", StandingPause, 0, "p2"); err != nil || got != "PAUSED" {
		t.Fatalf("a second pause: %q %v", got, err)
	}
	if got, err := r.change("permit", StandingResume, 0, "r1"); err != nil || got != "ACTIVE" {
		t.Fatalf("resume: %q %v", got, err)
	}
	if got, err := r.change("permit", StandingResume, 0, "r1"); err != nil || got != "ACTIVE" {
		t.Fatalf("the same resume again: %q %v", got, err)
	}
	if got, found, err := LastStandingChange(r.ctx, r.eng, "acct_1", "r1"); err != nil || !found || got != "ACTIVE" {
		t.Errorf("the last change: %q %v %v", got, found, err)
	}
	if _, found, err := LastStandingChange(r.ctx, r.eng, "acct_1", "never"); err != nil || found {
		t.Errorf("a change never made: %v %v", found, err)
	}
	var next time.Time
	if err := r.admin.QueryRowContext(r.ctx, `SELECT next_slot_at FROM robotelos_standing_goals WHERE standing_id = 'std_permit'`).Scan(&next); err != nil {
		t.Fatal(err)
	}
	berlin, _ := time.LoadLocation("Europe/Berlin")
	if l := next.In(berlin); l.Weekday() != time.Monday || l.Format("15:04") != "07:00" || !next.After(time.Now()) {
		t.Errorf("the next round %v, want a Monday at 07:00 after now", l)
	}
	list, err := ListStanding(r.ctx, r.eng, "acct_1", "conv_1")
	if err != nil || len(list) != 1 || list[0].At != "07:00" || list[0].Zone != "Europe/Berlin" || len(list[0].Days) != 1 || list[0].Days[0] != "monday" {
		t.Errorf("listed %+v %v", list, err)
	}
}

// A schedule is listed with when its next round falls due and how its latest round went, in the schedule's own zone; a paused one has no
// next round.
func TestAListedScheduleSaysItsNextAndLastRound(t *testing.T) {
	r := newManageRig(t)
	r.stand("std_permit", "Check the permit status", func(s *Standing) {
		s.Every, s.Calendar = 0, &Calendar{At: "07:00", Days: []time.Weekday{time.Monday}, Zone: "Europe/Berlin"}
		s.Until = time.Now().Add(9 * 24 * time.Hour) // a Monday comes before the end
	})
	list, err := ListStanding(r.ctx, r.eng, "acct_1", "conv_1")
	if err != nil || len(list) != 1 || list[0].Last != nil || !strings.HasSuffix(list[0].Next, " 07:00") {
		t.Fatalf("before any round: %+v %v", list, err)
	}
	if _, err := r.admin.ExecContext(r.ctx, `INSERT INTO robotelos_standing_slots (standing_id, slot, account_id, due_at, decision)
		VALUES ('std_permit', 1, 'acct_1', '2026-12-14 06:00+00', 'SKIPPED_CATCHUP'), ('std_permit', 2, 'acct_1', '2026-12-21 06:00+00', 'SKIPPED_LATE')`); err != nil {
		t.Fatal(err)
	}
	list, err = ListStanding(r.ctx, r.eng, "acct_1", "conv_1")
	if err != nil || len(list) != 1 || list[0].Last == nil || *list[0].Last != (StandingRound{At: "2026-12-21 07:00", Outcome: "skipped", Why: "late"}) {
		t.Fatalf("after a late round: %+v %v", list, err)
	}
	if _, err := r.change("permit", StandingPause, 0, "p1"); err != nil {
		t.Fatal(err)
	}
	list, err = ListStanding(r.ctx, r.eng, "acct_1", "conv_1")
	if err != nil || len(list) != 1 || list[0].Next != "" || list[0].Last == nil {
		t.Errorf("paused: %+v %v", list, err)
	}
}

// A pause or an end stops the rounds to come; the change says whether a round is running now, which goes on unless the person cancels it.
func TestAChangeSaysWhetherARoundIsRunning(t *testing.T) {
	r := newManageRig(t)
	r.stand("std_brief", "Brief me on the week", nil)
	r.stand("std_watch", "Watch for a cancellation at the dentist", nil)
	r.stand("std_bills", "Tell me when a bill is due", nil)
	r.stand("std_order", "Order coffee when it runs out", nil)
	r.stand("std_lapsed", "Order tea when it runs out", nil)
	if _, err := r.admin.ExecContext(r.ctx, `
		INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request, status, fact_seq, lineage_root)
		VALUES ('run_brief_1', 'acct_1', 'conv_1', '{"text":"Brief me on the week"}', 'RUNNING', 0, 'conv_1'),
		       ('run_watch_1', 'acct_1', 'conv_1', '{"text":"Watch for a cancellation at the dentist"}', 'COMPLETED', 0, 'conv_1'),
		       ('run_bills_1', 'acct_1', 'conv_1', '{"text":"Tell me when a bill is due"}', 'PAUSED', 0, 'conv_1'),
		       ('run_order_1', 'acct_1', 'conv_1', '{"text":"Order coffee when it runs out"}', 'RUNNING', 0, 'conv_1'),
		       ('run_lapsed_1', 'acct_1', 'conv_1', '{"text":"Order tea when it runs out"}', 'RUNNING', 0, 'conv_1');
		INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, node_key, request, payload, asked, expires_at)
		VALUES ('wait_order', 'acct_1', 'conv_1', 'run_order_1', 'APPROVAL', 'await:order', '', '{}', 1, now() + interval '1 hour'),
		       ('wait_lapsed', 'acct_1', 'conv_1', 'run_lapsed_1', 'APPROVAL', 'await:order', '', '{}', 1, now() - interval '1 hour');
		INSERT INTO robotelos_standing_slots (standing_id, slot, account_id, due_at, decision, run_id)
		VALUES ('std_brief', 1, 'acct_1', now(), 'SPAWNED', 'run_brief_1'), ('std_watch', 1, 'acct_1', now(), 'SPAWNED', 'run_watch_1'),
		       ('std_bills', 1, 'acct_1', now(), 'SPAWNED', 'run_bills_1'), ('std_order', 1, 'acct_1', now(), 'SPAWNED', 'run_order_1'),
		       ('std_lapsed', 1, 'acct_1', now(), 'SPAWNED', 'run_lapsed_1')`); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ words, action, key, round string }{
		{"week", StandingPause, "k_brief", "running"},
		{"dentist", StandingEnd, "k_watch", ""},
		{"bill", StandingPause, "k_bills", "stopped"}, // it stopped by itself: nobody was asked anything
		{"coffee", StandingPause, "k_order", "waiting"},
		{"tea", StandingPause, "k_lapsed", "running"}, // its question lapsed
	} {
		if _, err := r.change(c.words, c.action, 0, c.key); err != nil {
			t.Fatal(err)
		}
		if got, err := StandingRoundOfChange(r.ctx, r.eng, "acct_1", c.key); err != nil || got != c.round {
			t.Errorf("%s %s: round %q %v, want %q", c.action, c.words, got, err, c.round)
		}
		list, err := ListStanding(r.ctx, r.eng, "acct_1", "conv_1")
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range list {
			if c.round != "" && strings.Contains(v.Task, c.words) && (v.Last == nil || v.Last.Outcome != c.round) {
				t.Errorf("the list says %+v for %s, and the change %q", v.Last, c.words, c.round)
			}
		}
	}
	if got, err := StandingRoundOfChange(r.ctx, r.eng, "acct_other", "k_brief"); err != nil || got != "" {
		t.Errorf("another account: %q %v", got, err)
	}
	// The same key on a newer change of another goal speaks for that goal.
	if _, err := r.admin.ExecContext(r.ctx, `UPDATE robotelos_standing_goals SET last_change_key = 'k_brief', updated_at = now() + interval '1 minute' WHERE standing_id = 'std_watch'`); err != nil {
		t.Fatal(err)
	}
	if got, err := StandingRoundOfChange(r.ctx, r.eng, "acct_1", "k_brief"); err != nil || got != "" {
		t.Errorf("a key reused by a newer change: %q %v, want the newer goal's", got, err)
	}
	if got, found, err := LastStandingChange(r.ctx, r.eng, "acct_1", "k_brief"); err != nil || !found || got != "ENDED" {
		t.Errorf("the last change of a reused key: %q %v %v, want the newer goal's", got, found, err)
	}
	var status string
	if err := r.admin.QueryRowContext(r.ctx, `SELECT status FROM robotelos_engine_runs WHERE run_id = 'run_brief_1'`).Scan(&status); err != nil || status != "RUNNING" {
		t.Errorf("the running round after the pause: %s %v, want it untouched", status, err)
	}
}

// What runs for a person is what they set up in any of their conversations, and what is set up in the conversation they ask in; never what
// another person set up elsewhere (robotelos/robotelos#597).
func TestAPersonSeesAndChangesTheirSchedulesFromAnyConversation(t *testing.T) {
	r := newManageRig(t)
	in := func(conv, subject string) func(*Standing) {
		return func(s *Standing) { s.ConversationID, s.Origin = conv, Origin{Subject: subject} }
	}
	r.stand("std_brief", "Give me the weekly briefing", in("conv_1", "par_ann"))
	r.stand("std_dentist", "Watch for a cancellation at the dentist", in("conv_2", "par_ann"))
	r.stand("std_plants", "Remind me to water the plants", in("conv_3", "par_bob"))
	tasks := func(conv, subject string) string {
		t.Helper()
		list, err := ListStandingFor(r.ctx, r.eng, "acct_1", conv, subject)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, v := range list {
			out = append(out, fmt.Sprintf("%s/%v", strings.Fields(v.Task)[len(strings.Fields(v.Task))-1], v.Elsewhere))
		}
		return strings.Join(out, ",")
	}
	if got := tasks("conv_1", "par_ann"); got != "briefing/false,dentist/true" {
		t.Errorf("Ann in the briefing's conversation: %s", got)
	}
	if got := tasks("conv_1", ""); got != "briefing/false" {
		t.Errorf("without a person: %s, want only the conversation's", got)
	}
	if got := tasks("conv_1", "par_bob"); got != "briefing/false,plants/true" {
		t.Errorf("Bob in Ann's conversation: %s, want the conversation's and his own", got)
	}
	change := func(conv, subject, words, key string) (string, error) {
		return ChangeStanding(r.ctx, r.eng, StandingChange{Account: "acct_1", Conversation: conv, Subject: subject, Words: words, Action: StandingPause, Key: key})
	}
	if got, err := change("conv_1", "par_ann", "dentist", "k1"); err != nil || got != "PAUSED" {
		t.Errorf("Ann pauses the dentist watch from another conversation: %q %v", got, err)
	}
	if _, err := change("conv_1", "par_ann", "plants", "k2"); !errors.Is(err, ErrStandingNotFound) {
		t.Errorf("Ann pauses Bob's plants: %v, want not found", err)
	}
	if _, err := change("conv_x", "par_ann", "", "k3"); !errors.Is(err, ErrStandingAmbiguous) {
		t.Errorf("no words with two schedules elsewhere: %v, want ambiguous", err)
	}
	var status string
	if err := r.admin.QueryRowContext(r.ctx, `SELECT status FROM robotelos_standing_goals WHERE standing_id = 'std_plants'`).Scan(&status); err != nil || status != "ACTIVE" {
		t.Errorf("Bob's plants: %s %v", status, err)
	}
	// In Ann's conversation Bob sees her briefing, but it is hers to change, as her approvals and answers are.
	if _, err := change("conv_1", "par_bob", "briefing", "k4"); !errors.Is(err, ErrStandingNotFound) {
		t.Errorf("Bob pauses Ann's briefing in her conversation: %v, want not found", err)
	}
	// Words that name one schedule of the conversation asked in name that one, though they also match one elsewhere.
	r.stand("std_brief_2", "Give me the weekly briefing for the office", in("conv_2", "par_ann"))
	if got, err := change("conv_1", "par_ann", "weekly briefing", "k5"); err != nil || got != "PAUSED" {
		t.Errorf("the briefing of this conversation: %q %v", got, err)
	}
	if _, err := change("conv_3", "par_ann", "weekly briefing", "k6"); !errors.Is(err, ErrStandingAmbiguous) {
		t.Errorf("from a third conversation both match: %v, want ambiguous", err)
	}
	if got, err := ChangeStanding(r.ctx, r.eng, StandingChange{Account: "acct_2", Conversation: "conv_9", Subject: "par_ann", Words: "dentist", Action: StandingEnd, Key: "k7"}); !errors.Is(err, ErrStandingNotFound) {
		t.Errorf("the same person in another account: %q %v, want not found", got, err)
	}
	// A goal named by its identifier is that goal, whatever its words match, and is changed only by the person whose it is.
	byRef := func(ref, action, key string) (string, error) {
		return ChangeStanding(r.ctx, r.eng, StandingChange{Account: "acct_1", Conversation: "conv_3", Subject: "par_ann", Ref: ref, Action: action, Key: key})
	}
	if got, err := byRef("std_brief_2", StandingPause, "k8"); err != nil || got != "PAUSED" {
		t.Errorf("one of two briefings by its identifier: %q %v", got, err)
	}
	if got, err := byRef("std_plants", StandingPause, "k9"); !errors.Is(err, ErrStandingNotFound) {
		t.Errorf("Bob's plants by their identifier: %q %v, want not found", got, err)
	}
	if got, err := byRef("std_brief_2", StandingEnd, "k10"); err != nil || got != "ENDED" {
		t.Errorf("the end by identifier: %q %v", got, err)
	}
	if got, err := byRef("std_brief_2", StandingResume, "k11"); !errors.Is(err, ErrStandingEnded) {
		t.Errorf("a resume of an ended one: %q %v, want ended", got, err)
	}
}

func TestARoundIsToldByItsSlotAndItsRun(t *testing.T) {
	for _, c := range []struct{ decision, run, outcome, why string }{
		{"SPAWNED", "RUNNING", "running", ""},
		{"SPAWNED", "COMPLETED", "done", ""},
		{"SPAWNED", "WAITING", "waiting", ""},
		{"SPAWNED", "PAUSED", "stopped", ""},
		{"SPAWNED", "CANCELLED", "cancelled", ""},
		{"SPAWNED", "", "unknown", ""},
		{"SKIPPED_CATCHUP", "", "skipped", "catch-up"},
		{"SKIPPED_LIMIT", "", "skipped", "limit"},
		{"SKIPPED_FAILED", "", "skipped", "failed"},
	} {
		if o, w := roundOutcome(c.decision, c.run); o != c.outcome || w != c.why {
			t.Errorf("%s/%s: %s %s, want %s %s", c.decision, c.run, o, w, c.outcome, c.why)
		}
	}
}

func TestAResumeAfterTheBudgetAddsTheRoundsOnce(t *testing.T) {
	r := newManageRig(t)
	r.stand("std_brief", "Brief me", func(s *Standing) { s.MaxSlots = 2 })
	if _, err := r.admin.ExecContext(r.ctx, `UPDATE robotelos_standing_goals SET status = 'PAUSED', end_reason = 'budget' WHERE standing_id = 'std_brief'`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.change("brief", StandingResume, 0, "b0"); !errors.Is(err, ErrStandingNeedsMore) {
		t.Errorf("resume without more rounds: %v, want the question for more", err)
	}
	for range 2 {
		if got, err := r.change("brief", StandingResume, 3, "b1"); err != nil || got != "ACTIVE" {
			t.Fatalf("resume with more rounds: %q %v", got, err)
		}
	}
	var maxSlots int
	if err := r.admin.QueryRowContext(r.ctx, `SELECT max_slots FROM robotelos_standing_goals WHERE standing_id = 'std_brief'`).Scan(&maxSlots); err != nil {
		t.Fatal(err)
	}
	if maxSlots != 5 {
		t.Errorf("budget %d, want 5: the rounds were added once", maxSlots)
	}
	list, err := ListStanding(r.ctx, r.eng, "acct_1", "conv_1")
	if err != nil || len(list) != 1 || list[0].Rounds != 5 || list[0].Every["unit"] != "hours" {
		t.Errorf("listed %+v %v", list, err)
	}
}

func TestScheduleStepNeedsAPeriodOrACalendar(t *testing.T) {
	if _, err := (&horizon{}).step(); err == nil {
		t.Error("a schedule without a period stepped")
	}
	if err := (&horizon{}).read([]byte(`{`), []byte(`[]`)); err == nil {
		t.Error("a calendar that cannot be read stepped")
	}
	step, err := (&horizon{every: sql.NullInt64{Int64: 60, Valid: true}}).step()
	if err != nil || !step(time.Unix(0, 0)).Equal(time.Unix(60, 0)) {
		t.Errorf("a period of a minute: %v", err)
	}
}

// A schedule from before owners were recorded goes on: its rounds are made, and it is changed from its own conversation as before
// (ADR 0065 decision 10).
func TestAScheduleFromBeforeOwnersGoesOn(t *testing.T) {
	r := newManageRig(t)
	r.stand("std_old", "Tell me the camera price", nil)
	if _, err := r.admin.ExecContext(r.ctx, `UPDATE robotelos_standing_goals
		SET request = jsonb_set(request::jsonb, '{origin,Subject}', '""'), next_slot_at = now() - interval '1 second'`); err != nil {
		t.Fatal(err)
	}
	e := &Engine{cfg: Config{DB: r.eng}}
	if spawned, err := e.SpawnDue(r.ctx); err != nil || !spawned {
		t.Fatalf("spawn: %v, %v", spawned, err)
	}
	var rounds, owned int
	if err := r.admin.QueryRowContext(r.ctx, `SELECT count(*), count(owner_principal) FROM robotelos_engine_runs`).Scan(&rounds, &owned); err != nil {
		t.Fatal(err)
	}
	if rounds != 1 || owned != 0 {
		t.Errorf("%d rounds, %d of them with an owner, want one round without", rounds, owned)
	}
	got, err := ChangeStanding(r.ctx, r.eng, StandingChange{Account: "acct_1", Conversation: "conv_1", Words: "camera", Action: StandingPause, Key: "k"})
	if err != nil || got != "PAUSED" {
		t.Errorf("pause: %q, %v", got, err)
	}
}

// A schedule that was ended just now is listed for the publisher from any conversation, so that it is told as ended (ADR 0064).
func TestAScheduleEndedJustNowIsListedForThePublisher(t *testing.T) {
	r := newManageRig(t)
	r.stand("std_gone", "Tell me the camera price", nil)
	if _, err := r.change("camera", StandingEnd, 0, "k"); err != nil {
		t.Fatal(err)
	}
	owner := Owner{Agent: "agent", Principal: "par_test"}
	for within, want := range map[time.Duration]int{0: 0, time.Hour: 1} {
		tx, err := r.eng.BeginTx(r.ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		got, err := listStanding(r.ctx, tx, "acct_1", "conv_elsewhere", "", owner, 0, within)
		_ = tx.Rollback()
		if err != nil || len(got) != want {
			t.Errorf("within %v: %d listed, %v, want %d", within, len(got), err, want)
		}
	}
}
