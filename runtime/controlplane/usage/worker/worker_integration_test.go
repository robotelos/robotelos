//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package worker_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/metering/meteringtest"
	"github.com/robotelos/robotelos/runtime/controlplane/platformtest/stack"
	"github.com/robotelos/robotelos/runtime/controlplane/usage"
	"github.com/robotelos/robotelos/runtime/controlplane/usage/worker"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
)

func TestMain(m *testing.M) { os.Exit(platformtest.Run(m)) }

type fixture struct {
	s       *stack.Stack
	tn      stack.Tenant
	meter   *meteringtest.Meter
	w       *worker.Worker
	fleetID string
	now     time.Time
}

func newFixture(t *testing.T, opts ...worker.Option) *fixture {
	t.Helper()
	s := stack.New(t, platformtest.WithMigrationsDir("../../../../db/migrations"))
	tn := s.NewTenant()
	fl := s.Env.NewFleet("nonprod", tn.Account)
	f := &fixture{s: s, tn: tn, meter: meteringtest.NewMeter(), fleetID: fl.ID, now: time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)}
	opts = append([]worker.Option{worker.WithClock(func() time.Time { return f.now })}, opts...)
	w, err := worker.New(s.Env.Control, f.meter, nil, opts...)
	if err != nil {
		t.Fatal(err)
	}
	f.w = w
	return f
}

func (f *fixture) inbox(t *testing.T, key, account string, input int64, status string) {
	t.Helper()
	f.s.Env.Exec(`INSERT INTO usage_inbox (source_key, account_id, fleet_id, occurred_at, provider, model, input_tokens, output_tokens, traffic_class, status, received_at, next_attempt_at)
		VALUES ($1, $2, $3, $4, 'ollama', 'm', $5, 0, 'live', $6, $4, $4)`, key, account, f.fleetID, f.now, input, status)
}

func TestAnAccountGetsItsCustomerAndAnEntitlement(t *testing.T) {
	f := newFixture(t)
	if err := f.w.Once(f.s.Env.Ctx()); err != nil {
		t.Fatal(err)
	}
	if st := platformtest.Value[string](f.s.Env, `SELECT state FROM usage_customers WHERE account_id = $1`, f.tn.Account.ID); st != "ready" {
		t.Fatalf("customer state = %q, want ready", st)
	}
	if _, err := f.meter.Value(f.s.Env.Ctx(), usage.CustomerKey(f.tn.Account.ID), usage.FeatureCredits); err != nil {
		t.Fatalf("the meter has no entitlement for the account: %v", err)
	}
}

func TestAMeterThatIsDownLeavesTheCustomerPendingAndRetriesWithBackoff(t *testing.T) {
	f := newFixture(t)
	f.meter.Down = true
	if err := f.w.Once(f.s.Env.Ctx()); err == nil {
		t.Fatal("a pass with the meter down reported success")
	}
	f.meter.Down = false
	// Definitions failed first, so nothing was attempted; run the customer job directly with the meter up for one account
	// that fails: bring the meter down only after the definitions exist.
	if err := f.w.Definitions(f.s.Env.Ctx()); err != nil {
		t.Fatal(err)
	}
	f.meter.Down = true
	if n, err := f.w.Provision(f.s.Env.Ctx()); err != nil || n != 0 {
		t.Fatalf("provision with the meter down = %d, %v; want 0 ready and no error", n, err)
	}
	row := platformtest.Value[int64](f.s.Env, `SELECT attempts FROM usage_customers WHERE account_id = $1`, f.tn.Account.ID)
	if row != 1 {
		t.Fatalf("attempts = %d, want 1", row)
	}
	f.meter.Down = false
	if n, _ := f.w.Provision(f.s.Env.Ctx()); n != 0 {
		t.Fatalf("a customer in its back-off was retried at once (%d ready)", n)
	}
	f.now = f.now.Add(10 * time.Minute)
	if n, err := f.w.Provision(f.s.Env.Ctx()); err != nil || n < 1 {
		t.Fatalf("after the back-off provision = %d, %v; want the customer ready", n, err)
	}
}

func TestRowsAreRatedForwardedOnceAndCountAgainstTheAllowance(t *testing.T) {
	f := newFixture(t)
	ctx := f.s.Env.Ctx()
	if err := f.w.Once(ctx); err != nil { // provisions the customer
		t.Fatal(err)
	}
	key := usage.CustomerKey(f.tn.Account.ID)
	if _, err := f.meter.CreateGrant(ctx, key, usage.FeatureCredits, usage.Grant{Amount: 100, EffectiveAt: f.now.Add(-time.Hour), Priority: 1}); err != nil {
		t.Fatal(err)
	}
	f.inbox(t, "t/1/1", f.tn.Account.ID, 2500, "ok") // 2.5 credits, half up: 3
	f.inbox(t, "t/1/2", f.tn.Account.ID, 9000, "failed")
	if err := f.w.Once(ctx); err != nil {
		t.Fatal(err)
	}
	v, _ := f.meter.Value(ctx, key, usage.FeatureCredits)
	if v.Usage != 3 || v.Balance != 97 {
		t.Fatalf("value = %+v, want 3 used and 97 left (a failed call costs nothing, 2.5 rounds half up)", v)
	}
	if n := f.s.Env.Count(`SELECT count(*) FROM usage_inbox WHERE forwarded_at IS NOT NULL`); n != 2 {
		t.Fatalf("%d rows forwarded, want 2", n)
	}
	// A second pass sends nothing again.
	before := len(f.meter.Ingested)
	if err := f.w.Once(ctx); err != nil || len(f.meter.Ingested) != before {
		t.Fatalf("a second pass changed the meter (%v)", err)
	}
}

// The event names the environment the process reported and the fleet it came through, so the meter can split by both; a row
// from before the environment was reported counts as unknown.
func TestAnEventNamesItsEnvironmentAndItsFleet(t *testing.T) {
	f := newFixture(t)
	ctx := f.s.Env.Ctx()
	if err := f.w.Once(ctx); err != nil { // provisions the customer
		t.Fatal(err)
	}
	f.inbox(t, "t/1/1", f.tn.Account.ID, 1000, "ok")
	f.inbox(t, "t/1/2", f.tn.Account.ID, 1000, "ok")
	f.s.Env.Exec(`UPDATE usage_inbox SET environment = 'prod' WHERE source_key = 't/1/2'`)
	if err := f.w.Once(ctx); err != nil {
		t.Fatal(err)
	}
	fleetName := platformtest.Value[string](f.s.Env, `SELECT name FROM fleets WHERE id = $1`, f.fleetID)
	got := map[string]map[string]any{}
	for _, e := range f.meter.Ingested {
		got[e.ID] = e.Data
	}
	if got["t/1/1"]["environment"] != "unknown" || got["t/1/2"]["environment"] != "prod" {
		t.Fatalf("environments %v and %v, want unknown and prod", got["t/1/1"]["environment"], got["t/1/2"]["environment"])
	}
	for k, d := range got {
		if d["fleet"] != fleetName {
			t.Errorf("%s: fleet %v, want %s", k, d["fleet"], fleetName)
		}
	}
}

// The meter accepts an event for a subject it does not know and counts it for nobody, so a row must wait for its customer.
func TestARowWaitsUntilItsCustomerIsReady(t *testing.T) {
	f := newFixture(t)
	ctx := f.s.Env.Ctx()
	f.inbox(t, "t/1/1", f.tn.Account.ID, 1000, "ok")
	f.s.Env.Exec(`INSERT INTO usage_customers (account_id, customer_key, state, next_attempt_at) VALUES ($1, $2, 'pending', $3)`,
		f.tn.Account.ID, usage.CustomerKey(f.tn.Account.ID), f.now.Add(time.Hour))
	if err := f.w.Definitions(ctx); err != nil {
		t.Fatal(err)
	}
	if n, err := f.w.Forward(ctx); err != nil || n != 0 {
		t.Fatalf("forward = %d, %v; want nothing sent for an account without a ready customer", n, err)
	}
	if len(f.meter.Ingested) != 0 {
		t.Fatal("an event was sent for a subject the meter does not know")
	}
}

func TestAFailedSendKeepsTheRowsAndBacksOff(t *testing.T) {
	f := newFixture(t)
	ctx := f.s.Env.Ctx()
	if err := f.w.Once(ctx); err != nil {
		t.Fatal(err)
	}
	f.inbox(t, "t/1/1", f.tn.Account.ID, 1000, "ok")
	f.meter.Down = true
	if n, err := f.w.Forward(ctx); err == nil || n != 0 {
		t.Fatalf("forward with the meter down = %d, %v; want an error", n, err)
	}
	if platformtest.Value[int64](f.s.Env, `SELECT attempts FROM usage_inbox WHERE source_key = 't/1/1'`) != 1 ||
		f.s.Env.Count(`SELECT count(*) FROM usage_inbox WHERE forwarded_at IS NULL AND next_attempt_at > $1`, f.now) != 1 {
		t.Fatal("the failure was not recorded with a back-off")
	}
	if f.s.Env.Count(`SELECT count(*) FROM usage_inbox WHERE claim_token IS NOT NULL OR claim_until IS NOT NULL`) != 0 {
		t.Fatal("a pass with the meter down left its claim: the row would wait for the claim to end as well")
	}
	f.meter.Down = false
	f.now = f.now.Add(time.Minute)
	if n, err := f.w.Forward(ctx); err != nil || n != 1 {
		t.Fatalf("retry = %d, %v; want the row sent", n, err)
	}
}

// One event that the meter refuses as invalid must not hold back the events sent with it.
func TestOneRefusedEventDoesNotHoldBackTheRestOfItsBatch(t *testing.T) {
	f := newFixture(t)
	ctx := f.s.Env.Ctx()
	if err := f.w.Once(ctx); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"t/1/1", "t/1/2", "t/1/3"} {
		f.inbox(t, k, f.tn.Account.ID, 1000, "ok")
	}
	f.meter.Reject = map[string]bool{"t/1/2": true}
	if n, err := f.w.Forward(ctx); err != nil || n != 2 {
		t.Fatalf("forward = %d, %v; want the two valid events sent", n, err)
	}
	if got := f.s.Env.Count(`SELECT count(*) FROM usage_inbox WHERE forwarded_at IS NOT NULL`); got != 2 {
		t.Fatalf("%d rows forwarded, want 2", got)
	}
	if e := platformtest.Value[string](f.s.Env, `SELECT last_error FROM usage_inbox WHERE source_key = 't/1/2'`); e == "" {
		t.Fatal("the refused row names no reason")
	}
	if platformtest.Value[int64](f.s.Env, `SELECT attempts FROM usage_inbox WHERE source_key = 't/1/2'`) != 1 {
		t.Fatal("the refused row was not backed off")
	}
}

// A row that cannot be rated backs off even when the send of its neighbours fails: the record must outlive the rollback.
func TestAHeldRowBacksOffWhenTheSendOfItsNeighboursFails(t *testing.T) {
	cat, err := usage.NewCatalog([]usage.Multiplier{{Provider: "ollama", Model: "m", Num: 1, Den: 1000}})
	if err != nil {
		t.Fatal(err)
	}
	f := newFixture(t)
	w, err := worker.New(f.s.Env.Control, f.meter, cat, worker.WithClock(func() time.Time { return f.now }))
	if err != nil {
		t.Fatal(err)
	}
	ctx := f.s.Env.Ctx()
	if err := w.Once(ctx); err != nil {
		t.Fatal(err)
	}
	f.inbox(t, "t/1/1", f.tn.Account.ID, 1000, "ok")
	f.s.Env.Exec(`UPDATE usage_inbox SET model = 'unrated' WHERE source_key = 't/1/1'`)
	f.inbox(t, "t/1/2", f.tn.Account.ID, 1000, "ok")
	f.meter.Down = true
	if _, err := w.Forward(ctx); err == nil {
		t.Fatal("forward with the meter down did not fail")
	}
	if platformtest.Value[int64](f.s.Env, `SELECT attempts FROM usage_inbox WHERE source_key = 't/1/1'`) != 1 {
		t.Fatal("the row that cannot be rated was not backed off")
	}
}

// A row the meter keeps refusing is quarantined: it stays in the inbox with its error and is claimed no more. A meter that is
// down never quarantines.
func TestARowTheMeterKeepsRefusingIsQuarantinedAndAMeterThatIsDownNeverQuarantines(t *testing.T) {
	f := newFixture(t)
	ctx := f.s.Env.Ctx()
	if err := f.w.Once(ctx); err != nil {
		t.Fatal(err)
	}
	f.inbox(t, "t/1/1", f.tn.Account.ID, 1000, "ok")
	f.meter.Down = true
	for range worker.MaxRejections + 2 {
		f.now = f.now.Add(time.Hour)
		_, _ = f.w.Forward(ctx)
	}
	if platformtest.Value[int64](f.s.Env, `SELECT rejections FROM usage_inbox WHERE source_key = 't/1/1'`) != 0 {
		t.Fatal("a meter that was down counted as a rejection")
	}
	f.meter.Down = false
	f.meter.Reject = map[string]bool{"t/1/1": true}
	f.inbox(t, "t/1/2", f.tn.Account.ID, 1000, "ok") // a healthy neighbour, so the batch is split
	for range worker.MaxRejections + 2 {
		f.now = f.now.Add(time.Hour)
		if _, err := f.w.Forward(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if got := platformtest.Value[int64](f.s.Env, `SELECT rejections FROM usage_inbox WHERE source_key = 't/1/1'`); got != int64(worker.MaxRejections) {
		t.Fatalf("rejections = %d, want %d: a quarantined row is not claimed again", got, worker.MaxRejections)
	}
	if f.s.Env.Count(`SELECT count(*) FROM usage_inbox WHERE forwarded_at IS NOT NULL AND source_key = 't/1/2'`) != 1 {
		t.Fatal("the healthy neighbour was not forwarded")
	}
}

func TestARowNoMultiplierCoversIsHeldNotSent(t *testing.T) {
	cat, err := usage.NewCatalog([]usage.Multiplier{{Provider: "openai", Model: "*", Num: 1, Den: 1000}})
	if err != nil {
		t.Fatal(err)
	}
	f := newFixture(t)
	w, err := worker.New(f.s.Env.Control, f.meter, cat, worker.WithClock(func() time.Time { return f.now }))
	if err != nil {
		t.Fatal(err)
	}
	ctx := f.s.Env.Ctx()
	if err := w.Once(ctx); err != nil {
		t.Fatal(err)
	}
	f.inbox(t, "t/1/1", f.tn.Account.ID, 1000, "ok") // provider ollama has no rule
	if n, err := w.Forward(ctx); err != nil || n != 0 {
		t.Fatalf("forward = %d, %v; want the row held", n, err)
	}
	if e := platformtest.Value[string](f.s.Env, `SELECT last_error FROM usage_inbox WHERE source_key = 't/1/1'`); e == "" {
		t.Fatal("the held row names no reason")
	}
}

func TestTheSweepDeletesOnlyOldForwardedRows(t *testing.T) {
	f := newFixture(t)
	ctx := f.s.Env.Ctx()
	f.inbox(t, "old", f.tn.Account.ID, 1, "ok")
	f.inbox(t, "new", f.tn.Account.ID, 1, "ok")
	f.inbox(t, "unsent", f.tn.Account.ID, 1, "ok")
	f.s.Env.Exec(`UPDATE usage_inbox SET forwarded_at = $1 WHERE source_key = 'old'`, f.now.Add(-36*24*time.Hour))
	f.s.Env.Exec(`UPDATE usage_inbox SET forwarded_at = $1 WHERE source_key = 'new'`, f.now.Add(-time.Hour))
	f.s.Env.Exec(`UPDATE usage_inbox SET received_at = $1 WHERE source_key = 'unsent'`, f.now.Add(-90*24*time.Hour))
	if n, err := f.w.Sweep(ctx); err != nil || n != 1 {
		t.Fatalf("sweep = %d, %v; want 1", n, err)
	}
	if f.s.Env.Count(`SELECT count(*) FROM usage_inbox`) != 2 {
		t.Fatal("the sweep deleted a row it must keep (recently forwarded or never forwarded)")
	}
}

func TestTwoReplicasForwardEachRowOnce(t *testing.T) {
	f := newFixture(t, worker.WithBatch(10))
	ctx := f.s.Env.Ctx()
	if err := f.w.Once(ctx); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 40; i++ {
		f.inbox(t, "k/"+string(rune('a'+i/26))+string(rune('a'+i%26)), f.tn.Account.ID, 1000, "ok")
	}
	w2, _ := worker.New(f.s.Env.Control, f.meter, nil, worker.WithBatch(10), worker.WithClock(func() time.Time { return f.now }))
	done := make(chan error, 2)
	for _, w := range []*worker.Worker{f.w, w2} {
		go func() { done <- w.Once(ctx) }()
	}
	for i := 0; i < 2; i++ {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if len(f.meter.Ingested) != 40 {
		t.Fatalf("the meter counted %d events, want 40", len(f.meter.Ingested))
	}
}

// A change of a multiplier in the table applies to the next event, and the table's default is what an installation starts with.
func TestTheMultipliersComeFromTheTableAndAChangeAppliesToTheNextEvent(t *testing.T) {
	f := newFixture(t)
	ctx := f.s.Env.Ctx()
	if err := f.w.Once(ctx); err != nil {
		t.Fatal(err)
	}
	f.inbox(t, "t/1/1", f.tn.Account.ID, 2000, "ok") // the seeded default: 1 credit per 1000 tokens
	if n, err := f.w.Forward(ctx); err != nil || n != 1 {
		t.Fatalf("forward = %d, %v", n, err)
	}
	f.s.Env.Exec(`INSERT INTO usage_multipliers (provider, model, num, den) VALUES ('ollama', 'm', 5, 1000)`)
	f.inbox(t, "t/1/2", f.tn.Account.ID, 2000, "ok")
	if n, err := f.w.Forward(ctx); err != nil || n != 1 {
		t.Fatalf("forward = %d, %v", n, err)
	}
	var credits []int64
	for _, e := range f.meter.Ingested {
		credits = append(credits, e.Data["credits"].(int64))
	}
	if len(credits) != 2 || credits[0] != 2 || credits[1] != 10 {
		t.Fatalf("credits sent = %v, want [2 10]: the default, then the row of the table", credits)
	}
}

// A meter that was changed by hand is reported and left alone.
func TestADriftedMeterIsReportedAndNotChanged(t *testing.T) {
	var logged bytes.Buffer
	f := newFixture(t, worker.WithLogger(slog.New(slog.NewTextHandler(&logged, nil))))
	ctx := f.s.Env.Ctx()
	if err := f.w.Definitions(ctx); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(logged.String(), "differs") {
		t.Fatalf("a meter as defined was reported as drifted: %s", logged.String())
	}
	drifted := usage.CreditMeter
	drifted.ValueProperty = "$.tokens"
	f.meter.SetDefinition(drifted)
	if err := f.w.Definitions(ctx); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(logged.String(), "differs from its definition") {
		t.Fatalf("drift was not reported: %s", logged.String())
	}
	if got, _ := f.meter.Definition(ctx, usage.MeterCredit); got.ValueProperty != "$.tokens" {
		t.Fatal("the drift check changed the meter")
	}
}

func limitsOf(ls ...usage.AccountLimit) worker.LimitsFunc {
	return func(context.Context) ([]usage.AccountLimit, error) { return ls, nil }
}

// The limit state the data plane refuses on is replaced whole: a limit that was lifted leaves, and the time says how fresh it is.
func TestTheLimitStateIsPublishedWholeAndReplacedByTheNext(t *testing.T) {
	var current []usage.AccountLimit
	f := newFixture(t)
	w, err := worker.New(f.s.Env.Control, f.meter, nil, worker.WithClock(func() time.Time { return f.now }),
		worker.WithLimits(func(context.Context) ([]usage.AccountLimit, error) { return current, nil }))
	if err != nil {
		t.Fatal(err)
	}
	ctx := f.s.Env.Ctx()
	other := f.s.NewTenant()
	current = []usage.AccountLimit{
		{AccountID: f.tn.Account.ID, Reason: "suspended"},
		{AccountID: other.Account.ID, BlockedMembers: []string{"u-1", "u-2"}},
	}
	if err := w.PublishLimits(ctx); err != nil {
		t.Fatal(err)
	}
	if n := f.s.Env.Count(`SELECT count(*) FROM usage_limit_state`); n != 2 {
		t.Fatalf("%d limits published, want 2", n)
	}
	if got := platformtest.Value[string](f.s.Env, `SELECT reason FROM usage_limit_state WHERE account_id = $1`, f.tn.Account.ID); got != "suspended" {
		t.Fatalf("reason %q", got)
	}
	if got := platformtest.Value[int64](f.s.Env, `SELECT cardinality(blocked_members) FROM usage_limit_state WHERE account_id = $1`, other.Account.ID); got != 2 {
		t.Fatalf("%d blocked members, want 2", got)
	}
	f.now = f.now.Add(time.Minute)
	current = nil // every limit was lifted
	if err := w.PublishLimits(ctx); err != nil {
		t.Fatal(err)
	}
	if n := f.s.Env.Count(`SELECT count(*) FROM usage_limit_state`); n != 0 {
		t.Fatalf("%d limits remain after all were lifted", n)
	}
	if n := f.s.Env.Count(`SELECT count(*) FROM usage_limit_meta WHERE computed_at = $1`, f.now); n != 1 {
		t.Fatal("the time of the state was not renewed")
	}
}

// A state that cannot be computed changes nothing: lifting every limit because the meter was down would be worse than a stale one.
func TestAStateThatCannotBeComputedLeavesThePublishedOneAsItIs(t *testing.T) {
	f := newFixture(t)
	ctx := f.s.Env.Ctx()
	ok, err := worker.New(f.s.Env.Control, f.meter, nil, worker.WithLimits(limitsOf(usage.AccountLimit{AccountID: f.tn.Account.ID, Reason: "suspended"})))
	if err != nil {
		t.Fatal(err)
	}
	if err := ok.PublishLimits(ctx); err != nil {
		t.Fatal(err)
	}
	broken, err := worker.New(f.s.Env.Control, f.meter, nil, worker.WithLimits(func(context.Context) ([]usage.AccountLimit, error) { return nil, errors.New("meter down") }))
	if err != nil {
		t.Fatal(err)
	}
	if err := broken.PublishLimits(ctx); err == nil {
		t.Fatal("a failed computation must be an error")
	}
	if n := f.s.Env.Count(`SELECT count(*) FROM usage_limit_state`); n != 1 {
		t.Fatalf("%d limits remain, want the published one", n)
	}
	// A worker without the function publishes nothing and fails nothing.
	none, _ := worker.New(f.s.Env.Control, f.meter, nil)
	if err := none.PublishLimits(ctx); err != nil {
		t.Fatal(err)
	}
}

// An account whose members could not be checked keeps the blocked members it had; the others are renewed.
func TestAnAccountWhoseMembersAreUnknownKeepsItsPublishedBlockedMembers(t *testing.T) {
	f := newFixture(t)
	ctx := f.s.Env.Ctx()
	other := f.s.NewTenant()
	current := []usage.AccountLimit{{AccountID: f.tn.Account.ID, BlockedMembers: []string{"u-1"}}, {AccountID: other.Account.ID, Reason: "suspended"}}
	w, err := worker.New(f.s.Env.Control, f.meter, nil, worker.WithClock(func() time.Time { return f.now }),
		worker.WithLimits(func(context.Context) ([]usage.AccountLimit, error) { return current, nil }))
	if err != nil {
		t.Fatal(err)
	}
	if err := w.PublishLimits(ctx); err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(time.Minute)
	current = []usage.AccountLimit{{AccountID: f.tn.Account.ID, MembersUnknown: true}} // the other suspension was lifted
	if err := w.PublishLimits(ctx); err != nil {
		t.Fatal(err)
	}
	if got := platformtest.Value[int64](f.s.Env, `SELECT cardinality(blocked_members) FROM usage_limit_state WHERE account_id = $1`, f.tn.Account.ID); got != 1 {
		t.Fatalf("%d blocked members kept, want 1", got)
	}
	if n := f.s.Env.Count(`SELECT count(*) FROM usage_limit_state WHERE account_id = $1`, other.Account.ID); n != 0 {
		t.Fatal("a lifted suspension was kept")
	}
}

// Two replicas may publish at once: a state computed before the published one never replaces it.
func TestAnOlderStateNeverReplacesANewerOne(t *testing.T) {
	f := newFixture(t)
	ctx := f.s.Env.Ctx()
	newer := f.now.Add(time.Hour)
	f.s.Env.Exec(`INSERT INTO usage_limit_meta (singleton, computed_at) VALUES (true, $1)`, newer)
	w, err := worker.New(f.s.Env.Control, f.meter, nil, worker.WithClock(func() time.Time { return f.now }),
		worker.WithLimits(limitsOf(usage.AccountLimit{AccountID: f.tn.Account.ID, Reason: "suspended"})))
	if err != nil {
		t.Fatal(err)
	}
	if err := w.PublishLimits(ctx); err != nil {
		t.Fatal(err)
	}
	if n := f.s.Env.Count(`SELECT count(*) FROM usage_limit_state`); n != 0 {
		t.Fatal("an older state replaced a newer one")
	}
	if n := f.s.Env.Count(`SELECT count(*) FROM usage_limit_meta WHERE computed_at = $1`, newer); n != 1 {
		t.Fatal("the newer time was overwritten")
	}
}

// A suspension needs no meter: when the meter's definitions cannot be ensured the pass still publishes the limits.
func TestTheLimitsArePublishedEvenWhenTheMeterDefinitionsFail(t *testing.T) {
	f := newFixture(t)
	f.meter.Down = true
	w, err := worker.New(f.s.Env.Control, f.meter, nil, worker.WithLimits(limitsOf(usage.AccountLimit{AccountID: f.tn.Account.ID, Reason: "suspended"})))
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Once(f.s.Env.Ctx()); err == nil {
		t.Fatal("a pass with the meter down must report an error")
	}
	if n := f.s.Env.Count(`SELECT count(*) FROM usage_limit_state`); n != 1 {
		t.Fatalf("%d limits published, want the suspension", n)
	}
}

// With the database clock, the published time comes from the database and not from the replica: a replica whose clock is a day
// ahead does not write a future time.
func TestThePublishedTimeComesFromTheDatabaseWhenAskedTo(t *testing.T) {
	f := newFixture(t)
	ctx := f.s.Env.Ctx()
	ahead := time.Now().Add(24 * time.Hour)
	w, err := worker.New(f.s.Env.Control, f.meter, nil, worker.WithClock(func() time.Time { return ahead }), worker.WithDatabaseClock(),
		worker.WithLimits(func(context.Context) ([]usage.AccountLimit, error) { return nil, nil }))
	if err != nil {
		t.Fatal(err)
	}
	if err := w.PublishLimits(ctx); err != nil {
		t.Fatal(err)
	}
	if n := f.s.Env.Count(`SELECT count(*) FROM usage_limit_meta WHERE computed_at > now() + interval '1 hour'`); n != 0 {
		t.Fatal("computed_at is a day ahead: the replica's clock was used")
	}
	if n := f.s.Env.Count(`SELECT count(*) FROM usage_limit_meta`); n != 1 {
		t.Fatalf("%d meta rows, want 1", n)
	}
}

// A voice call is sent as an event of its own with its minutes and no credits: it is not rated, and it counts on the voice
// meter and never on the credits.
func TestAVoiceCallIsForwardedAsMinutesAndNotRated(t *testing.T) {
	f := newFixture(t)
	ctx := f.s.Env.Ctx()
	if err := f.w.Once(ctx); err != nil { // provisions the customer
		t.Fatal(err)
	}
	f.s.Env.Exec(`INSERT INTO usage_inbox (source_key, account_id, fleet_id, occurred_at, provider, model, traffic_class, status, voice_seconds, environment, received_at, next_attempt_at)
		VALUES ('call/1', $1, $2, $3, 'robotelos', 'voice-call', 'live', 'ok', 150, 'prod', $3, $3)`, f.tn.Account.ID, f.fleetID, f.now)
	if err := f.w.Once(ctx); err != nil {
		t.Fatal(err)
	}
	if len(f.meter.Ingested) != 1 {
		t.Fatalf("%d events reached the meter, want the one voice call", len(f.meter.Ingested))
	}
	e := f.meter.Ingested[0]
	if e.Type != usage.EventTypeVoice || e.ID != "call/1" || e.Data["minutes"] != 2.5 || e.Data["seconds"] != int64(150) || e.Data["environment"] != "prod" {
		t.Fatalf("event %+v, want a voice call of 2.5 minutes in prod", e)
	}
	if _, ok := e.Data["credits"]; ok {
		t.Fatal("a voice call was rated into credits")
	}
	if n := platformtest.Value[int64](f.s.Env, `SELECT count(*) FROM usage_inbox WHERE source_key = 'call/1' AND forwarded_at IS NOT NULL`); n != 1 {
		t.Fatal("the voice call was not marked forwarded")
	}
}

// A row of the voice provider without seconds is what an older control plane or agent leaves of a voice call. It is held, not
// rated as a model call of zero credits and marked forwarded, which would lose the minutes without a trace.
func TestAVoiceRowWithoutSecondsIsHeldAndNotForwarded(t *testing.T) {
	f := newFixture(t)
	ctx := f.s.Env.Ctx()
	if err := f.w.Once(ctx); err != nil {
		t.Fatal(err)
	}
	f.s.Env.Exec(`INSERT INTO usage_inbox (source_key, account_id, fleet_id, occurred_at, provider, model, traffic_class, status, received_at, next_attempt_at)
		VALUES ('call/old', $1, $2, $3, 'robotelos', 'voice-call', 'live', 'ok', $3, $3)`, f.tn.Account.ID, f.fleetID, f.now)
	if err := f.w.Once(ctx); err != nil {
		t.Fatal(err)
	}
	if len(f.meter.Ingested) != 0 {
		t.Fatalf("%d events reached the meter, want none", len(f.meter.Ingested))
	}
	if n := platformtest.Value[int64](f.s.Env, `SELECT count(*) FROM usage_inbox WHERE source_key = 'call/old' AND forwarded_at IS NULL AND last_error <> ''`); n != 1 {
		t.Fatal("the row was not held with a reason")
	}
}
