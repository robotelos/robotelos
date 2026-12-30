//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package capabilities_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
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
		{ID: "std_1", AgentID: "concierge", AccountID: "acct_1", ConversationID: "conv_1", Text: "Tell me the camera price", Every: time.Hour, Until: time.Now().Add(24 * time.Hour), Origin: engine.Origin{Principal: "par_ann"}},
		{ID: "std_2", AgentID: "concierge", AccountID: "acct_1", ConversationID: "conv_1", Text: "Tell me the lens price", Every: time.Hour, Until: time.Now().Add(24 * time.Hour), Origin: engine.Origin{Principal: "par_ann"}},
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
	return engine.Call{RunID: "run_1", Principal: "par_ann", OpKey: "c/s", Capability: capability, AccountID: "acct_1", ConversationID: "conv_1", IdempotencyKey: key, Input: json.RawMessage(input), Attempt: 1}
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
	if err != nil || !strings.Contains(string(list), `"refs":["std_1","std_2"]`) {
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

// The provider marks what a person set up in another conversation; the engine tells it only where they read alone (robotelos/robotelos#597,
// robotelos/robotelos#993; engine/private_integration_test.go).
func TestTheScheduleListMarksWhatWasSetUpElsewhere(t *testing.T) {
	sch := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	app, eng := pgtest.OpenDB(t, sch.App, 2), pgtest.OpenDB(t, sch.Engine, 4)
	for _, s := range []engine.Standing{
		{ID: "std_here", AgentID: "concierge", AccountID: "acct_1", ConversationID: "conv_1", Text: "Remind me to take out the bins", Every: time.Hour, Until: time.Now().Add(24 * time.Hour), Origin: engine.Origin{Principal: "par_ann"}},
		{ID: "std_there", AgentID: "concierge", AccountID: "acct_1", ConversationID: "conv_2", Text: "Watch for a cancellation at the dentist", Every: time.Hour, Until: time.Now().Add(24 * time.Hour), Origin: engine.Origin{Principal: "par_ann"}},
	} {
		if _, err := engine.Stand(context.Background(), app, s); err != nil {
			t.Fatal(err)
		}
	}
	s, err := capabilities.NewSchedules(eng)
	if err != nil {
		t.Fatal(err)
	}
	c := scheduleCall(capabilities.ScheduleList, "l", `{}`)
	c.Principal = "par_ann"
	raw, err := s.Invoke(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	def, _ := capabilities.Registry().Lookup(capabilities.ScheduleList)
	for _, w := range []struct {
		alone            bool
		count, elsewhere int
		refs             []string
	}{{true, 2, 0, []string{"std_here", "std_there"}}, {false, 1, 1, []string{"std_here"}}} {
		out, err := def.Private.Told(raw, w.alone)
		var got struct {
			Count     int      `json:"count"`
			Elsewhere int      `json:"elsewhere_count"`
			Refs      []string `json:"refs"`
		}
		if err == nil {
			err = json.Unmarshal(out, &got)
		}
		slices.Sort(got.Refs)
		if err != nil || got.Count != w.count || got.Elsewhere != w.elsewhere || !slices.Equal(got.Refs, w.refs) || strings.Contains(string(out), "dentist") != w.alone {
			t.Errorf("alone %v: %s (%v)", w.alone, out, err)
		}
	}
}
