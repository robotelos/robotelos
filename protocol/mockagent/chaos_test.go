// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mockagent

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
)

func history(text string) []protocol.Event {
	return []protocol.Event{messageEvent(text)}
}

func TestChaosWithNoFaultsPassesCallsThrough(t *testing.T) {
	c := &Chaos{Inner: Agent{}}
	turn, err := c.Reply(t.Context(), history("hi"))
	if err != nil || len(turn.Parts) == 0 || *turn.Parts[0].Text != "You said: hi" {
		t.Fatalf("Reply: %+v %v", turn, err)
	}
	turn, err = c.Resume(t.Context(), nil, protocol.ApprovalRequest{Arguments: []byte(`{"command":"ls"}`)}, true)
	if err != nil || *turn.Parts[0].Text != "Done. Ran: ls" {
		t.Fatalf("Resume: %+v %v", turn, err)
	}
	if got := c.Stats(); got.Calls != 2 || got.Fails+got.Panics+got.Stalls != 0 {
		t.Fatalf("stats: %+v", got)
	}
}

func TestChaosFailsWithAnErrorTheTestCanRecognise(t *testing.T) {
	c := &Chaos{Inner: Agent{}, FailRate: 1}
	_, err := c.Reply(t.Context(), history("hi"))
	if !errors.Is(err, ErrInjected) {
		t.Fatalf("want ErrInjected, got %v", err)
	}
	if _, err := c.Resume(t.Context(), nil, protocol.ApprovalRequest{}, true); !errors.Is(err, ErrInjected) {
		t.Fatalf("Resume: want ErrInjected, got %v", err)
	}
	if c.Stats().Fails != 2 {
		t.Fatalf("stats: %+v", c.Stats())
	}
}

func TestChaosPanics(t *testing.T) {
	c := &Chaos{Inner: Agent{}, PanicRate: 1}
	defer func() {
		if recover() == nil {
			t.Fatal("no panic")
		}
		if c.Stats().Panics != 1 {
			t.Fatalf("stats: %+v", c.Stats())
		}
	}()
	_, _ = c.Reply(t.Context(), history("hi"))
}

// A stalled call returns only when its context ends, with the context's error: the agent
// honors cancellation, so the server's time limit is what is being tested, not a leak.
func TestChaosStallsUntilItsContextEnds(t *testing.T) {
	c := &Chaos{Inner: Agent{}, StallRate: 1}
	ctx, cancel := context.WithTimeout(t.Context(), 80*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := c.Reply(ctx, history("hi"))
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want the context's error, got %v", err)
	}
	if took := time.Since(start); took < 70*time.Millisecond {
		t.Fatalf("returned after %v, before the context ended", took)
	}
	if c.Stats().Stalls != 1 {
		t.Fatalf("stats: %+v", c.Stats())
	}
}

func outcomes(t *testing.T, c *Chaos, n int) []string {
	t.Helper()
	var out []string
	for range n {
		func() {
			defer func() {
				if recover() != nil {
					out = append(out, "panic")
				}
			}()
			ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
			defer cancel()
			_, err := c.Reply(ctx, history("x"))
			switch {
			case err == nil:
				out = append(out, "ok")
			case errors.Is(err, ErrInjected):
				out = append(out, "fail")
			default:
				out = append(out, "stall")
			}
		}()
	}
	return out
}

// The same seed gives the same faults in the same order, so a failing run can be repeated.
func TestChaosIsDeterministicForASeed(t *testing.T) {
	mk := func(seed uint64) *Chaos {
		return &Chaos{Inner: Agent{}, Seed: seed, FailRate: 0.2, PanicRate: 0.2, StallRate: 0.1}
	}
	a, b, other := outcomes(t, mk(7), 150), outcomes(t, mk(7), 150), outcomes(t, mk(8), 150)
	if !slices.Equal(a, b) {
		t.Fatal("two runs with the same seed differ")
	}
	if slices.Equal(a, other) {
		t.Fatal("two seeds gave the same sequence")
	}
}

func TestChaosRatesAreHonoured(t *testing.T) {
	c := &Chaos{Inner: Agent{}, Seed: 1, FailRate: 0.3}
	for range 2000 {
		_, _ = c.Reply(t.Context(), history("x"))
	}
	got := c.Stats()
	if got.Calls != 2000 || got.Fails < 500 || got.Fails > 700 {
		t.Fatalf("with a fail rate of 0.3 over 2000 calls: %+v", got)
	}
}

func TestChaosRejectsRatesThatExceedOne(t *testing.T) {
	c := &Chaos{Inner: Agent{}, FailRate: 0.6, PanicRate: 0.6}
	if _, err := c.Reply(t.Context(), history("x")); err == nil || errors.Is(err, ErrInjected) {
		t.Fatalf("want a configuration error, got %v", err)
	}
}

func messageEvent(text string) protocol.Event {
	b, err := json.Marshal(protocol.MessageContent{Parts: []protocol.Part{protocol.TextPart(text)}})
	if err != nil {
		panic(err)
	}
	return protocol.Event{Content: b}
}
