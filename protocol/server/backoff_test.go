// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
)

// The wait doubles from the base up to the cap, and the jitter spreads it around that value, so
// workers that failed together do not come back together.
func TestExponentialBackoff(t *testing.T) {
	const base, ceiling = 500 * time.Millisecond, 30 * time.Second
	mid := exponential(base, ceiling, 0.2, func() float64 { return 0.5 }) // no jitter at the middle
	for n, want := range map[int]time.Duration{1: base, 2: 2 * base, 3: 4 * base, 6: 32 * base, 7: ceiling, 8: ceiling, 100: ceiling, 1 << 30: ceiling} {
		if got := mid(n); got != want {
			t.Errorf("n=%d: %v, want %v", n, got, want)
		}
	}
	if mid(0) != base || mid(-3) != base {
		t.Errorf("a count below one must wait the base: %v %v", mid(0), mid(-3))
	}
	low := exponential(base, ceiling, 0.2, func() float64 { return 0 })
	high := exponential(base, ceiling, 0.2, func() float64 { return 1 })
	if low(3) != 1600*time.Millisecond || high(3) != 2400*time.Millisecond {
		t.Errorf("jitter of 20%% around 2 s: %v to %v, want 1.6s to 2.4s", low(3), high(3))
	}
	if got := high(100); got > ceiling*12/10 {
		t.Errorf("the cap with jitter is %v, more than 20%% over %v", got, ceiling)
	}
}

func TestExponentialBackoffIsRandomByDefault(t *testing.T) {
	b := ExponentialBackoff(time.Second, time.Minute, 0.5)
	seen := map[time.Duration]bool{}
	for range 50 {
		d := b(3)
		if d < 2*time.Second || d > 6*time.Second {
			t.Fatalf("%v is outside 4 s plus or minus 50%%", d)
		}
		seen[d] = true
	}
	if len(seen) < 10 {
		t.Fatalf("only %d distinct waits in 50 draws: not spread", len(seen))
	}
}

// outageStore is a store that can be switched off for a time, on a virtual clock, and counts what
// the server does while it is.
type outageStore struct {
	store.Store
	claimDownUntil atomic.Int64 // unix nano: ClaimTurn fails until then
	viewDownUntil  atomic.Int64 // unix nano: View fails until then
	holdClaims     atomic.Bool  // ClaimTurn answers "no work", so that a message can be sent first
	viewFailures   atomic.Int64 // the next View calls fail, this many

	claims, releases, budgetSpent atomic.Int64

	mu       sync.Mutex
	failedAt map[string][]time.Time // when each worker's claim failed
}

var errDown = errors.New("database down")

func (o *outageStore) down(until *atomic.Int64) bool { return time.Now().UnixNano() < until.Load() }

func (o *outageStore) ClaimTurn(ctx context.Context, owner string, lease time.Duration) (*store.Turn, error) {
	o.claims.Add(1)
	if o.down(&o.claimDownUntil) {
		o.mu.Lock()
		if o.failedAt == nil {
			o.failedAt = map[string][]time.Time{}
		}
		o.failedAt[owner] = append(o.failedAt[owner], time.Now())
		o.mu.Unlock()
		return nil, errDown
	}
	if o.holdClaims.Load() {
		return nil, nil
	}
	return o.Store.ClaimTurn(ctx, owner, lease)
}

func (o *outageStore) View(ctx context.Context, id string, fn func(store.Reader) error) error {
	if o.viewFailures.Add(-1) >= 0 {
		return errDown
	}
	o.viewFailures.Store(0) // it went below zero: nothing left to fail
	if o.down(&o.viewDownUntil) {
		return errDown
	}
	return o.Store.View(ctx, id, fn)
}

func (o *outageStore) ReleaseTurn(ctx context.Context, conv, turn, owner string, maxReleases int) error {
	o.releases.Add(1)
	err := o.Store.ReleaseTurn(ctx, conv, turn, owner, maxReleases)
	if errors.Is(err, store.ErrReleaseBudgetSpent) {
		o.budgetSpent.Add(1)
	}
	return err
}

// outageCfg is a worker with a wait that doubles from 500 ms to 30 s and has no jitter, so that
// the timeline of a test is exact.
func outageCfg() Config {
	return Config{
		Workers: 1, TurnPoll: 500 * time.Millisecond, Agents: []AgentSpec{{}},
		Backoff: ExponentialBackoff(500*time.Millisecond, 30*time.Second, 0),
	}
}

// While the store cannot hand out turns, a worker asks less and less often instead of every poll
// interval, and when the store is back it works at once and asks eagerly again at the next outage.
// On a virtual clock the counts are exact: a fixed poll made 120 attempts in a minute.
func TestWorkerBacksOffWhileTheStoreCannotHandOutTurns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := &outageStore{Store: memstore.New()}
		h := newTurnHarness(t, o, outageCfg(), &scriptedAgent{})
		h.send("m1", "first")
		time.Sleep(time.Second) // the turn is claimed and answered
		synctest.Wait()
		if got := h.agentResults(); len(got) != 1 || got[0] != "ok" {
			t.Fatalf("before the outage: %v", got)
		}

		start := o.claims.Load()
		o.claimDownUntil.Store(time.Now().Add(60 * time.Second).UnixNano())
		time.Sleep(60 * time.Second)
		synctest.Wait()
		t.Logf("claim attempts in the 60 s outage: %d", o.claims.Load()-start)
		if attempts := o.claims.Load() - start; attempts > 10 || attempts < 5 {
			t.Fatalf("%d claim attempts in a 60 s outage; a fixed 500 ms poll makes 120, backoff about 8", attempts)
		}

		h.send("m2", "second") // queued during the outage; claimed when the store is back
		time.Sleep(45 * time.Second)
		synctest.Wait()
		if got := h.agentResults(); len(got) != 2 || got[1] != "ok" {
			t.Fatalf("the worker did not recover within 45 s of the end of the outage: %v", got)
		}

		// A new outage starts from the short wait again: the old, long wait must be forgotten.
		start = o.claims.Load()
		o.claimDownUntil.Store(time.Now().Add(3 * time.Second).UnixNano())
		time.Sleep(3 * time.Second)
		synctest.Wait()
		if attempts := o.claims.Load() - start; attempts < 3 {
			t.Fatalf("%d attempts in the first 3 s of a new outage: the wait was not reset", attempts)
		}

		// And once more, after nothing but idle polls since the last outage: an idle poll forgets it too.
		time.Sleep(10 * time.Second)
		start = o.claims.Load()
		o.claimDownUntil.Store(time.Now().Add(3 * time.Second).UnixNano())
		time.Sleep(3 * time.Second)
		synctest.Wait()
		if attempts := o.claims.Load() - start; attempts < 3 {
			t.Fatalf("%d attempts in a third outage after idle polls: an idle poll did not reset the wait", attempts)
		}
	})
}

// A turn whose history cannot be read is given back, and a worker that keeps getting the same
// failure waits longer each time. A 15 s outage used to burn the whole release budget of ten
// (a release every second); with backoff there are a handful of releases, the budget is not
// spent, and the turn is answered once the store is back.
func TestReleasedTurnSurvivesAnOutageOfTheStore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := &outageStore{Store: memstore.New()}
		h := newTurnHarness(t, o, outageCfg(), &scriptedAgent{})
		o.holdClaims.Store(true)
		h.send("m1", "hello") // queued, not yet claimed
		o.viewDownUntil.Store(time.Now().Add(15 * time.Second).UnixNano())
		o.holdClaims.Store(false)

		time.Sleep(15 * time.Second)
		synctest.Wait()
		t.Logf("releases in the 15 s outage: %d", o.releases.Load())
		if got := o.releases.Load(); got > 6 || got < 2 {
			t.Fatalf("%d releases in a 15 s outage; a fixed poll made 12, the budget is 10", got)
		}
		time.Sleep(45 * time.Second)
		synctest.Wait()
		if got := h.agentResults(); len(got) != 1 || got[0] != "ok" {
			t.Fatalf("the turn was not answered after the outage: %v", got)
		}
		if o.budgetSpent.Load() != 0 {
			t.Fatalf("the release budget was spent %d times", o.budgetSpent.Load())
		}
	})
}

// The wait is forgotten when a turn has run. Claims fail for 61 s (seven failures, then a 30 s
// wait: the next claim is at 61.5 s). Then the first turn runs, and the second turn's history
// cannot be read once: it is given back and waits the short wait, not the 30 s the outage had built
// up. Both are answered by 66 s; without the reset the second turn waits until 92 s.
func TestBackoffIsForgottenAfterATurnRan(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := &outageStore{Store: memstore.New()}
		agent := &scriptedAgent{steps: []func(context.Context) (protocol.AgentTurn, error){
			func(context.Context) (protocol.AgentTurn, error) {
				o.viewFailures.Store(5) // the next turn's first history read (five tries) fails
				return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart("ok")}}, nil
			},
		}}
		h := newTurnHarness(t, o, outageCfg(), agent)
		o.holdClaims.Store(true)
		h.send("m1", "one")
		h.send("m2", "two")
		o.claimDownUntil.Store(time.Now().Add(61 * time.Second).UnixNano())
		o.holdClaims.Store(false)
		time.Sleep(66 * time.Second)
		synctest.Wait()
		if got := h.agentResults(); len(got) != 2 {
			t.Fatalf("by 66 s both turns must be answered, got %v: the wait was not forgotten after the first turn ran", got)
		}
		if o.releases.Load() != 1 {
			t.Fatalf("%d releases, want exactly one", o.releases.Load())
		}
	})
}

// The wait comes from Config.Backoff when one is given: a fixed second makes ten attempts in a
// ten second outage, where the default would make about five.
func TestConfiguredBackoffIsUsed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := &outageStore{Store: memstore.New()}
		cfg := outageCfg()
		cfg.Backoff = func(int) time.Duration { return time.Second }
		newTurnHarness(t, o, cfg, &scriptedAgent{})
		time.Sleep(time.Second)
		start := o.claims.Load()
		o.claimDownUntil.Store(time.Now().Add(10 * time.Second).UnixNano())
		time.Sleep(10 * time.Second)
		synctest.Wait()
		if attempts := o.claims.Load() - start; attempts < 9 || attempts > 11 {
			t.Fatalf("%d attempts in 10 s with a fixed one second wait, want 10", attempts)
		}
	})
}

// With no Backoff configured the wait is exponential from TurnPoll up to 30 s: attempts at about
// 0, 0.5, 1.5, 3.5, 7.5 and 15.5 s in a 20 s outage, and not one every poll.
func TestDefaultBackoffIsExponentialFromTheTurnPoll(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := &outageStore{Store: memstore.New()}
		cfg := outageCfg()
		cfg.Backoff = nil
		newTurnHarness(t, o, cfg, &scriptedAgent{})
		time.Sleep(time.Second)
		start := o.claims.Load()
		o.claimDownUntil.Store(time.Now().Add(20 * time.Second).UnixNano())
		time.Sleep(20 * time.Second)
		synctest.Wait()
		if attempts := o.claims.Load() - start; attempts < 4 || attempts > 8 {
			t.Fatalf("%d attempts in a 20 s outage with the default wait, want about 6 (a fixed poll makes 40)", attempts)
		}
	})
}

// Workers that failed together do not come back together: with the default wait, eight workers
// in one outage retry at different moments. Without jitter every one of them would retry at the
// same instant, and a recovering database would meet them all at once.
func TestDefaultBackoffSpreadsTheWorkers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := &outageStore{Store: memstore.New()}
		cfg := outageCfg()
		cfg.Backoff = nil
		cfg.Workers = 8
		newTurnHarness(t, o, cfg, &scriptedAgent{})
		time.Sleep(time.Second)
		o.claimDownUntil.Store(time.Now().Add(3 * time.Second).UnixNano())
		time.Sleep(3 * time.Second)
		synctest.Wait()
		o.mu.Lock()
		defer o.mu.Unlock()
		second := map[time.Time]bool{}
		for owner, ts := range o.failedAt {
			if len(ts) < 2 {
				t.Fatalf("worker %s retried %d times in 3 s", owner, len(ts))
			}
			second[ts[1]] = true
		}
		if len(second) < 6 {
			t.Fatalf("eight workers retried at only %d different moments: no jitter", len(second))
		}
	})
}
