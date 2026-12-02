// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/memstore"
)

// flaky is an agent that fails on demand and counts the calls that reach it.
type flaky struct {
	calls, resumes atomic.Int64
	downCalls      atomic.Int64 // calls that reached the provider while it was down
	fail           atomic.Bool
	err            error
	block          chan struct{} // when set, a call waits for it to close
	started        chan struct{} // a call announces itself here when block is set
}

var errProvider = errors.New("provider down")

func (f *flaky) Reply(ctx context.Context, _ []protocol.Event) (protocol.AgentTurn, error) {
	f.calls.Add(1)
	if f.block != nil {
		f.started <- struct{}{}
		select {
		case <-f.block:
		case <-ctx.Done():
			return protocol.AgentTurn{}, ctx.Err()
		}
	}
	if f.fail.Load() {
		f.downCalls.Add(1)
		if f.err != nil {
			return protocol.AgentTurn{}, f.err
		}
		return protocol.AgentTurn{}, errProvider
	}
	return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart("ok")}}, nil
}

func (f *flaky) Resume(context.Context, []protocol.Event, protocol.ApprovalRequest, bool) (protocol.AgentTurn, error) {
	f.resumes.Add(1)
	if f.fail.Load() {
		return protocol.AgentTurn{}, errProvider
	}
	return protocol.AgentTurn{}, nil
}

func newBreaker(inner Agent, c *clock, mod func(*BreakerConfig)) *CircuitBreaker {
	cfg := BreakerConfig{Threshold: 3, Cooldown: 10 * time.Second, Now: c.now}
	if mod != nil {
		mod(&cfg)
	}
	return NewCircuitBreaker(inner, cfg)
}

func reply(b *CircuitBreaker) error {
	_, err := b.Reply(context.Background(), nil)
	return err
}

// The breaker passes calls through while it is closed, counts failures in a row (a success starts
// the count again), and opens at the threshold. Open, it does not call the provider at all and says
// when it will try again.
func TestBreakerOpensAfterConsecutiveFailures(t *testing.T) {
	c := newClock()
	f := &flaky{}
	b := newBreaker(f, c, nil)
	f.fail.Store(true)
	_ = reply(b)
	_ = reply(b)
	f.fail.Store(false)
	if err := reply(b); err != nil {
		t.Fatalf("a call while closed must pass through: %v", err)
	}
	f.fail.Store(true) // two failures, a success, now two more: the count had started again
	_ = reply(b)
	_ = reply(b)
	if b.State() != BreakerClosed {
		t.Fatalf("the state is %v after 2 failures since the last success, want closed", b.State())
	}
	if err := reply(b); !errors.Is(err, errProvider) {
		t.Fatalf("the third failure in a row must reach the caller as it is: %v", err)
	}
	if b.State() != BreakerOpen {
		t.Fatalf("the state is %v after 3 failures in a row, want open", b.State())
	}
	before := f.calls.Load()
	err := reply(b)
	if !errors.Is(err, ErrAgentUnavailable) {
		t.Fatalf("an open breaker answered %v, want ErrAgentUnavailable", err)
	}
	if f.calls.Load() != before {
		t.Fatal("an open breaker called the provider")
	}
	if got := err.Error(); got == ErrAgentUnavailable.Error() {
		t.Fatalf("the error does not say when the breaker tries again: %q", got)
	}
}

// After the cooldown one call is let through as a trial. If it succeeds the breaker closes; if it
// fails the breaker opens again for a full cooldown. While the trial is out, other calls are
// refused: a provider that is struggling is not helped by a crowd.
func TestBreakerTrialAfterTheCooldown(t *testing.T) {
	c := newClock()
	f := &flaky{}
	f.fail.Store(true)
	b := newBreaker(f, c, nil)
	for range 3 {
		_ = reply(b)
	}
	c.t = c.t.Add(9 * time.Second)
	if err := reply(b); !errors.Is(err, ErrAgentUnavailable) {
		t.Fatalf("before the cooldown is over: %v", err)
	}
	c.t = c.t.Add(time.Second) // the cooldown of 10 s is over
	calls := f.calls.Load()
	if err := reply(b); !errors.Is(err, errProvider) || f.calls.Load() != calls+1 {
		t.Fatalf("the trial must reach the provider: %v, calls %d to %d", err, calls, f.calls.Load())
	}
	if b.State() != BreakerOpen {
		t.Fatalf("a failed trial leaves the breaker %v, want open", b.State())
	}
	c.t = c.t.Add(9 * time.Second)
	if err := reply(b); !errors.Is(err, ErrAgentUnavailable) {
		t.Fatalf("a failed trial must start a full cooldown: %v", err)
	}
	c.t = c.t.Add(time.Second)
	f.fail.Store(false)
	if err := reply(b); err != nil {
		t.Fatalf("the second trial succeeds: %v", err)
	}
	if b.State() != BreakerClosed {
		t.Fatalf("a successful trial leaves the breaker %v, want closed", b.State())
	}
	f.fail.Store(true)
	_ = reply(b)
	_ = reply(b)
	if b.State() != BreakerClosed {
		t.Fatal("the failure count was not reset when the breaker closed")
	}
}

func TestBreakerLetsOnlyOneTrialThrough(t *testing.T) {
	c := newClock()
	f := &flaky{}
	f.fail.Store(true)
	b := newBreaker(f, c, nil)
	for range 3 {
		_ = reply(b)
	}
	c.t = c.t.Add(10 * time.Second)
	f.fail.Store(false)
	f.block, f.started = make(chan struct{}), make(chan struct{}, 4)
	var wg sync.WaitGroup
	var trialErr error
	wg.Go(func() { trialErr = reply(b) }) // the trial: it waits inside the provider
	<-f.started
	if b.State() != BreakerHalfOpen {
		t.Fatalf("state %v while the trial is out, want half-open", b.State())
	}
	calls := f.calls.Load()
	if err := reply(b); !errors.Is(err, ErrAgentUnavailable) || f.calls.Load() != calls {
		t.Fatalf("a second call during the trial: %v, calls %d to %d; want refused without a call", err, calls, f.calls.Load())
	}
	close(f.block)
	wg.Wait()
	if trialErr != nil || b.State() != BreakerClosed {
		t.Fatalf("trial: %v, state %v", trialErr, b.State())
	}
}

// What is a failure is the caller's to say. By default every error counts except a cancelled
// context: a shutdown or a lost lease says nothing about the provider.
func TestBreakerWhatCountsAsAFailure(t *testing.T) {
	c := newClock()
	f := &flaky{err: context.Canceled}
	f.fail.Store(true)
	b := newBreaker(f, c, nil)
	for range 10 {
		_ = reply(b)
	}
	if b.State() != BreakerClosed {
		t.Fatal("a cancelled context opened the breaker")
	}
	f.err = context.DeadlineExceeded // the time limit of a turn: a hanging provider is an outage
	for range 3 {
		_ = reply(b)
	}
	if b.State() != BreakerOpen {
		t.Fatal("timeouts did not open the breaker")
	}

	custom2 := &flaky{err: errors.New("the model refused")}
	custom2.fail.Store(true)
	cb := newBreaker(custom2, c, func(cfg *BreakerConfig) {
		cfg.IsFailure = func(err error) bool { return errors.Is(err, errProvider) }
	})
	for range 10 {
		_ = reply(cb)
	}
	if cb.State() != BreakerClosed {
		t.Fatal("an error the caller does not count as a failure opened the breaker")
	}
}

// A panic in the provider code is a failure like an error, and it goes on up to the caller, which
// has a guard for it.
func TestBreakerCountsAPanicAndRethrowsIt(t *testing.T) {
	c := newClock()
	b := newBreaker(panicAgent{}, c, nil)
	for i := range 3 {
		func() {
			defer func() {
				if recover() == nil {
					t.Fatalf("call %d: the panic did not reach the caller", i+1)
				}
			}()
			_ = reply(b)
		}()
	}
	if b.State() != BreakerOpen {
		t.Fatalf("three panics left the breaker %v, want open", b.State())
	}
}

type panicAgent struct{}

func (panicAgent) Reply(context.Context, []protocol.Event) (protocol.AgentTurn, error) {
	panic("boom")
}

func (panicAgent) Resume(context.Context, []protocol.Event, protocol.ApprovalRequest, bool) (protocol.AgentTurn, error) {
	panic("boom")
}

// Reply and Resume are the same provider: one state for both, and every change is announced.
func TestBreakerSharesItsStateAndAnnouncesChanges(t *testing.T) {
	c := newClock()
	f := &flaky{}
	f.fail.Store(true)
	var changes []string
	b := newBreaker(f, c, func(cfg *BreakerConfig) {
		cfg.OnChange = func(from, to BreakerState) { changes = append(changes, fmt.Sprintf("%v>%v", from, to)) }
	})
	_ = reply(b)
	_ = reply(b)
	_, _ = b.Resume(context.Background(), nil, protocol.ApprovalRequest{}, true) // the third failure, through Resume
	if b.State() != BreakerOpen {
		t.Fatalf("failures through Reply and Resume are counted together: %v", b.State())
	}
	if _, err := b.Resume(context.Background(), nil, protocol.ApprovalRequest{}, true); !errors.Is(err, ErrAgentUnavailable) {
		t.Fatalf("Resume while open: %v", err)
	}
	c.t = c.t.Add(10 * time.Second)
	f.fail.Store(false)
	_ = reply(b)
	want := []string{"closed>open", "open>half-open", "half-open>closed"}
	if fmt.Sprint(changes) != fmt.Sprint(want) {
		t.Fatalf("changes %v, want %v", changes, want)
	}
}

func TestBreakerDefaults(t *testing.T) {
	b := NewCircuitBreaker(&flaky{}, BreakerConfig{})
	if b.cfg.Threshold != 5 || b.cfg.Cooldown != 30*time.Second || b.cfg.Now == nil || b.cfg.IsFailure == nil {
		t.Fatalf("defaults: %+v", b.cfg)
	}
}

// --- the server ---

// The server gives a turn back when its agent says it cannot work now, instead of failing it, and
// the agent is called again after the backoff.
func TestUnavailableAgentReleasesTheTurnInsteadOfFailingIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		unavailable := fmt.Errorf("the model provider is down: %w", ErrAgentUnavailable)
		f := &flaky{err: unavailable}
		f.fail.Store(true)
		h := newTurnHarness(t, memstore.New(), outageCfg(), f)
		h.send("m1", "hello")
		time.Sleep(3 * time.Second)
		synctest.Wait()
		if got := h.agentResults(); len(got) != 0 {
			t.Fatalf("a turn was ended while its agent was unavailable: %v", got)
		}
		if f.calls.Load() < 2 {
			t.Fatalf("the agent was called %d times: the turn was not given back and tried again", f.calls.Load())
		}
		if got := h.faults()[faultUnavailable]; got < 1 {
			t.Fatalf("faults %v: the unavailable agent was not counted", h.faults())
		}
		f.fail.Store(false)
		time.Sleep(40 * time.Second)
		synctest.Wait()
		if got := h.agentResults(); len(got) != 1 || got[0] != "ok" {
			t.Fatalf("after the agent was back: %v", got)
		}
	})
}

type outage struct {
	downCalls, failed, answered int // calls that reached the provider while it was down; turns by result
}

// The evidence for the breaker. The provider is down for 60 s while 20 messages come in, one a
// second. Without a breaker every turn calls the provider, fails, and ends as failed. With one
// the provider is called a handful of times; the turns that arrive while the breaker is open are
// given back, and answered once the provider is back, instead of lost.
func TestBreakerHoldsBackTheProviderDuringAnOutage(t *testing.T) {
	run := func(t *testing.T, withBreaker bool) (o outage) {
		t.Helper()
		synctest.Test(t, func(t *testing.T) {
			t.Helper()
			f := &flaky{}
			f.fail.Store(true)
			var agent Agent = f
			if withBreaker {
				agent = NewCircuitBreaker(f, BreakerConfig{Threshold: 5, Cooldown: 30 * time.Second})
			}
			h := newTurnHarness(t, memstore.New(), outageCfg(), agent)
			for i := range 20 {
				h.send(fmt.Sprintf("m%d", i), fmt.Sprintf("n%d", i))
				if i == 19 {
					break
				}
				time.Sleep(time.Second)
			}
			time.Sleep(40 * time.Second) // 60 s since the first message: the provider comes back
			f.fail.Store(false)
			time.Sleep(200 * time.Second)
			synctest.Wait()
			o.downCalls = int(f.downCalls.Load())
			for _, r := range h.agentResults() {
				switch r {
				case "failed":
					o.failed++
				case "ok":
					o.answered++
				}
			}
		})
		return o
	}

	without := run(t, false)
	with := run(t, true)
	t.Logf("without a breaker: %+v", without)
	t.Logf("with a breaker:    %+v", with)

	if without.downCalls != 20 || without.failed != 20 {
		t.Errorf("without a breaker every turn calls the provider and fails: %+v", without)
	}
	if with.downCalls < 6 || with.downCalls > 8 {
		t.Errorf("with a breaker %d calls reached the provider while it was down, want the 5 that opened the breaker and a trial or two", with.downCalls)
	}
	if with.failed > 8 {
		t.Errorf("with a breaker %d turns failed; want those that met the real error (5) and a failed trial", with.failed)
	}
	if with.failed+with.answered != 20 {
		t.Errorf("with a breaker %d of 20 turns have a result; none may be lost: %+v", with.failed+with.answered, with)
	}
	if with.answered < 12 {
		t.Errorf("with a breaker only %d turns were answered after the outage", with.answered)
	}
}
