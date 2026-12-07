//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsync_test

import (
	"slices"
	"testing"
	"time"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
)

func usageRow(account, key string) fleet.UsageRow {
	return fleet.UsageRow{
		SourceKey: key, AccountID: account, OccurredAt: time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC), TurnID: "turn_1", Attempt: 1,
		Provider: "ollama", Model: "m", InputTokens: 10, OutputTokens: 5, TrafficClass: "live", Status: "ok",
	}
}

func TestAUsageBatchReportedTwiceIsStoredOnceAndAcknowledgedBothTimes(t *testing.T) {
	s, tn, fleetID, _, _ := sequencedFixture(t)
	ctx := s.Env.Ctx()
	rows := []fleet.UsageRow{usageRow(tn.Account.ID, "t/1/1"), usageRow(tn.Account.ID, "t/1/2")}
	for i := 0; i < 2; i++ {
		committed, _, err := s.Coordinator.ReportUsage(ctx, fleetID, "e1", 1, rows)
		if err != nil || !slices.Equal(committed, []string{"t/1/1", "t/1/2"}) {
			t.Fatalf("report %d = %v, %v; want both keys acknowledged", i+1, committed, err)
		}
	}
	if n := platformtest.Value[int64](s.Env, `SELECT count(*) FROM usage_inbox`); n != 2 {
		t.Fatalf("the inbox holds %d rows, want 2", n)
	}
}

// A fleet cannot put usage on an account it does not serve; the row is refused and not acknowledged, so the agent keeps it.
func TestARowOfAnAccountTheFleetDoesNotServeIsRefused(t *testing.T) {
	s, tn, fleetID, _, _ := sequencedFixture(t)
	other := s.NewTenant()
	committed, refused, err := s.Coordinator.ReportUsage(s.Env.Ctx(), fleetID, "e1", 1, []fleet.UsageRow{usageRow(tn.Account.ID, "t/1/1"), usageRow(other.Account.ID, "t/1/2")})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(committed, []string{"t/1/1"}) || !slices.Equal(refused, []string{"t/1/2"}) {
		t.Fatalf("acknowledged %v and refused %v, want the row of the served account acknowledged and the other refused", committed, refused)
	}
	if n := platformtest.Value[int64](s.Env, `SELECT count(*) FROM usage_inbox WHERE account_id = $1`, other.Account.ID); n != 0 {
		t.Fatal("a row of an account the fleet does not serve was stored")
	}
}

func TestTheEnvironmentOfARowIsStoredAndAnUnknownOneIsRefused(t *testing.T) {
	s, tn, fleetID, _, _ := sequencedFixture(t)
	prod := usageRow(tn.Account.ID, "t/1/1")
	prod.Environment = "prod"
	none := usageRow(tn.Account.ID, "t/1/2")
	qa := usageRow(tn.Account.ID, "t/1/3")
	qa.Environment = "qa"
	committed, refused, err := s.Coordinator.ReportUsage(s.Env.Ctx(), fleetID, "e1", 1, []fleet.UsageRow{prod, none, qa})
	if err != nil || !slices.Equal(committed, []string{"t/1/1", "t/1/2"}) || !slices.Equal(refused, []string{"t/1/3"}) {
		t.Fatalf("committed %v, refused %v, err %v; want the unknown environment refused alone", committed, refused, err)
	}
	if got := platformtest.Value[string](s.Env, `SELECT environment FROM usage_inbox WHERE source_key = 't/1/1'`); got != "prod" {
		t.Fatalf("environment %q, want prod", got)
	}
	if got := platformtest.Value[string](s.Env, `SELECT environment FROM usage_inbox WHERE source_key = 't/1/2'`); got != "" {
		t.Fatalf("environment %q, want none", got)
	}
}

func TestARowThatIsNotValidIsRefusedWithoutFailingTheBatch(t *testing.T) {
	s, tn, fleetID, _, _ := sequencedFixture(t)
	bad := usageRow(tn.Account.ID, "t/1/2")
	bad.TrafficClass = "unknown"
	committed, refused, err := s.Coordinator.ReportUsage(s.Env.Ctx(), fleetID, "e1", 1, []fleet.UsageRow{usageRow(tn.Account.ID, "t/1/1"), bad})
	if err != nil || !slices.Equal(committed, []string{"t/1/1"}) || !slices.Equal(refused, []string{"t/1/2"}) {
		t.Fatalf("acknowledged %v, refused %v, %v; want the valid row acknowledged, the bad one refused and no error", committed, refused, err)
	}
}

func TestAGapInTheBatchNumbersIsRecordedAndARepeatIsNot(t *testing.T) {
	s, tn, fleetID, _, _ := sequencedFixture(t)
	ctx := s.Env.Ctx()
	row := []fleet.UsageRow{usageRow(tn.Account.ID, "t/1/1")}
	for _, seq := range []int64{1, 2, 5, 5, 3} {
		if _, _, err := s.Coordinator.ReportUsage(ctx, fleetID, "e1", seq, row); err != nil {
			t.Fatal(err)
		}
	}
	if gaps := platformtest.Value[int64](s.Env, `SELECT gaps FROM usage_report_state WHERE fleet_id = $1`, fleetID); gaps != 2 {
		t.Fatalf("gaps = %d, want 2 (batches 3 and 4 never came; the repeat of 5 and the late 3 add none)", gaps)
	}
	if last := platformtest.Value[int64](s.Env, `SELECT last_seq FROM usage_report_state WHERE fleet_id = $1`, fleetID); last != 5 {
		t.Fatalf("last batch = %d, want 5", last)
	}
	// A new epoch (the agent restarted) starts the count again and is no gap.
	if _, _, err := s.Coordinator.ReportUsage(ctx, fleetID, "e2", 1, row); err != nil {
		t.Fatal(err)
	}
	if gaps := platformtest.Value[int64](s.Env, `SELECT gaps FROM usage_report_state WHERE fleet_id = $1`, fleetID); gaps != 2 {
		t.Fatalf("a new epoch changed gaps to %d", gaps)
	}
}

func TestAUsageReportNeedsAnEpochAndANumber(t *testing.T) {
	s, _, fleetID, _, _ := sequencedFixture(t)
	if _, _, err := s.Coordinator.ReportUsage(s.Env.Ctx(), fleetID, "", 1, nil); err == nil {
		t.Error("a report without an epoch was accepted")
	}
	if _, _, err := s.Coordinator.ReportUsage(s.Env.Ctx(), fleetID, "e", 0, nil); err == nil {
		t.Error("a report without a batch number was accepted")
	}
}

// A fleet reads the limit state of the accounts it serves and of no other, with the time it was computed.
func TestAFleetReadsTheLimitStateOfItsOwnAccountsOnly(t *testing.T) {
	s, tn, fleetID, _, _ := sequencedFixture(t)
	other := s.NewTenant()
	ctx := s.Env.Ctx()
	got, err := s.Coordinator.GetUsageLimits(ctx, fleetID)
	if err != nil || !got.ComputedAt.IsZero() || len(got.Limits) != 0 {
		t.Fatalf("before any state: %+v, %v", got, err)
	}
	computed := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	s.Env.Exec(`INSERT INTO usage_limit_meta (singleton, computed_at) VALUES (true, $1)`, computed)
	s.Env.Exec(`INSERT INTO usage_limit_state (account_id, reason, blocked_members) VALUES ($1, 'suspended', '{}'), ($2, '', '{u-9}')`, tn.Account.ID, other.Account.ID)
	got, err = s.Coordinator.GetUsageLimits(ctx, fleetID)
	if err != nil || !got.ComputedAt.Equal(computed) {
		t.Fatalf("state %+v, %v", got, err)
	}
	if len(got.Limits) != 1 || got.Limits[0].AccountID != tn.Account.ID || got.Limits[0].Reason != "suspended" {
		t.Fatalf("limits %+v, want only the served account's", got.Limits)
	}
}

func TestAVoiceCallIsStoredWithItsSecondsAndAMalformedOneIsRefused(t *testing.T) {
	s, tn, fleetID, _, _ := sequencedFixture(t)
	call := usageRow(tn.Account.ID, "call/1")
	call.Provider, call.Model, call.InputTokens, call.OutputTokens, call.TurnID, call.Attempt = "robotelos", "voice-call", 0, 0, "", 0
	call.VoiceSeconds = 125
	withTokens := call
	withTokens.SourceKey, withTokens.InputTokens = "call/2", 3
	negative := call
	negative.SourceKey, negative.VoiceSeconds = "call/3", -1
	committed, refused, err := s.Coordinator.ReportUsage(s.Env.Ctx(), fleetID, "e1", 1, []fleet.UsageRow{call, withTokens, negative})
	if err != nil || !slices.Equal(committed, []string{"call/1"}) || !slices.Equal(refused, []string{"call/2", "call/3"}) {
		t.Fatalf("committed %v, refused %v, err %v; want the well formed call stored and the other two refused", committed, refused, err)
	}
	if got := platformtest.Value[int64](s.Env, `SELECT voice_seconds FROM usage_inbox WHERE source_key = 'call/1'`); got != 125 {
		t.Fatalf("voice_seconds %d, want 125", got)
	}
	if got := platformtest.Value[int64](s.Env, `SELECT voice_seconds FROM usage_inbox WHERE source_key = 'call/1' AND input_tokens = 0`); got != 125 {
		t.Fatal("a voice call stored tokens")
	}
}
