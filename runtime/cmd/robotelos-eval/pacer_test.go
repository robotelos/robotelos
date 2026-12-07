// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

// clock is a fake time: sleeping moves it, nothing else does.
type clock struct {
	t      time.Time
	sleeps []time.Duration
}

func (c *clock) now() time.Time { return c.t }
func (c *clock) sleep(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.sleeps = append(c.sleeps, d)
	c.t = c.t.Add(d)
	return nil
}

func newPacer(c *clock, gap, wait time.Duration) *pacer {
	return &pacer{gap: gap, wait: wait, now: c.now, sleep: c.sleep}
}

func ok(context.Context) (json.RawMessage, error) { return json.RawMessage(`{}`), nil }

func TestCallsAreSpacedByTheGapAndTheFirstOneStartsAtOnce(t *testing.T) {
	c := &clock{t: time.Unix(1000, 0)}
	p := newPacer(c, time.Second, 0)
	for range 3 {
		if _, err := p.do(t.Context(), ok); err != nil {
			t.Fatal(err)
		}
	}
	if len(c.sleeps) != 2 || c.sleeps[0] != time.Second || c.sleeps[1] != time.Second {
		t.Errorf("the first call waits for nothing, the next two for the gap: %v", c.sleeps)
	}
	// A call that took long enough needs no further wait.
	c.t = c.t.Add(5 * time.Second)
	c.sleeps = nil
	if _, err := p.do(t.Context(), ok); err != nil || len(c.sleeps) != 0 {
		t.Errorf("the model was slow enough on its own: %v %v", err, c.sleeps)
	}
}

func TestAnOutageIsRetriedAfterTheWaitAndAnythingElseIsNot(t *testing.T) {
	c := &clock{t: time.Unix(1000, 0)}
	p := newPacer(c, 0, 30*time.Second)
	calls := 0
	got, err := p.do(t.Context(), func(context.Context) (json.RawMessage, error) {
		calls++
		if calls < 3 {
			return nil, fmt.Errorf("answered 429: %w", models.ErrProviderUnavailable)
		}
		return json.RawMessage(`{"a":1}`), nil
	})
	if err != nil || string(got) != `{"a":1}` || calls != 3 {
		t.Fatalf("%s %v after %d calls", got, err, calls)
	}
	if len(c.sleeps) != 2 || c.sleeps[0] != 30*time.Second || c.sleeps[1] != 60*time.Second {
		t.Errorf("each retry waits longer: %v", c.sleeps)
	}

	bad := errors.New("the schema was refused")
	calls = 0
	_, err = p.do(t.Context(), func(context.Context) (json.RawMessage, error) { calls++; return nil, bad })
	if !errors.Is(err, bad) || calls != 1 {
		t.Errorf("a bad request does not get better by waiting: %v after %d calls", err, calls)
	}
}

func TestARunThatStaysDownGivesUpAfterThreeRetriesAndKeepsTheOutageMark(t *testing.T) {
	c := &clock{t: time.Unix(1000, 0)}
	p := newPacer(c, 0, time.Second)
	calls := 0
	_, err := p.do(t.Context(), func(context.Context) (json.RawMessage, error) {
		calls++
		return nil, models.ErrProviderUnavailable
	})
	if !models.IsOutage(err) || calls != 4 {
		t.Errorf("one call and three retries, and the report still says outage: %v after %d calls", err, calls)
	}
}

func TestWithoutAWaitNothingIsRetried(t *testing.T) {
	c := &clock{t: time.Unix(1000, 0)}
	p := newPacer(c, 0, 0)
	calls := 0
	_, err := p.do(t.Context(), func(context.Context) (json.RawMessage, error) { calls++; return nil, models.ErrProviderUnavailable })
	if err == nil || calls != 1 || len(c.sleeps) != 0 {
		t.Errorf("%v %d %v", err, calls, c.sleeps)
	}
}

func TestACancelledRunStopsWaiting(t *testing.T) {
	c := &clock{t: time.Unix(1000, 0)}
	p := newPacer(c, 0, time.Second)
	ctx, cancel := context.WithCancel(t.Context())
	calls := 0
	_, err := p.do(ctx, func(context.Context) (json.RawMessage, error) {
		calls++
		cancel()
		return nil, models.ErrProviderUnavailable
	})
	if !errors.Is(err, context.Canceled) || calls != 1 {
		t.Errorf("%v after %d calls", err, calls)
	}
}

type fakeNarrator struct{ calls int }

func (f *fakeNarrator) Generate(context.Context, narrator.Request) (json.RawMessage, error) {
	f.calls++
	return json.RawMessage(`{"n":1}`), nil
}

type fakeInterpreter struct{ calls int }

func (f *fakeInterpreter) Infer(context.Context, interaction.Request) (json.RawMessage, error) {
	f.calls++
	return json.RawMessage(`{"i":1}`), nil
}

func TestEveryModelSeamGoesThroughThePacer(t *testing.T) {
	c := &clock{t: time.Unix(1000, 0)}
	p := newPacer(c, time.Second, 0)
	n, i := &fakeNarrator{}, &fakeInterpreter{}
	if raw, err := (pacedNarrator{n, p}).Generate(t.Context(), narrator.Request{}); err != nil || string(raw) != `{"n":1}` {
		t.Errorf("%s %v", raw, err)
	}
	if raw, err := (pacedInterpreter{i, p}).Infer(t.Context(), interaction.Request{}); err != nil || string(raw) != `{"i":1}` {
		t.Errorf("%s %v", raw, err)
	}
	if n.calls != 1 || i.calls != 1 || len(c.sleeps) != 1 {
		t.Errorf("both calls reach their model and share one pace: %d %d %v", n.calls, i.calls, c.sleeps)
	}
}
