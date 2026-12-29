// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/robotelos/robotelos/protocol"
)

// ErrAgentUnavailable is what an agent returns, wrapped or as it is, when it cannot work now: its
// model provider is down, or a circuit breaker in front of it is open. The server gives the turn
// back to the queue, to be tried again after a backoff, instead of ending it as failed: the message
// is not lost to an outage that is likely to pass. A turn that is given back too often still ends
// as failed, through the release budget and the attempt limit.
var ErrAgentUnavailable = errors.New("the agent is unavailable")

// BreakerState is where a circuit breaker stands.
type BreakerState int

// The states of a circuit breaker.
const (
	BreakerClosed   BreakerState = iota // calls pass through
	BreakerOpen                         // calls are refused without reaching the agent
	BreakerHalfOpen                     // one trial call is out, to find out whether the agent is back
)

func (s BreakerState) String() string {
	switch s {
	case BreakerClosed:
		return "closed"
	case BreakerOpen:
		return "open"
	case BreakerHalfOpen:
		return "half-open"
	}
	return fmt.Sprintf("BreakerState(%d)", int(s))
}

// BreakerConfig says when a breaker opens and for how long.
type BreakerConfig struct {
	// Threshold is how many failures in a row open the breaker. Zero selects 5.
	Threshold int
	// Cooldown is how long an open breaker refuses calls before it lets one trial through. Zero
	// selects 30 seconds.
	Cooldown time.Duration
	// IsFailure says whether an error from the agent counts as a failure of the provider. Nil
	// selects every error except a cancelled context, which says nothing about the provider (a
	// shutdown, a lost lease). A timeout counts: a provider that hangs is an outage.
	IsFailure func(error) bool
	// OnChange, if set, is told of every change of state, for a metric or a log line. It is called
	// without the breaker's lock held and must not call back into the breaker.
	OnChange func(from, to BreakerState)
	// Now is the clock. Nil selects time.Now.
	Now func() time.Time
}

// CircuitBreaker is an Agent that guards another. While the agent works it passes calls through.
// When it fails Threshold times in a row the breaker opens and refuses calls with
// ErrAgentUnavailable, without calling the agent, for Cooldown. Then it lets one call through as a
// trial: if it succeeds the breaker closes, if it fails the breaker opens for another Cooldown.
//
// It is for an agent whose work depends on a provider that can be down. Without it every turn
// waits for the provider to fail, up to the time limit of a turn, and adds its call to the load
// of a provider that is struggling.
type CircuitBreaker struct {
	inner Agent
	cfg   BreakerConfig

	mu       sync.Mutex
	state    BreakerState
	failures int       // in a row, while closed
	until    time.Time // when an open breaker lets a trial through
}

// NewCircuitBreaker guards inner.
func NewCircuitBreaker(inner Agent, cfg BreakerConfig) *CircuitBreaker {
	if cfg.Threshold <= 0 {
		cfg.Threshold = 5
	}
	if cfg.Cooldown <= 0 {
		cfg.Cooldown = 30 * time.Second
	}
	if cfg.IsFailure == nil {
		cfg.IsFailure = func(err error) bool { return !errors.Is(err, context.Canceled) }
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &CircuitBreaker{inner: inner, cfg: cfg}
}

// State is where the breaker stands now. An open breaker whose cooldown has passed still reads open
// until the next call turns it into the trial.
func (b *CircuitBreaker) State() BreakerState {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.state
}

// Reply calls the agent through the breaker.
func (b *CircuitBreaker) Reply(ctx context.Context, history []protocol.Event) (protocol.AgentTurn, error) {
	return call(b, func() (protocol.AgentTurn, error) { return b.inner.Reply(ctx, history) })
}

// Resume calls the agent through the breaker. Reply and Resume share one state: they reach the same
// provider.
func (b *CircuitBreaker) Resume(ctx context.Context, history []protocol.Event, req protocol.ApprovalRequest, approved bool) (protocol.AgentTurn, error) {
	return call(b, func() (protocol.AgentTurn, error) { return b.inner.Resume(ctx, history, req, approved) })
}

// Press implements Presser for an agent that takes presses (TakesPresses).
func (b *CircuitBreaker) Press(ctx context.Context, history []protocol.Event, press protocol.Event) (protocol.AgentTurn, error) {
	p, ok := b.inner.(Presser)
	if !ok {
		return protocol.AgentTurn{}, errors.New("the agent takes no presses")
	}
	return call(b, func() (protocol.AgentTurn, error) { return p.Press(ctx, history, press) })
}

// TakesPresses says whether the agent behind the breaker takes presses.
func (b *CircuitBreaker) TakesPresses() bool { return takesPresses(b.inner) }

func call(b *CircuitBreaker, f func() (protocol.AgentTurn, error)) (turn protocol.AgentTurn, err error) {
	trial, refused := b.admit()
	if refused != nil {
		return protocol.AgentTurn{}, refused
	}
	finished := false
	defer func() {
		if !finished { // the agent panicked: that is a failure, and the panic goes on up
			b.record(trial, true)
		}
	}()
	turn, err = f()
	finished = true
	b.record(trial, err != nil && b.cfg.IsFailure(err))
	return turn, err
}

// admit decides whether a call may reach the agent, and whether it is the trial.
func (b *CircuitBreaker) admit() (trial bool, refused error) {
	b.mu.Lock()
	switch b.state {
	case BreakerClosed:
		b.mu.Unlock()
		return false, nil
	case BreakerOpen:
		if !b.cfg.Now().Before(b.until) {
			b.state = BreakerHalfOpen
			b.mu.Unlock()
			b.changed(BreakerOpen, BreakerHalfOpen)
			return true, nil
		}
		wait := b.until.Sub(b.cfg.Now()).Round(time.Second)
		b.mu.Unlock()
		return false, fmt.Errorf("%w: the circuit breaker is open for another %s", ErrAgentUnavailable, wait)
	default: // half-open: a trial is out
		b.mu.Unlock()
		return false, fmt.Errorf("%w: the circuit breaker is testing whether the agent is back", ErrAgentUnavailable)
	}
}

// record counts the outcome of a call that reached the agent.
func (b *CircuitBreaker) record(trial, failed bool) {
	b.mu.Lock()
	from := b.state
	switch {
	case trial && failed:
		b.state, b.until = BreakerOpen, b.cfg.Now().Add(b.cfg.Cooldown)
	case trial:
		b.state, b.failures = BreakerClosed, 0
	case b.state != BreakerClosed:
		// a call that began before the breaker opened and ended after: its outcome is stale
	case failed:
		b.failures++
		if b.failures >= b.cfg.Threshold {
			b.state, b.until = BreakerOpen, b.cfg.Now().Add(b.cfg.Cooldown)
		}
	default:
		b.failures = 0
	}
	to := b.state
	b.mu.Unlock()
	if from != to {
		b.changed(from, to)
	}
}

func (b *CircuitBreaker) changed(from, to BreakerState) {
	if b.cfg.OnChange != nil {
		b.cfg.OnChange(from, to)
	}
}
