//go:build integration && openmeter

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package worker_test

import (
	"os"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/stack"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/usage"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/usage/openmeter"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/usage/worker"
)

// The control plane half of the whole path against the real, pinned OpenMeter: an account gets its customer, an administrator sets
// an allowance, the usage role forwards inbox rows, and the report shows the figures the real meter computed. Start the stack with
// deploy/dev/openmeter and set ROBOTELOS_TEST_OPENMETER_URL.
func TestTheUsageRoleAndTheServiceAgainstTheRealMeter(t *testing.T) {
	url := os.Getenv("ROBOTELOS_TEST_OPENMETER_URL")
	if url == "" {
		t.Skip("ROBOTELOS_TEST_OPENMETER_URL is not set")
	}
	meter, err := openmeter.New(url, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := stack.New(t, platformtest.WithMigrationsDir("../../../../../db/migrations"))
	tn := s.NewTenant()
	fl := s.Env.NewFleet("nonprod", tn.Account)
	admin := s.Env.NewAccount().Owner.ID
	svc, err := usage.NewService(s.Env.App, s.Env.Control, meter, func(id string) bool { return id == admin })
	if err != nil {
		t.Fatal(err)
	}
	w, err := worker.New(s.Env.Control, meter, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := s.Env.Ctx()
	// The account's customer is created, and other accounts of earlier runs are set up too: only this one is checked.
	if err := w.Once(ctx); err != nil {
		t.Fatalf("the first pass: %v", err)
	}
	if got := s.Env.Count(`SELECT count(*) FROM usage_customers WHERE account_id = $1 AND state = 'ready'`, tn.Account.ID); got != 1 {
		t.Fatal("the account's customer is not ready")
	}
	if _, err := svc.SetAllowance(ctx, admin, tn.Account.ID, 1000, 0); err != nil {
		t.Fatalf("set the allowance: %v", err)
	}
	now := time.Now().UTC()
	for i, tokens := range []int64{100000, 50000, 20000} { // 100, 50 and 20 credits at the default 1 per 1000 tokens
		class := "live"
		if i == 2 {
			class = "evaluation"
		}
		s.Env.Exec(`INSERT INTO usage_inbox (source_key, account_id, fleet_id, occurred_at, provider, model, input_tokens, output_tokens, traffic_class, status, member_id, received_at, next_attempt_at)
			VALUES ($1, $2, $3, $4, 'ollama', 'm', $5, 0, $6, 'ok', 'u1', $4, $4)`, "real/"+tn.Account.ID+"/"+string(rune('a'+i)), tn.Account.ID, fl.ID, now, tokens, class)
	}
	if n, err := w.Forward(ctx); err != nil || n < 3 {
		t.Fatalf("forward = %d, %v", n, err)
	}
	var rep usage.Report
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		rep, err = svc.GetUsage(ctx, tn.Owner)
		if err == nil && rep.Used == 170 {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if err != nil || rep.Used != 170 || rep.Balance != 830 || rep.Allowance != 1000 {
		t.Fatalf("report = %+v, %v; want 170 used, 830 left of 1000", rep, err)
	}
	if len(rep.Breakdown) != 2 || rep.Breakdown[0].TrafficClass != "live" || rep.Breakdown[0].Credits != 150 || rep.Breakdown[1].TrafficClass != "evaluation" {
		t.Fatalf("breakdown = %+v, want live 150 then evaluation 20", rep.Breakdown)
	}
	if rep.PeriodEnd.IsZero() {
		t.Fatal("no renewal date")
	}
	// A replay: every row sent again counts nothing more.
	s.Env.Exec(`UPDATE usage_inbox SET forwarded_at = NULL WHERE account_id = $1`, tn.Account.ID)
	if _, err := w.Forward(ctx); err != nil {
		t.Fatal(err)
	}
	time.Sleep(4 * time.Second)
	if again, err := svc.GetUsage(ctx, tn.Owner); err != nil || again.Used != 170 {
		t.Fatalf("after a replay the report = %+v, %v; want 170 still", again, err)
	}
}
