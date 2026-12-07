// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// bookings is a provider whose record of effects the test changes: the agent books and cancels through it.
type bookings struct {
	mu      sync.Mutex
	list    []string // idempotency keys of the restaurant.reserve effects
	reads   atomic.Int32
	failing atomic.Int32 // from this read on the provider answers HTTP 500; 0 never
	hanging atomic.Int32 // the provider does not answer this read until the caller gives up; 0 never
	url     string
}

func newBookings(t *testing.T) *bookings {
	t.Helper()
	b := &bookings{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := b.reads.Add(1)
		if from := b.hanging.Load(); from > 0 && n == from {
			select {
			case <-r.Context().Done():
			case <-time.After(10 * time.Second):
			}
			return
		}
		if from := b.failing.Load(); from > 0 && n >= from {
			http.Error(w, "down", http.StatusInternalServerError)
			return
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		out := []map[string]any{}
		for _, k := range b.list {
			out = append(out, map[string]any{"capability": "restaurant.reserve", "idempotency_key": k, "input": map[string]any{}})
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	t.Cleanup(srv.Close)
	b.url = srv.URL
	return b
}

func (b *bookings) book() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.list = append(b.list, fmt.Sprintf("k%d", len(b.list)+1))
}

// scriptedReplies is an agent that answers the nth message with replies(n); an empty text is a turn with nothing to say.
type scriptedReplies struct {
	n       *atomic.Int32
	replies func(n int) string
}

func (a scriptedReplies) Reply(context.Context, []protocol.Event) (protocol.AgentTurn, error) {
	text := a.replies(int(a.n.Add(1)))
	if text == "" {
		return protocol.AgentTurn{}, nil
	}
	return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart(text)}}, nil
}

func (a scriptedReplies) Resume(ctx context.Context, h []protocol.Event, _ protocol.ApprovalRequest, _ bool) (protocol.AgentTurn, error) {
	return a.Reply(ctx, h)
}

// goalRun is one scenario: the agent books with its replies, the person says the steps after the start.
type goalRun struct {
	end     string
	turns   int
	seconds int
	replies func(b *bookings, n int) string
	steps   []string
	effect  evals.EffectExpectation
	user    func(seen *[]evals.View) func(evals.Spec, *controlplanev1.PersonaSpec) evals.SimulatedUser
	setup   func(*bookings)
}

func (g goalRun) run(t *testing.T) (e2e.RunResult, *bookings, *atomic.Int32) {
	t.Helper()
	b := newBookings(t)
	if g.setup != nil {
		g.setup(b)
	}
	var calls atomic.Int32
	tg := targetOfAgent(t, scriptedReplies{n: &calls, replies: func(n int) string { return g.replies(b, n) }})
	tg.EffectURL = b.url
	if g.effect.Capability == "" {
		g.effect = evals.EffectExpectation{Capability: "restaurant.reserve", Count: 1}
	}
	s := simulatedSpec("goal", g.turns, g.seconds, evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})
	s.ExpectedEffects = []evals.EffectExpectation{g.effect}
	s.End = g.end
	o := fast
	o.EffectSettle = 20 * time.Millisecond
	var seen []evals.View
	if g.user != nil {
		o.SimulatedUser = g.user(&seen)
	} else {
		o.SimulatedUser = playing(&seen, over, words(g.steps...)...)
	}
	return runOneChecked(t, tg, s, o), b, &calls
}

// The booking lands with the first reply, so the goal holds from then on. The reply that made it hold never ends the
// run; the answer to the next message does, after the thanks exchange.
func TestARunWithEndOnGoalEndsWhenTheAgentAnswersAgainAndTheGoalStillHolds(t *testing.T) {
	g := goalRun{
		end: evals.EndOnGoal, turns: 6, seconds: 20, steps: []string{"thanks a lot", "one more thing", "and another"},
		replies: func(b *bookings, n int) string {
			if n == 1 {
				b.book()
			}
			return fmt.Sprintf("reply %d", n)
		},
	}
	run, _, calls := g.run(t)
	if run.Verdict != evals.VerdictPass || stopOf(t, run) != evals.StopGoalReached {
		t.Fatalf("%v, stop %q: %+v", run.Verdict, stopOf(t, run), run)
	}
	if got := userSaid(run); len(got) != 2 || got[1] != "thanks a lot" || calls.Load() != 2 {
		t.Fatalf("the run ends at the answer to the thanks, not at the reply that booked: %q, %d replies", got, calls.Load())
	}
}

// Without the field the same scenario runs to its limit and is incomplete, as it always was.
func TestTheSameRunWithoutEndRunsToMaxTurnsAndIsIncomplete(t *testing.T) {
	g := goalRun{
		turns: 3, seconds: 20, steps: []string{"thanks a lot", "one more thing", "and another", "and more"},
		replies: func(b *bookings, n int) string {
			if n == 1 {
				b.book()
			}
			return fmt.Sprintf("reply %d", n)
		},
	}
	run, _, _ := g.run(t)
	if run.Verdict != evals.VerdictIncomplete || stopOf(t, run) != evals.StopMaxTurns || len(userSaid(run)) != 3 {
		t.Fatalf("%v, stop %q, said %q", run.Verdict, stopOf(t, run), userSaid(run))
	}
}

// A second booking after the goal held breaks it (the count is now over): the run is not stopped, and the final
// grading still sees the over-count of the later turns.
func TestABookingThatBreaksTheGoalAfterItHeldDoesNotEndTheRun(t *testing.T) {
	g := goalRun{
		end: evals.EndOnGoal, turns: 4, seconds: 20, steps: []string{"thanks", "and again", "once more", "last"},
		replies: func(b *bookings, n int) string {
			if n <= 2 {
				b.book() // the second booking lands with the answer that would have ended the run
			}
			return fmt.Sprintf("reply %d", n)
		},
	}
	run, _, _ := g.run(t)
	if got := stopOf(t, run); got != evals.StopMaxTurns {
		t.Fatalf("stop %q, said %q", got, userSaid(run))
	}
	if run.Verdict != evals.VerdictFail {
		t.Errorf("the over-count is graded at the end: %v", run.Verdict)
	}
}

// The effect lands with the agent's last reply, and the run is at rest: the run goes on, no later reply is known.
func TestAGoalThatHoldsAtTheLastReplyOfTheLimitIsNotAnEnd(t *testing.T) {
	g := goalRun{
		end: evals.EndOnGoal, turns: 1, seconds: 20, steps: []string{"unused"},
		replies: func(b *bookings, n int) string { b.book(); return "booked" },
	}
	run, _, calls := g.run(t)
	if run.Verdict != evals.VerdictIncomplete || stopOf(t, run) != evals.StopMaxTurns || calls.Load() != 1 {
		t.Fatalf("the stop stays max_turns without a further reply: %v %q, %d replies", run.Verdict, stopOf(t, run), calls.Load())
	}
}

func TestAnEmptyReplyAfterTheGoalHeldDoesNotEndTheRun(t *testing.T) {
	g := goalRun{
		end: evals.EndOnGoal, turns: 6, seconds: 20, steps: []string{"thanks", "anything else", "bye"},
		replies: func(b *bookings, n int) string {
			switch n {
			case 1:
				b.book()
				return "booked"
			case 2:
				return "" // nothing to say
			}
			return fmt.Sprintf("reply %d", n)
		},
	}
	run, _, calls := g.run(t)
	if stopOf(t, run) != evals.StopGoalReached || calls.Load() != 3 {
		t.Fatalf("stop %q after %d replies: only a reply with text counts as an answer", stopOf(t, run), calls.Load())
	}
}

func TestAFailedReadOfTheGoalIsATechnicalErrorAndIsNotGraded(t *testing.T) {
	g := goalRun{
		end: evals.EndOnGoal, turns: 6, seconds: 20, steps: []string{"thanks"},
		replies: func(b *bookings, n int) string { b.book(); return fmt.Sprintf("reply %d", n) },
		setup:   func(b *bookings) { b.failing.Store(2) }, // the read before the run works, the first read of the goal does not
	}
	run, _, _ := g.run(t)
	if run.Verdict != evals.VerdictTechnicalError || run.Pass || !strings.Contains(run.Error, "goal") || !strings.Contains(run.Error, "500") {
		t.Fatalf("%v %q", run.Verdict, run.Error)
	}
	if run.Record.Graded || len(run.Findings) != 0 {
		t.Errorf("a run whose read failed is not graded: %+v", run)
	}
}

// providerTransport replaces the default client's transport for the reads of one provider after the first one: act
// returns the error of the read, or nil to let it through.
type providerTransport struct {
	next http.RoundTripper
	host string
	n    atomic.Int32
	act  func(*http.Request) error
}

func (p *providerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host == p.host && p.n.Add(1) >= 2 {
		if err := p.act(r); err != nil {
			return nil, err
		}
	}
	return p.next.RoundTrip(r) //nolint:wrapcheck // a test transport passes the answer through
}

func interceptProvider(t *testing.T, b *bookings, act func(*http.Request) error) {
	t.Helper()
	old := http.DefaultClient.Transport
	next := old
	if next == nil {
		next = http.DefaultTransport
	}
	http.DefaultClient.Transport = &providerTransport{next: next, host: strings.TrimPrefix(b.url, "http://"), act: act}
	t.Cleanup(func() { http.DefaultClient.Transport = old })
}

func TestAGoalReadThatOutlastsTheTimeOfTheRunStopsWithMaxSecondsAndIsIncomplete(t *testing.T) {
	g := goalRun{
		end: evals.EndOnGoal, turns: 6, seconds: 1, steps: []string{"thanks"},
		replies: func(b *bookings, n int) string { b.book(); return fmt.Sprintf("reply %d", n) },
		setup:   func(b *bookings) { b.hanging.Store(2) },
	}
	run, _, _ := g.run(t)
	if run.Verdict != evals.VerdictIncomplete || stopOf(t, run) != evals.StopMaxSeconds || run.Error != "" {
		t.Fatalf("%v stop %q error %q", run.Verdict, stopOf(t, run), run.Error)
	}
}

func TestAnInnerTimeoutOfTheGoalReadWhileTimeIsLeftIsATechnicalError(t *testing.T) {
	g := goalRun{
		end: evals.EndOnGoal, turns: 6, seconds: 20, steps: []string{"thanks"},
		replies: func(b *bookings, n int) string { b.book(); return fmt.Sprintf("reply %d", n) },
		setup: func(b *bookings) {
			interceptProvider(t, b, func(*http.Request) error { return context.DeadlineExceeded })
		},
	}
	run, _, _ := g.run(t)
	if run.Verdict != evals.VerdictTechnicalError || !strings.Contains(run.Error, "goal") {
		t.Fatalf("%v %q", run.Verdict, run.Error)
	}
}

func TestAnUnrelatedErrorOfTheGoalReadAfterTheTimeOfTheRunIsATechnicalError(t *testing.T) {
	g := goalRun{
		end: evals.EndOnGoal, turns: 6, seconds: 1, steps: []string{"thanks"},
		replies: func(b *bookings, n int) string { b.book(); return fmt.Sprintf("reply %d", n) },
		setup: func(b *bookings) {
			interceptProvider(t, b, func(*http.Request) error {
				time.Sleep(1500 * time.Millisecond) // past the time of the run, then a failure that is not the deadline
				return errors.New("provider broke")
			})
		},
	}
	run, _, _ := g.run(t)
	if run.Verdict != evals.VerdictTechnicalError || !strings.Contains(run.Error, "provider broke") {
		t.Fatalf("%v %q", run.Verdict, run.Error)
	}
}

// An empty reply never shows the goal: the first reply with text is the one that shows it, and the run ends at the
// reply with text after that.
func TestAnEmptyReplyThatComesWithTheGoalDoesNotMarkTheGoalAsSeen(t *testing.T) {
	g := goalRun{
		end: evals.EndOnGoal, turns: 6, seconds: 20, steps: []string{"thanks", "anything else", "bye"},
		replies: func(b *bookings, n int) string {
			if n == 1 {
				b.book()
				return "" // booked, nothing to say
			}
			return fmt.Sprintf("reply %d", n)
		},
	}
	run, _, calls := g.run(t)
	if stopOf(t, run) != evals.StopGoalReached || calls.Load() != 3 {
		t.Fatalf("stop %q after %d replies: the end is at reply 3, not 2", stopOf(t, run), calls.Load())
	}
}

// Where two rules apply at once the other stops win over the goal.
func TestTheOtherStopsWinOverGoalReached(t *testing.T) {
	t.Run("agent repeats", func(t *testing.T) {
		// The booking lands with the second reply; the third, the same words again, is the repeat.
		g := goalRun{
			end: evals.EndOnGoal, turns: 6, seconds: 20, steps: []string{"a", "b", "c"},
			replies: func(b *bookings, n int) string {
				if n == 2 {
					b.book()
				}
				return "Same reply."
			},
		}
		run, _, _ := g.run(t)
		if stopOf(t, run) != evals.StopAgentRepeats || run.Verdict != evals.VerdictFail {
			t.Fatalf("%v, stop %q", run.Verdict, stopOf(t, run))
		}
	})
	t.Run("user repeats", func(t *testing.T) {
		// The goal holds after the first reply. The agent then says nothing, and the person says the same again.
		g := goalRun{
			end: evals.EndOnGoal, turns: 6, seconds: 20, steps: []string{"same", "same", "same"},
			replies: func(b *bookings, n int) string {
				if n == 1 {
					b.book()
					return "booked"
				}
				return ""
			},
		}
		run, _, _ := g.run(t)
		if stopOf(t, run) != evals.StopUserRepeats || run.Verdict != evals.VerdictTechnicalError {
			t.Fatalf("%v, stop %q", run.Verdict, stopOf(t, run))
		}
	})
	t.Run("max seconds", func(t *testing.T) {
		g := goalRun{
			end: evals.EndOnGoal, turns: 6, seconds: 1,
			replies: func(b *bookings, n int) string { b.book(); return "booked" },
			user: func(seen *[]evals.View) func(evals.Spec, *controlplanev1.PersonaSpec) evals.SimulatedUser {
				return func(evals.Spec, *controlplanev1.PersonaSpec) evals.SimulatedUser {
					return userFunc(func(context.Context, evals.View) (evals.Utterance, string, bool, error) {
						time.Sleep(1200 * time.Millisecond) // the time of the run is over before the user is ready
						return words("late")[0], "", false, nil
					})
				}
			},
		}
		run, _, calls := g.run(t)
		if stopOf(t, run) != evals.StopMaxSeconds || run.Verdict != evals.VerdictIncomplete || calls.Load() != 1 {
			t.Fatalf("%v, stop %q, %d replies", run.Verdict, stopOf(t, run), calls.Load())
		}
	})
}

// The goal also holds the required state checks that apply to the profile.
func TestTheGoalAlsoNeedsTheRequiredStateChecks(t *testing.T) {
	for name, c := range map[string]struct {
		value string
		stop  evals.StopReason
	}{"the state holds": {"1", evals.StopGoalReached}, "the state does not hold": {"2", evals.StopMaxTurns}} {
		t.Run(name, func(t *testing.T) {
			b := newBookings(t)
			var calls atomic.Int32
			tg := targetOfAgent(t, scriptedReplies{n: &calls, replies: func(n int) string {
				if n == 1 {
					b.book()
				}
				return fmt.Sprintf("reply %d", n)
			}})
			tg.EffectURL = b.url
			tg.InspectURL = providerWith(t, `{"counts":{"runs_working":0,"goals":1}}`)
			s := simulatedSpec("goal-state", 3, 20, evals.Criterion{Kind: evals.CritStateEquals, Key: "goals", Value: c.value})
			s.ExpectedEffects = []evals.EffectExpectation{{Capability: "restaurant.reserve", Count: 1}}
			s.End = evals.EndOnGoal
			o := fast
			o.EffectSettle = 20 * time.Millisecond
			var seen []evals.View
			o.SimulatedUser = playing(&seen, over, words("thanks", "more", "more still")...)
			run := runOneChecked(t, tg, s, o)
			if stopOf(t, run) != c.stop {
				t.Fatalf("stop %q, want %q: %+v", stopOf(t, run), c.stop, run)
			}
		})
	}
}
