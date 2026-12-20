//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package usage_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/metering/meteringtest"
	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/controlplane/usage"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
)

// service returns a usage service over the meter and the control pool, for a test that needs another meter or pool than the fixture's.
func (f *svcFixture) service(t *testing.T, m usage.Meter, control *pgxpool.Pool) *usage.Service {
	t.Helper()
	svc, err := usage.NewService(f.s.Env.App, control, m, func(id string) bool { return id == f.admin })
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

// drain does what the usage role's background pass does, one row at a time, until no row is due: claim, apply, record.
func (f *svcFixture) drain(t *testing.T) {
	t.Helper()
	ctx := f.s.Env.Ctx()
	store, err := usage.NewAllowanceStore(f.s.Env.Control)
	if err != nil {
		t.Fatal(err)
	}
	applier, err := usage.NewAllowanceApplier(f.meter, usage.DefaultMeterTimeout)
	if err != nil {
		t.Fatal(err)
	}
	for range 20 {
		c, ok, err := store.ClaimDue(ctx, applier.ClaimDuration())
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			return
		}
		switch aerr := applier.Apply(ctx, c, time.Now().UTC()); {
		case aerr == nil:
			_, err = store.RecordApplied(ctx, c)
		case errors.Is(aerr, usage.ErrManagedByPlan):
			_, err = store.RecordRefused(ctx, c, aerr.Error())
		default:
			_, err = store.RecordFailed(ctx, c, aerr.Error())
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	t.Fatal("the rows did not drain")
}

// due makes every waiting row due now, as the end of its back-off would.
func (f *svcFixture) due() { f.s.Env.Exec(`UPDATE usage_allowances SET next_attempt_at = now()`) }

func (f *svcFixture) state(t *testing.T) usage.AllowanceState {
	t.Helper()
	a, err := f.svc.GetAllowance(f.s.Env.Ctx(), f.admin, f.tn.Account.ID)
	if err != nil {
		t.Fatal(err)
	}
	return a.MeterState
}

// live is the sum of the account's own live grants in the meter.
func (f *svcFixture) live(t *testing.T) float64 {
	t.Helper()
	grants, err := f.meter.ListGrants(context.Background(), usage.CustomerKey(f.tn.Account.ID), usage.FeatureCredits)
	if err != nil {
		t.Fatal(err)
	}
	var sum float64
	for _, g := range grants {
		if !g.Voided && g.Key != "plan" {
			sum += g.Amount
		}
	}
	return sum
}

// gate blocks the first call of op in the fake meter until it is opened.
type gate struct {
	entered, open chan struct{}
	once          sync.Once
}

func block(m *meteringtest.Meter, op string) *gate {
	g := &gate{entered: make(chan struct{}), open: make(chan struct{})}
	m.SetBefore(func(_ context.Context, called string) error {
		if called != op {
			return nil
		}
		first := false
		g.once.Do(func() { first = true })
		if first {
			close(g.entered)
			<-g.open
		}
		return nil
	})
	return g
}

type result struct {
	a   usage.Allowance
	err error
}

func (f *svcFixture) setAsync(svc *usage.Service, credits, version int64) chan result {
	out := make(chan result, 1)
	go func() {
		a, err := svc.SetAllowance(context.Background(), f.admin, f.tn.Account.ID, credits, version)
		out <- result{a, err}
	}()
	return out
}

// No session of the control pool is idle in a transaction while the meter is called, for a create, an increase, a decrease and a
// re-apply (criterion 1 of robotelos/robotelos#764).
func TestNoTransactionIsOpenWhileAnAllowanceIsApplied(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	name := fmt.Sprintf("usage-allowance-%d", time.Now().UnixNano())
	cfg, err := pgxpool.ParseConfig(f.s.Env.Schema.Control)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["application_name"] = name
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	svc := f.service(t, f.meter, pool)
	var mu sync.Mutex
	var calls, sessions, inTx int64
	f.meter.SetBefore(func(context.Context, string) error {
		var all, idle int64
		if err := f.s.Env.Admin.QueryRow(context.Background(), `SELECT count(*), count(*) FILTER (WHERE state LIKE 'idle in transaction%')
			FROM pg_stat_activity WHERE application_name = $1`, name).Scan(&all, &idle); err != nil {
			t.Error(err)
		}
		mu.Lock()
		calls, sessions, inTx = calls+1, sessions+all, inTx+idle
		mu.Unlock()
		return nil
	})
	ctx := f.s.Env.Ctx()
	for i, credits := range []int64{1000, 1500, 400} {
		if a, err := svc.SetAllowance(ctx, f.admin, f.tn.Account.ID, credits, int64(i)); err != nil || a.MeterState != usage.AllowanceApplied {
			t.Fatalf("set %d = %+v, %v", credits, a, err)
		}
	}
	f.meter.DropEntitlement(usage.CustomerKey(f.tn.Account.ID))
	if err := svc.ReapplyAllowance(ctx, f.tn.Account.ID); err != nil {
		t.Fatal(err)
	}
	f.meter.SetBefore(nil) // the checks below read the meter themselves
	mu.Lock()
	defer mu.Unlock()
	if calls < 8 || sessions == 0 {
		t.Fatalf("the probe saw %d meter calls and %d sessions of the pool: the check proves nothing", calls, sessions)
	}
	if inTx != 0 {
		t.Fatalf("%d sessions of the control pool were idle in a transaction during a meter call", inTx)
	}
	if got := f.live(t); got != 400 {
		t.Fatalf("the meter holds %v, want 400", got)
	}
}

// A meter that is down does not lose the save: it stands, waits for the meter, and is applied when the meter is back.
func TestAMeterThatIsDownLeavesTheAllowanceSavedAndWaiting(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	f.meter.Down = true
	a, err := f.svc.SetAllowance(f.s.Env.Ctx(), f.admin, f.tn.Account.ID, 100, 0)
	if err != nil || a.Version != 1 || a.MeterState != usage.AllowanceWaiting {
		t.Fatalf("set while the meter is down = %+v, %v; want saved and waiting", a, err)
	}
	if got := f.state(t); got != usage.AllowanceWaiting {
		t.Fatalf("state = %q, want waiting", got)
	}
	if n := f.s.Env.Count(`SELECT attempts FROM usage_allowances WHERE claim_token IS NULL AND last_error <> ''`); n != 1 {
		t.Fatalf("attempts = %d, want one failed attempt recorded and the claim released", n)
	}
	f.meter.Down = false
	f.due()
	f.drain(t)
	if got := f.state(t); got != usage.AllowanceApplied || f.live(t) != 100 {
		t.Fatalf("after the meter is back: state %q, meter %v; want applied and 100", got, f.live(t))
	}
}

// Two administrators who read the same version: one wins, the other gets a conflict, and the meter holds the winner's value.
func TestTwoAdministratorsAtOnceStillConflictAndTheMeterHoldsTheSavedValue(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	if _, err := f.svc.SetAllowance(ctx, f.admin, f.tn.Account.ID, 100, 0); err != nil {
		t.Fatal(err)
	}
	a, b := f.setAsync(f.svc, 200, 1), f.setAsync(f.svc, 300, 1)
	ra, rb := <-a, <-b
	var won result
	switch {
	case ra.err == nil && errors.Is(rb.err, core.ErrConflict):
		won = ra
	case rb.err == nil && errors.Is(ra.err, core.ErrConflict):
		won = rb
	default:
		t.Fatalf("results %v and %v; want one saved and one conflict", ra.err, rb.err)
	}
	f.due()
	f.drain(t)
	if got := f.live(t); got != float64(won.a.Credits) {
		t.Fatalf("the meter holds %v, want the saved %d", got, won.a.Credits)
	}
}

// A save while another caller holds the claim waits; the holder's late record cannot confirm the newer value, the holder releases
// its claim, and the background applies the newer value.
func TestASaveWhileAnotherCallerHoldsTheClaimWaitsAndIsAppliedLater(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	g := block(f.meter, "CreateGrant")
	first := f.setAsync(f.svc, 100, 0)
	<-g.entered
	b, err := f.svc.SetAllowance(ctx, f.admin, f.tn.Account.ID, 250, 1)
	if err != nil || b.MeterState != usage.AllowanceWaiting {
		t.Fatalf("second save = %+v, %v; want saved and waiting", b, err)
	}
	close(g.open)
	if r := <-first; r.err != nil || r.a.MeterState != usage.AllowanceWaiting {
		t.Fatalf("first save = %+v, %v; its late record must not mark the row applied", r.a, r.err)
	}
	if n := f.s.Env.Count(`SELECT count(*) FROM usage_allowances WHERE claim_token IS NULL`); n != 1 {
		t.Fatal("the holder whose record missed kept its claim")
	}
	f.drain(t)
	if got := f.state(t); got != usage.AllowanceApplied || f.live(t) != 250 {
		t.Fatalf("state %q, meter %v; want applied and 250", got, f.live(t))
	}
}

// afterMeter freezes a caller after the meter answered its CreateGrant, before it records the result.
type afterMeter struct {
	*meteringtest.Meter
	after func()
}

func (m afterMeter) CreateGrant(ctx context.Context, customer, feature string, g usage.Grant) (string, error) {
	id, err := m.Meter.CreateGrant(ctx, customer, feature, g)
	m.after()
	return id, err
}

// A caller frozen after its meter call loses its claim when the claim ends; the background takes over, and the late record changes
// nothing.
func TestACallerFrozenAfterTheMeterLosesItsClaimAndItsLateRecordChangesNothing(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	entered, open := make(chan struct{}), make(chan struct{})
	var once sync.Once
	frozen := f.service(t, afterMeter{Meter: f.meter, after: func() { once.Do(func() { close(entered); <-open }) }}, f.s.Env.Control)
	r := f.setAsync(frozen, 100, 0)
	<-entered
	// The claim ends (the clock of the database cannot be moved, so its end is moved).
	f.s.Env.Exec(`UPDATE usage_allowances SET claim_until = now() - interval '1 second'`)
	f.drain(t)
	before := platformtest.Value[string](f.s.Env, `SELECT applied_seq || '/' || attempts || '/' || last_error FROM usage_allowances`)
	close(open)
	if res := <-r; res.err != nil || res.a.MeterState != usage.AllowanceApplied {
		t.Fatalf("frozen caller = %+v, %v; want the state the background recorded", res.a, res.err)
	}
	after := platformtest.Value[string](f.s.Env, `SELECT applied_seq || '/' || attempts || '/' || last_error FROM usage_allowances`)
	if before != after || f.live(t) != 100 || f.meter.Calls["CreateGrant"] != 1 {
		t.Fatalf("row %q -> %q, meter %v, grants issued %d; want the row unchanged and one grant of 100", before, after, f.live(t), f.meter.Calls["CreateGrant"])
	}
}

// A decrease that the meter cut after the first void is completed by the next attempt.
func TestAPartlyAppliedDecreaseIsCompletedByTheNextAttempt(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	for i, c := range []int64{1000, 1500} { // two grants
		if _, err := f.svc.SetAllowance(ctx, f.admin, f.tn.Account.ID, c, int64(i)); err != nil {
			t.Fatal(err)
		}
	}
	voids := 0
	f.meter.SetBefore(func(_ context.Context, op string) error {
		if op == "VoidGrant" {
			voids++
			if voids == 2 {
				return fmt.Errorf("%w: cut", usage.ErrUnavailable)
			}
		}
		return nil
	})
	a, err := f.svc.SetAllowance(ctx, f.admin, f.tn.Account.ID, 400, 2)
	if err != nil || a.MeterState != usage.AllowanceWaiting {
		t.Fatalf("cut decrease = %+v, %v; want saved and waiting", a, err)
	}
	if got := f.live(t); got == 400 {
		t.Fatal("the cut decrease was not cut")
	}
	f.meter.SetBefore(nil)
	f.due()
	f.drain(t)
	if got := f.state(t); got != usage.AllowanceApplied || f.live(t) != 400 {
		t.Fatalf("state %q, meter %v; want applied and 400", got, f.live(t))
	}
}

// A plan that manages the grants refuses the save: the error is today's, the previous row is back as it was, and it waits until the
// background confirms it, which marks it refused and stops.
func TestAPlanRefusalRestoresThePreviousRowAndTheBackgroundMarksItRefusedOnce(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	if _, err := f.svc.SetAllowance(ctx, f.admin, f.tn.Account.ID, 300, 0); err != nil {
		t.Fatal(err)
	}
	const row = `SELECT credits || '/' || version || '/' || updated_at::text || '/' || coalesce(updated_by::text, '') FROM usage_allowances`
	before := platformtest.Value[string](f.s.Env, row)
	f.meter.ManageByPlan(usage.CustomerKey(f.tn.Account.ID), 1000)
	if _, err := f.svc.SetAllowance(ctx, f.admin, f.tn.Account.ID, 500, 1); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("err = %v, want failed precondition", err)
	}
	if after := platformtest.Value[string](f.s.Env, row); after != before {
		t.Fatalf("row %q, want the previous %q", after, before)
	}
	if got := f.state(t); got != usage.AllowanceWaiting {
		t.Fatalf("restored state = %q, want waiting for the background to confirm it", got)
	}
	f.drain(t)
	if got := f.state(t); got != usage.AllowanceRefusedByPlan {
		t.Fatalf("state = %q, want refused by the plan", got)
	}
	attempts := f.s.Env.Count(`SELECT attempts FROM usage_allowances`)
	calls := f.meter.Calls["ListGrants"]
	f.due()
	f.drain(t)
	if f.s.Env.Count(`SELECT attempts FROM usage_allowances`) != attempts || f.meter.Calls["ListGrants"] != calls {
		t.Fatal("a refused row was tried again")
	}
}

// ClearAllowance while a refused save still holds its claim: the restore is fenced and brings no row back.
func TestClearAllowanceDuringAHeldClaimIsNotUndoneByTheRestore(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	if _, err := f.svc.SetAllowance(ctx, f.admin, f.tn.Account.ID, 300, 0); err != nil {
		t.Fatal(err)
	}
	f.meter.ManageByPlan(usage.CustomerKey(f.tn.Account.ID), 1000)
	g := block(f.meter, "CreateGrant")
	r := f.setAsync(f.svc, 500, 1)
	<-g.entered
	if err := f.svc.ClearAllowance(ctx, f.tn.Account.ID); err != nil {
		t.Fatal(err)
	}
	close(g.open)
	if res := <-r; !errors.Is(res.err, core.ErrFailedPrecondition) {
		t.Fatalf("err = %v, want failed precondition", res.err)
	}
	if n := f.s.Env.Count(`SELECT count(*) FROM usage_allowances`); n != 0 {
		t.Fatal("the restore brought a cleared allowance back")
	}
}

// ReapplyAllowance does not change the meter while another caller holds the claim: the row waits, the holder's late record cannot
// mark it applied, and the background applies it.
func TestReapplyAllowanceDoesNotRunWhileAnotherClaimIsHeld(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	g := block(f.meter, "CreateGrant")
	r := f.setAsync(f.svc, 700, 0)
	<-g.entered
	lists := f.meter.Calls["ListGrants"]
	if err := f.svc.ReapplyAllowance(f.s.Env.Ctx(), f.tn.Account.ID); err != nil {
		t.Fatal(err)
	}
	if f.meter.Calls["ListGrants"] != lists {
		t.Fatal("the re-apply called the meter while another caller held the claim")
	}
	close(g.open)
	if res := <-r; res.err != nil || res.a.MeterState != usage.AllowanceWaiting {
		t.Fatalf("holder = %+v, %v; want waiting (its record missed)", res.a, res.err)
	}
	if n := f.s.Env.Count(`SELECT count(*) FROM usage_allowances WHERE claim_token IS NULL AND claim_until IS NULL`); n != 1 {
		t.Fatal("the holder whose record missed kept its claim")
	}
	f.drain(t)
	if got := f.state(t); got != usage.AllowanceApplied || f.live(t) != 700 {
		t.Fatalf("state %q, meter %v; want applied and 700", got, f.live(t))
	}
}

// A suspension read that fails does not leave a committed save with a held claim: the read comes before the save, so nothing can
// fail between the commit and the apply (robotelos/robotelos#764). The read is made to fail by a lock that holds it past the
// request's deadline.
func TestASuspensionReadThatFailsLeavesNoSaveAndNoClaim(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	lock, err := f.s.Env.Admin.Begin(f.s.Env.Ctx())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Rollback(context.Background()) }()
	if _, err := lock.Exec(f.s.Env.Ctx(), `LOCK TABLE usage_suspensions IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(f.s.Env.Ctx(), 500*time.Millisecond)
	defer cancel()
	if _, err := f.svc.SetAllowance(ctx, f.admin, f.tn.Account.ID, 100, 0); err == nil {
		t.Fatal("set succeeded although the suspension could not be read")
	}
	if err := lock.Rollback(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := f.s.Env.Count(`SELECT count(*) FROM usage_allowances`); n != 0 {
		t.Fatalf("%d rows saved; a failed request must save nothing, or hold no claim on what it saved", n)
	}
	if n := f.meter.Calls["CreateGrant"]; n != 0 {
		t.Fatalf("the meter was called %d times for a failed request", n)
	}
}

// ReapplyAllowance on an account that a plan now manages: the one grant call is refused, the caller gets today's error, the row is
// marked refused with its claim released, and the background neither calls the meter nor counts an attempt again.
func TestReapplyAllowanceOnAPlanIsRefusedAndNotTriedAgain(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	key := usage.CustomerKey(f.tn.Account.ID)
	if a, err := f.svc.SetAllowance(ctx, f.admin, f.tn.Account.ID, 500, 0); err != nil || a.MeterState != usage.AllowanceApplied {
		t.Fatalf("set = %+v, %v; want applied", a, err)
	}
	f.meter.ManageByPlan(key, 1000)
	grants, voids := f.meter.Calls["CreateGrant"], f.meter.Calls["VoidGrant"]
	if err := f.svc.ReapplyAllowance(ctx, f.tn.Account.ID); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("err = %v, want failed precondition", err)
	}
	if got := f.meter.Calls["CreateGrant"] - grants; got != 1 {
		t.Fatalf("the re-apply made %d grant calls, want exactly the one the plan refused", got)
	}
	if got := f.meter.Calls["VoidGrant"] - voids; got != 0 {
		t.Fatalf("the re-apply made %d void calls, want none", got)
	}
	if got := f.state(t); got != usage.AllowanceRefusedByPlan {
		t.Fatalf("state = %q, want refused by the plan", got)
	}
	if n := f.s.Env.Count(`SELECT count(*) FROM usage_allowances WHERE claim_token IS NULL AND claim_until IS NULL`); n != 1 {
		t.Fatal("the refused re-apply kept its claim")
	}
	if got := f.live(t); got != 0 { // before the baseline below: live() itself calls ListGrants
		t.Fatalf("the meter holds %v of our credits after the refusal, want none", got)
	}
	attempts := f.s.Env.Count(`SELECT attempts FROM usage_allowances`)
	lists, grants := f.meter.Calls["ListGrants"], f.meter.Calls["CreateGrant"]
	f.due()
	f.drain(t)
	if got := f.meter.Calls["ListGrants"]; got != lists {
		t.Fatalf("the background read the grants %d times for a refused row", got-lists)
	}
	if got := f.meter.Calls["CreateGrant"]; got != grants {
		t.Fatalf("the background made %d grant calls for a refused row", got-grants)
	}
	if got := f.s.Env.Count(`SELECT attempts FROM usage_allowances`); got != attempts {
		t.Fatalf("attempts = %d, want %d unchanged", got, attempts)
	}
}

// ReapplyAllowance while the meter is down returns no error: the row waits with one failed attempt and its claim released, no grant
// is made, and the background applies the 500 once the meter is back.
func TestReapplyAllowanceWhileTheMeterIsDownWaitsAndIsAppliedLater(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	ctx := f.s.Env.Ctx()
	if a, err := f.svc.SetAllowance(ctx, f.admin, f.tn.Account.ID, 500, 0); err != nil || a.MeterState != usage.AllowanceApplied {
		t.Fatalf("set = %+v, %v; want applied", a, err)
	}
	f.meter.DropEntitlement(usage.CustomerKey(f.tn.Account.ID))
	f.meter.Down = true
	grants := f.meter.Calls["CreateGrant"]
	if err := f.svc.ReapplyAllowance(ctx, f.tn.Account.ID); err != nil {
		t.Fatalf("re-apply while the meter is down = %v, want no error", err)
	}
	if got := f.state(t); got != usage.AllowanceWaiting {
		t.Fatalf("state = %q, want waiting", got)
	}
	if n := f.s.Env.Count(`SELECT attempts FROM usage_allowances WHERE claim_token IS NULL AND claim_until IS NULL AND last_error <> ''`); n != 1 {
		t.Fatalf("attempts = %d, want one failed attempt recorded and the claim released", n)
	}
	if got := f.meter.Calls["CreateGrant"]; got != grants {
		t.Fatalf("%d grant calls were made while the meter was down", got-grants)
	}
	f.meter.Down = false
	f.due()
	f.drain(t)
	if got := f.state(t); got != usage.AllowanceApplied || f.live(t) != 500 {
		t.Fatalf("after the meter is back: state %q, meter %v; want applied and 500", got, f.live(t))
	}
}

// An entitlement that cannot be made does not lose the save: it stands and waits with one failed attempt, no grant is made, and the
// background applies the 500 (not 0, not 1000) once the entitlement can be made.
func TestAnEntitlementThatCannotBeMadeLeavesTheAllowanceWaiting(t *testing.T) {
	f := newSvc(t)
	f.ready(t)
	f.meter.DropEntitlement(usage.CustomerKey(f.tn.Account.ID))
	reached := 0
	f.meter.SetBefore(func(_ context.Context, op string) error {
		if op != "EnsureEntitlement" {
			return nil
		}
		reached++
		return fmt.Errorf("%w: cannot make the entitlement", usage.ErrUnavailable)
	})
	t.Cleanup(func() { f.meter.SetBefore(nil) })
	a, err := f.svc.SetAllowance(f.s.Env.Ctx(), f.admin, f.tn.Account.ID, 500, 0)
	if err != nil || a.Version != 1 || a.MeterState != usage.AllowanceWaiting {
		t.Fatalf("set = %+v, %v; want saved and waiting", a, err)
	}
	if reached != 1 {
		t.Fatalf("the entitlement was tried %d times, want once: the test did not reach the branch", reached)
	}
	if got := f.meter.Calls["CreateGrant"]; got != 0 {
		t.Fatalf("%d grant calls were made without an entitlement", got)
	}
	if n := f.s.Env.Count(`SELECT attempts FROM usage_allowances WHERE claim_token IS NULL AND claim_until IS NULL AND last_error <> ''`); n != 1 {
		t.Fatalf("attempts = %d, want one failed attempt recorded and the claim released", n)
	}
	f.meter.SetBefore(nil)
	f.due()
	f.drain(t)
	if got := f.state(t); got != usage.AllowanceApplied || f.live(t) != 500 {
		t.Fatalf("after the entitlement can be made: state %q, meter %v; want applied and 500", got, f.live(t))
	}
}
