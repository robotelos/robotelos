// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"time"

	"github.com/spf13/pflag"

	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

// maxRetries is how often a call is repeated after an outage when a wait is set.
const maxRetries = 3

// pacer keeps a measurement under the rate limit of a hosted model. It is a rule of the
// measurement, not of the product: the runtime never repeats a call behind the engine's back
// (see package models), but a run of a few hundred calls that one 429 turns into "unusable"
// says nothing about the model.
type pacer struct {
	gap   time.Duration // the least time between the starts of two calls
	wait  time.Duration // the wait before the first retry after an outage; zero retries nothing
	last  time.Time
	now   func() time.Time
	sleep func(context.Context, time.Duration) error
}

func realPacer(gap, wait time.Duration) *pacer {
	return &pacer{gap: gap, wait: wait, now: time.Now, sleep: func(ctx context.Context, d time.Duration) error {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
			return nil
		}
	}}
}

// do makes one call at the pace and, after an outage (an unreachable server, a 429 or a 5xx),
// repeats it up to three times, waiting one, two and three times the configured wait. Any other
// failure is the model's or the request's and is returned at once.
func (p *pacer) do(ctx context.Context, call func(context.Context) (json.RawMessage, error)) (json.RawMessage, error) {
	for attempt := 0; ; attempt++ {
		if d := p.gap - p.now().Sub(p.last); !p.last.IsZero() && d > 0 {
			if err := p.sleep(ctx, d); err != nil {
				return nil, err
			}
		}
		p.last = p.now()
		raw, err := call(ctx)
		if err == nil || !models.IsOutage(err) || p.wait <= 0 || attempt >= maxRetries {
			return raw, err
		}
		if err := p.sleep(ctx, p.wait*time.Duration(attempt+1)); err != nil {
			return nil, err
		}
	}
}

type pacedNarrator struct {
	m narrator.Model
	p *pacer
}

func (n pacedNarrator) Generate(ctx context.Context, req narrator.Request) (json.RawMessage, error) {
	return n.p.do(ctx, func(ctx context.Context) (json.RawMessage, error) { return n.m.Generate(ctx, req) })
}

type pacedInterpreter struct {
	m interaction.Model
	p *pacer
}

func (i pacedInterpreter) Infer(ctx context.Context, req interaction.Request) (json.RawMessage, error) {
	return i.p.do(ctx, func(ctx context.Context) (json.RawMessage, error) { return i.m.Infer(ctx, req) })
}

type pacedProposer struct {
	m proposer
	p *pacer
}

func (q pacedProposer) Generate(ctx context.Context, system, user string, schema json.RawMessage) (json.RawMessage, error) {
	return q.p.do(ctx, func(ctx context.Context) (json.RawMessage, error) { return q.m.Generate(ctx, system, user, schema) })
}

// addPaceFlags adds --pause and --retry-wait to a subcommand and returns what makes the pacer
// of the run once the flags are parsed.
func addPaceFlags(fs *pflag.FlagSet) func() *pacer {
	pause := fs.Duration("pause", 0, "least time between two model calls, to stay under a rate limit (for example 1s)")
	wait := fs.Duration("retry-wait", 0, "after an outage (429, 5xx, unreachable) wait this long, then 2x and 3x, and repeat the call; 0 repeats nothing")
	return func() *pacer { return realPacer(*pause, *wait) }
}
