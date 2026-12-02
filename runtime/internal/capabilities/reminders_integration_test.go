//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package capabilities_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/capabilities"
	"github.com/robotelos/robotelos/runtime/internal/engine"
	"github.com/robotelos/robotelos/runtime/internal/pgtest"
)

const migrationsDir = "../../../db/migrations"

func reminders(t *testing.T) (*capabilities.Reminders, pgtest.Schema) {
	t.Helper()
	sch := pgtest.NewSchema(t, pgtest.BaseURL(t), migrationsDir)
	r, err := capabilities.NewReminders(pgtest.OpenDB(t, sch.Engine, 4), "Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	return r, sch
}

func call(key, input string) engine.Call {
	return engine.Call{RunID: "run_1", OpKey: "c/remind", Capability: capabilities.ReminderCreate, AccountID: "acct_1", IdempotencyKey: key, Input: json.RawMessage(input), Attempt: 1}
}

const input = `{"text":"Call Anna","at":"2026-11-17T09:00:00"}`

func TestAReminderIsCreatedOnceWhateverTheNumberOfAttempts(t *testing.T) {
	r, sch := reminders(t)
	admin := pgtest.OpenDB(t, sch.Admin, 2)
	ctx := context.Background()
	first, err := r.Invoke(ctx, call("run_1/c/remind", input))
	if err != nil {
		t.Fatal(err)
	}
	again, err := r.Invoke(ctx, call("run_1/c/remind", input))
	if err != nil || string(again) != string(first) {
		t.Fatalf("the same key must give the same result: %s vs %s (%v)", first, again, err)
	}
	var n int
	if err := admin.QueryRow(`SELECT count(*) FROM robotelos_reminders`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("%d reminders, want exactly 1 (%v)", n, err)
	}
	var res struct {
		Status     string `json:"status"`
		ReminderID string `json:"reminder_id"`
	}
	if err := json.Unmarshal(first, &res); err != nil || res.Status != "created" || res.ReminderID == "" {
		t.Errorf("the result must say what the outcome reads: %s", first)
	}
	// A different request is a different reminder.
	if _, err := r.Invoke(ctx, call("run_2/c/remind", input)); err != nil {
		t.Fatal(err)
	}
	if err := admin.QueryRow(`SELECT count(*) FROM robotelos_reminders`).Scan(&n); err != nil || n != 2 {
		t.Errorf("%d reminders, want 2", n)
	}
}

func TestTheLocalTimeIsTheTimeOfTheAccountsZone(t *testing.T) {
	r, sch := reminders(t)
	admin := pgtest.OpenDB(t, sch.Admin, 2)
	if _, err := r.Invoke(context.Background(), call("k", input)); err != nil {
		t.Fatal(err)
	}
	var at time.Time
	var account, zone string
	if err := admin.QueryRow(`SELECT remind_at, account_id, zone FROM robotelos_reminders`).Scan(&at, &account, &zone); err != nil {
		t.Fatal(err)
	}
	if !at.Equal(time.Date(2026, 11, 17, 8, 0, 0, 0, time.UTC)) || account != "acct_1" || zone != "Europe/Berlin" {
		t.Errorf("09:00 in Berlin in November is 08:00 UTC: %v %s %s", at, account, zone)
	}
}

// After a crash with an unknown outcome the engine asks the provider whether the effect
// happened: the answer comes from the key, not from sending again.
func TestLookupAnswersFromTheKey(t *testing.T) {
	r, _ := reminders(t)
	ctx := context.Background()
	if _, found, err := r.Lookup(ctx, call("k", input)); err != nil || found {
		t.Fatalf("before the call: found %v, %v", found, err)
	}
	made, err := r.Invoke(ctx, call("k", input))
	if err != nil {
		t.Fatal(err)
	}
	got, found, err := r.Lookup(ctx, call("k", input))
	if err != nil || !found || string(got) != string(made) {
		t.Errorf("after the call: %s found %v (%v), want %s", got, found, err, made)
	}
}

func TestAnInputThatBreaksTheContractIsRefusedNotStored(t *testing.T) {
	r, sch := reminders(t)
	admin := pgtest.OpenDB(t, sch.Admin, 2)
	for name, bad := range map[string]string{
		"no time":            `{"text":"x"}`,
		"a time with a zone": `{"text":"x","at":"2026-11-17T09:00:00+01:00"}`,
		"an unknown field":   `{"text":"x","at":"2026-11-17T09:00:00","vip":true}`,
		"not json":           `{`,
	} {
		if _, err := r.Invoke(context.Background(), call("k-"+name, bad)); err == nil {
			t.Errorf("%s: must be refused", name)
		}
	}
	var n int
	if err := admin.QueryRow(`SELECT count(*) FROM robotelos_reminders`).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d reminders stored from refused calls", n)
	}
	if _, err := capabilities.NewReminders(pgtest.OpenDB(t, sch.Engine, 1), "Mars/Olympus"); err == nil {
		t.Error("an unknown zone must be refused when the provider is built")
	}
}
