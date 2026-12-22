//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package capabilities_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

func schedules(t *testing.T) *capabilities.Schedules {
	t.Helper()
	sch := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	for _, s := range []engine.Standing{
		{ID: "std_1", AccountID: "acct_1", ConversationID: "conv_1", Text: "Tell me the camera price", Every: time.Hour, Until: time.Now().Add(24 * time.Hour)},
		{ID: "std_2", AccountID: "acct_1", ConversationID: "conv_1", Text: "Tell me the lens price", Every: time.Hour, Until: time.Now().Add(24 * time.Hour)},
	} {
		if _, err := engine.Stand(context.Background(), pgtest.OpenDB(t, sch.App, 2), s); err != nil {
			t.Fatal(err)
		}
	}
	s, err := capabilities.NewSchedules(pgtest.OpenDB(t, sch.Engine, 4))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func scheduleCall(capability, key, input string) engine.Call {
	return engine.Call{RunID: "run_1", OpKey: "c/s", Capability: capability, AccountID: "acct_1", ConversationID: "conv_1", IdempotencyKey: key, Input: json.RawMessage(input), Attempt: 1}
}

// The provider lists, changes once by the key of the call, refuses a change that names no schedule or several, and finds a change in
// doubt by its key.
func TestTheScheduleProviderChangesOnceAndRefusesWhatNamesNoSchedule(t *testing.T) {
	s := schedules(t)
	ctx := context.Background()
	if _, err := capabilities.NewSchedules(nil); err == nil {
		t.Error("a provider without a database was built")
	}
	list, err := s.Invoke(ctx, scheduleCall(capabilities.ScheduleList, "l1", `{}`))
	if err != nil || !strings.Contains(string(list), `"count":2`) {
		t.Fatalf("list: %s %v", list, err)
	}
	if got, found, err := s.Lookup(ctx, scheduleCall(capabilities.ScheduleList, "l1", `{}`)); got != nil || found || err != nil {
		t.Errorf("a list has no effect to find: %s %v %v", got, found, err)
	}
	if _, found, err := s.Lookup(ctx, scheduleCall(capabilities.SchedulePause, "p1", `{"task":"camera"}`)); found || err != nil {
		t.Errorf("a change not made was found: %v %v", found, err)
	}
	paused, err := s.Invoke(ctx, scheduleCall(capabilities.SchedulePause, "p1", `{"task":"camera"}`))
	if err != nil || string(paused) != `{"status":"paused"}` {
		t.Fatalf("pause: %s %v", paused, err)
	}
	if got, found, err := s.Lookup(ctx, scheduleCall(capabilities.SchedulePause, "p1", `{"task":"camera"}`)); !found || err != nil || string(got) != `{"status":"paused"}` {
		t.Errorf("the change in doubt: %s %v %v", got, found, err)
	}
	if _, err := s.Invoke(ctx, scheduleCall(capabilities.SchedulePause, "p2", `{"task":"price"}`)); !errors.Is(err, engine.ErrRefused) {
		t.Errorf("two schedules named: %v, want refused", err)
	}
	if _, err := s.Invoke(ctx, scheduleCall(capabilities.ScheduleEnd, "e1", `{"task":"weather"}`)); !errors.Is(err, engine.ErrRefused) {
		t.Errorf("no schedule named: %v, want refused", err)
	}
	if ended, err := s.Invoke(ctx, scheduleCall(capabilities.ScheduleEnd, "e2", `{"task":"lens"}`)); err != nil || string(ended) != `{"status":"ended"}` {
		t.Errorf("end: %s %v", ended, err)
	}
	if resumed, err := s.Invoke(ctx, scheduleCall(capabilities.ScheduleResume, "r1", `{"task":"camera"}`)); err != nil || string(resumed) != `{"status":"active"}` {
		t.Errorf("resume: %s %v", resumed, err)
	}
	if _, err := s.Invoke(ctx, scheduleCall("reminder.create", "x", `{}`)); err == nil {
		t.Error("a capability that is no schedule was run")
	}
	if _, err := s.Invoke(ctx, scheduleCall(capabilities.SchedulePause, "x", `{"task":7}`)); err == nil {
		t.Error("an input that breaks the contract was run")
	}
}

// What a person set up in another conversation is told only where they read alone, in work they started: with others in the conversation,
// with nobody known, or in a round of a schedule, it is counted (robotelos/robotelos#597).
func TestTheScheduleListTellsWhatWasSetUpElsewhereOnlyToThePersonAlone(t *testing.T) {
	sch := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	app, eng := pgtest.OpenDB(t, sch.App, 2), pgtest.OpenDB(t, sch.Engine, 4)
	for _, s := range []engine.Standing{
		{ID: "std_here", AccountID: "acct_1", ConversationID: "conv_1", Text: "Remind me to take out the bins", Every: time.Hour, Until: time.Now().Add(24 * time.Hour), Origin: engine.Origin{Subject: "par_ann"}},
		{ID: "std_there", AccountID: "acct_1", ConversationID: "conv_2", Text: "Watch for a cancellation at the dentist", Every: time.Hour, Until: time.Now().Add(24 * time.Hour), Origin: engine.Origin{Subject: "par_ann"}},
	} {
		if _, err := engine.Stand(context.Background(), app, s); err != nil {
			t.Fatal(err)
		}
	}
	list := func(people []string, err error, run string) (told bool, counted float64) {
		t.Helper()
		s, e := capabilities.NewSchedules(eng)
		if e != nil {
			t.Fatal(e)
		}
		s.WithPeople(func(context.Context, string, string) ([]string, error) { return people, err })
		c := scheduleCall(capabilities.ScheduleList, "l", `{}`)
		c.Subject, c.RunID = "par_ann", run
		out, e := s.Invoke(context.Background(), c)
		if e != nil {
			if err == nil {
				t.Fatal(e)
			}
			return false, -1
		}
		var got map[string]any
		_ = json.Unmarshal(out, &got)
		n, _ := got["elsewhere_count"].(float64)
		return strings.Contains(string(out), "dentist"), n
	}
	if told, n := list([]string{"par_ann"}, nil, "run_1"); !told || n != 0 {
		t.Errorf("Ann alone: told %v, counted %v", told, n)
	}
	for name, people := range map[string][]string{"with Bob": {"par_ann", "par_bob"}, "Bob alone": {"par_bob"}, "nobody": nil} {
		if told, n := list(people, nil, "run_1"); told || n != 1 {
			t.Errorf("%s: told %v, counted %v; want counted only", name, told, n)
		}
	}
	if told, _ := list(nil, errors.New("store down"), "run_1"); told {
		t.Error("told although the people could not be read")
	}
	// A round of a schedule runs unattended: what it says is not an answer to the person.
	if _, err := pgtest.OpenDB(t, sch.Admin, 1).ExecContext(context.Background(), `
		INSERT INTO robotelos_standing_slots (standing_id, slot, account_id, due_at, decision, run_id) VALUES ('std_here', 1, 'acct_1', now(), 'SPAWNED', 'run_round')`); err != nil {
		t.Fatal(err)
	}
	if told, n := list([]string{"par_ann"}, nil, "run_round"); told || n != 1 {
		t.Errorf("in a round: told %v, counted %v; want counted only", told, n)
	}
}
