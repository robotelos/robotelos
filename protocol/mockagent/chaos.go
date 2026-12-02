// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mockagent

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"sync"

	"github.com/robotelos/robotelos/protocol"
)

// ErrInjected is the error a Chaos agent returns for an injected failure.
var ErrInjected = errors.New("mockagent: injected failure")

// Inner is the agent a Chaos wraps: the shape of the server's Agent port.
type Inner interface {
	Reply(ctx context.Context, history []protocol.Event) (protocol.AgentTurn, error)
	Resume(ctx context.Context, history []protocol.Event, req protocol.ApprovalRequest, approved bool) (protocol.AgentTurn, error)
}

// Chaos wraps an agent and, for a seeded share of the calls, fails, panics or stalls
// instead of calling it. It is for tests of the worker and the delivery under faults: the
// same Seed gives the same faults in the same order, so a failing run can be repeated.
//
// Each call draws one number. The rates are shares of the calls and must add up to at most 1.
// A stalled call blocks until its context ends and then returns the context's error, so
// what a test exercises is the server's time limit, not a leaked goroutine.
type Chaos struct {
	Inner Inner
	// Seed starts the random sequence.
	Seed uint64
	// FailRate, PanicRate and StallRate are the shares of calls that return ErrInjected,
	// panic, and block until the context ends.
	FailRate, PanicRate, StallRate float64

	once  sync.Once
	mu    sync.Mutex
	rng   *rand.Rand
	stats ChaosStats
}

// ChaosStats counts the calls and the faults injected so far.
type ChaosStats struct {
	Calls, Fails, Panics, Stalls int
}

// Stats returns the counts so far.
func (c *Chaos) Stats() ChaosStats {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stats
}

type fault int

const (
	none fault = iota
	failure
	panicking
	stall
)

// draw decides what the next call does.
func (c *Chaos) draw() (fault, error) {
	if c.FailRate+c.PanicRate+c.StallRate > 1 {
		return none, fmt.Errorf("mockagent: chaos rates add up to %.2f, more than 1", c.FailRate+c.PanicRate+c.StallRate)
	}
	c.once.Do(func() { c.rng = rand.New(rand.NewPCG(c.Seed, 0)) })
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stats.Calls++
	r := c.rng.Float64()
	switch {
	case r < c.PanicRate:
		c.stats.Panics++
		return panicking, nil
	case r < c.PanicRate+c.FailRate:
		c.stats.Fails++
		return failure, nil
	case r < c.PanicRate+c.FailRate+c.StallRate:
		c.stats.Stalls++
		return stall, nil
	}
	return none, nil
}

// inject carries out the fault, if any. It returns true when the call is over.
func (c *Chaos) inject(ctx context.Context) (bool, error) {
	f, err := c.draw()
	if err != nil {
		return true, err
	}
	switch f {
	case failure:
		return true, ErrInjected
	case panicking:
		panic("mockagent: injected panic")
	case stall:
		<-ctx.Done()
		return true, ctx.Err()
	}
	return false, nil
}

// Reply implements the server's Agent port.
func (c *Chaos) Reply(ctx context.Context, history []protocol.Event) (protocol.AgentTurn, error) {
	if done, err := c.inject(ctx); done {
		return protocol.AgentTurn{}, err
	}
	return c.Inner.Reply(ctx, history)
}

// Resume implements the server's Agent port.
func (c *Chaos) Resume(ctx context.Context, history []protocol.Event, req protocol.ApprovalRequest, approved bool) (protocol.AgentTurn, error) {
	if done, err := c.inject(ctx); done {
		return protocol.AgentTurn{}, err
	}
	return c.Inner.Resume(ctx, history, req, approved)
}
