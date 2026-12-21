//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"errors"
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
	s := Standing{ID: id, AccountID: "acct_1", ConversationID: "conv_1", Text: text, Every: time.Hour, Until: time.Now().Add(24 * time.Hour)}
	if tune != nil {
		tune(&s)
	}
	if _, err := Stand(r.ctx, r.app, s); err != nil {
		r.t.Fatal(err)
	}
}

func (r *manageRig) change(words, action string, more int, key string) (string, error) {
	return ChangeStanding(r.ctx, r.eng, StandingChange{Account: "acct_1", Conversation: "conv_1", Words: words, Action: action, More: more, Key: key})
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
	if _, err := scheduleStep(sql.NullInt64{}, nil); err == nil {
		t.Error("a schedule without a period stepped")
	}
	if _, err := scheduleStep(sql.NullInt64{}, []byte(`{`)); err == nil {
		t.Error("a calendar that cannot be read stepped")
	}
	step, err := scheduleStep(sql.NullInt64{Int64: 60, Valid: true}, nil)
	if err != nil || !step(time.Unix(0, 0)).Equal(time.Unix(60, 0)) {
		t.Errorf("a period of a minute: %v", err)
	}
}
