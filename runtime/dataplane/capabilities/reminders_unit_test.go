// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package capabilities

import (
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

func berlin(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skipf("no time zone data: %v", err)
	}
	return loc
}

func call(key, input string) engine.Call {
	return engine.Call{RunID: "run_1", OpKey: "c/remind", Capability: ReminderCreate, AccountID: "acct_1", IdempotencyKey: key, Input: json.RawMessage(input), Attempt: 1}
}

func TestPrepareTurnsAValidCallIntoOneRowNamedByItsKey(t *testing.T) {
	row, err := prepare(call("run_1/c/remind", `{"text":"Call Anna","at":"2026-11-17T09:00:00"}`), berlin(t))
	if err != nil {
		t.Fatal(err)
	}
	if row.account != "acct_1" || row.text != "Call Anna" || row.zone != "Europe/Berlin" {
		t.Errorf("%+v", row)
	}
	if !row.at.Equal(time.Date(2026, 11, 17, 8, 0, 0, 0, time.UTC)) {
		t.Errorf("09:00 in Berlin in November is 08:00 UTC, got %v", row.at)
	}
	again, _ := prepare(call("run_1/c/remind", `{"text":"Call Anna","at":"2026-11-17T09:00:00"}`), berlin(t))
	other, _ := prepare(call("run_2/c/remind", `{"text":"Call Anna","at":"2026-11-17T09:00:00"}`), berlin(t))
	if row.id != again.id || row.id == other.id || row.id[:4] != "rem_" {
		t.Errorf("the id is named by the key: %s %s %s", row.id, again.id, other.id)
	}
}

func TestPrepareRefusesWhatBreaksTheContractOrLacksWhoItIsFor(t *testing.T) {
	good := `{"text":"x","at":"2026-11-17T09:00:00"}`
	for name, c := range map[string]engine.Call{
		"no time":            call("k", `{"text":"x"}`),
		"a time with a zone": call("k", `{"text":"x","at":"2026-11-17T09:00:00+01:00"}`),
		"an unknown field":   call("k", `{"text":"x","at":"2026-11-17T09:00:00","vip":true}`),
		"an impossible date": call("k", `{"text":"x","at":"2026-02-30T09:00:00"}`),
		"not json":           call("k", `{`),
		"no key":             call("", good),
		"no account":         {Capability: ReminderCreate, IdempotencyKey: "k", Input: json.RawMessage(good)},
	} {
		if _, err := prepare(c, berlin(t)); err == nil {
			t.Errorf("%s: must be refused", name)
		}
	}
}

// A local time that does not exist (the clocks jump forward) or exists twice (they fall back)
// must give one definite instant, the same one every time.
func TestAnAmbiguousLocalTimeGivesTheSameInstantEveryTime(t *testing.T) {
	loc := berlin(t)
	for _, at := range []string{"2027-03-28T02:30:00", "2026-10-25T02:30:00"} {
		a, err := prepare(call("k", `{"text":"x","at":"`+at+`"}`), loc)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := prepare(call("k", `{"text":"x","at":"`+at+`"}`), loc)
		if !a.at.Equal(b.at) {
			t.Errorf("%s: not deterministic: %v %v", at, a.at, b.at)
		}
	}
}

func TestTheProviderIsRefusedWithoutADatabaseOrWithAnUnknownZone(t *testing.T) {
	if _, err := NewReminders(nil, "UTC"); err == nil {
		t.Error("a provider without a database must be refused")
	}
	if _, err := NewReminders(&sql.DB{}, "Mars/Olympus"); err == nil {
		t.Error("an unknown time zone must be refused when the provider is built, not on the first call")
	}
	if r, err := NewReminders(&sql.DB{}, "UTC"); err != nil || r == nil {
		t.Errorf("a database and a known zone: %v", err)
	}
}

func TestTheResultIsWhatTheOutcomeReads(t *testing.T) {
	var res map[string]string
	if err := json.Unmarshal(result("rem_1"), &res); err != nil || res["status"] != "created" || res["reminder_id"] != "rem_1" {
		t.Errorf("%v %v", res, err)
	}
	def, _ := Registry().Lookup(ReminderCreate)
	if def.Outcome.Field != "status" || string(def.Outcome.Value) != `"created"` {
		t.Errorf("the outcome must read what the provider returns: %+v", def.Outcome)
	}
}
