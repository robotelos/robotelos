// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"bytes"
	"context"
	"encoding/json"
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
	"github.com/robotelos/robotelos/protocol/client/dial"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/transport/websocket"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// workingInspection is an inspection that reports what working says as runs_working.
func workingInspection(t *testing.T, working func() int) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"counts": map[string]int{"runs_working": working()}})
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func idle(t *testing.T) string {
	t.Helper()
	return workingInspection(t, func() int { return 0 })
}

// userTarget is the mock agent with an inspection that has nothing at work: what a spec with a user block needs.
func userTarget(t *testing.T) e2e.Target {
	t.Helper()
	return withInspect(target(t), idle(t))
}

// lateAgent is an agent that acknowledges at once and answers after work longer than the quiet period: the answer is a second
// message of the agent, committed to the store as the engine behind a real agent does.
type lateAgent struct {
	store   *memstore.Store
	target  e2e.Target
	work    time.Duration
	busy    atomic.Int32
	wg      sync.WaitGroup
	mu      sync.Mutex
	answers int
}

func newLateAgent(t *testing.T, work time.Duration) *lateAgent {
	t.Helper()
	a := &lateAgent{store: memstore.New(), work: work}
	srv, err := server.New(server.Config{
		Store: a.store, MaxConnectionsPerPrincipal: -1, MaxSubscriptionsPerConnection: -1, CommandRate: -1,
		Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Late", Agent: fixedAgent{}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	ts := httptest.NewServer(websocket.Handler(srv, func(*http.Request) (server.Principal, bool) {
		return server.Principal{ID: "par_e2e", Account: "acct_e2e", Display: "E2E"}, true
	}))
	t.Cleanup(ts.Close)
	t.Cleanup(a.wg.Wait)
	a.target = e2e.Target{
		Transport: dial.WebSocket, URL: "ws" + strings.TrimPrefix(ts.URL, "http"), Token: "tok", Agent: "mock",
		InspectURL: workingInspection(t, func() int { return int(a.busy.Load()) }),
	}
	return a
}

// answerLater is at work from now on, and after the work commits one more message of the agent.
func (a *lateAgent) answerLater(t *testing.T, conversation string) {
	t.Helper()
	a.busy.Add(1)
	a.wg.Go(func() {
		defer a.busy.Add(-1)
		time.Sleep(a.work)
		a.mu.Lock()
		defer a.mu.Unlock()
		a.answers++
		err := a.store.Update(store.AsSystem(t.Context()), conversation, func(tx store.Tx) error {
			var ack protocol.Event
			for _, m := range tx.Messages(tx.Head()) {
				if bytes.Contains(m.Content, []byte("Which day?")) {
					ack = m
				}
			}
			ack.EventID += fmt.Sprintf("x%d", a.answers)
			ack.Content = bytes.Replace(ack.Content, []byte("Which day?"), fmt.Appendf(nil, "Booked %d.", a.answers), 1)
			_, err := tx.Append("", "", []protocol.Event{ack})
			return err
		})
		if err != nil {
			t.Error(err)
		}
	})
}

// play runs a spec against the late agent: each step of the user, the start included, is followed by the late answer.
func (a *lateAgent) play(t *testing.T, s evals.Spec, seen *[]evals.View, steps ...string) e2e.RunResult {
	t.Helper()
	var conversation string
	o := fast
	o.OnConversation = func(id string) error {
		conversation = id
		a.answerLater(t, id)
		return nil
	}
	n := 0
	o.SimulatedUser = func(evals.Spec, *controlplanev1.PersonaSpec) evals.SimulatedUser {
		return userFunc(func(_ context.Context, v evals.View) (evals.Utterance, string, bool, error) {
			*seen = append(*seen, v)
			if n == len(steps) {
				return over()
			}
			a.answerLater(t, conversation)
			n++
			return words(steps[n-1])[0], "", false, nil
		})
	}
	return runOneChecked(t, a.target, s, o)
}

func agentSaid(v evals.View) string {
	var out []string
	for _, e := range v.Transcript {
		if e.Role == "agent" {
			out = append(out, e.Text)
		}
	}
	return strings.Join(out, "|")
}

// The failure of the first live run: the agent acknowledged, worked longer than the quiet period and then answered. The user is
// asked only after the answer.
func TestTheUserIsAskedOnlyWhenNothingIsAtWorkAnyMore(t *testing.T) {
	a := newLateAgent(t, 700*time.Millisecond)
	var seen []evals.View
	run := a.play(t, simulatedSpec("late", 5, 20), &seen)
	if run.Verdict != evals.VerdictPass || stopOf(t, run) != evals.StopDone {
		t.Fatalf("%v %q: %+v", run.Verdict, run.Error, run)
	}
	if len(seen) != 1 || agentSaid(seen[0]) != "Which day?|Booked 1." {
		t.Fatalf("the user is asked once, after both messages: %+v", seen)
	}
	if len(run.ReplyMS) != 1 || run.ReplyMS[0] >= 600 {
		t.Errorf("the time to the first answer is that of the acknowledgement: %v", run.ReplyMS)
	}
}

// What arrives while the run waits is part of the reply: the same acknowledgement three times is not a repeated reply when what
// follows differs.
func TestALateAnswerIsPartOfTheReply(t *testing.T) {
	a := newLateAgent(t, 400*time.Millisecond)
	var seen []evals.View
	run := a.play(t, simulatedSpec("late-reply", 5, 20), &seen, "a", "b", "c")
	if run.Verdict != evals.VerdictPass || stopOf(t, run) != evals.StopDone || len(seen) != 4 {
		t.Fatalf("%v %q %v: %+v", run.Verdict, run.Error, seen, run)
	}
}

// A first answer that arrives only while the run waits for the work to end is timed too.
func TestAFirstAnswerAfterTheFirstWaitIsStillTimed(t *testing.T) {
	var busyUntil atomic.Int64
	tg := withInspect(targetOf(t, fixedAgent{delay: 600 * time.Millisecond}), workingInspection(t, func() int {
		busyUntil.CompareAndSwap(0, time.Now().Add(900*time.Millisecond).UnixNano())
		if time.Now().UnixNano() < busyUntil.Load() {
			return 1
		}
		return 0
	}))
	var seen []evals.View
	o := then(fast, &seen)
	o.FirstWait = 100 * time.Millisecond
	run := runOneChecked(t, tg, simulatedSpec("slow-first", 3, 10), o)
	if run.Verdict != evals.VerdictPass || len(seen) != 1 || agentSaid(seen[0]) != "Which day?" {
		t.Fatalf("%v %q: %+v", run.Verdict, run.Error, run)
	}
	if len(run.ReplyMS) != 1 || run.ReplyMS[0] < 400 {
		t.Errorf("reply times %v", run.ReplyMS)
	}
}

func TestWorkThatOutlastsTheTimeOfTheRunMakesItIncomplete(t *testing.T) {
	var seen []evals.View
	tg := withInspect(target(t), workingInspection(t, func() int { return 1 }))
	started := time.Now()
	run := runOneChecked(t, tg, simulatedSpec("busy", 3, 1), then(fast, &seen, "a"))
	if run.Verdict != evals.VerdictIncomplete || run.Error != "" || stopOf(t, run) != evals.StopMaxSeconds || len(seen) != 0 {
		t.Fatalf("%v %q, asked %d times: %+v", run.Verdict, run.Error, len(seen), run)
	}
	if took := time.Since(started); took > 4*time.Second {
		t.Errorf("took %v with a limit of 1 s", took)
	}
}

func TestAUserSpecWithoutAnInspectionIsUnrunnableBeforeAnyContact(t *testing.T) {
	var seen []evals.View
	run := e2e.RunOne(t.Context(), e2e.Target{URL: "ws://127.0.0.1:1", Token: "t", Agent: "mock"}, simulatedSpec("blind", 3, 10), then(fast, &seen))
	if run.Verdict != evals.VerdictUnrunnable || !strings.Contains(run.Error, "--inspect-url") {
		t.Fatalf("%v %q", run.Verdict, run.Error)
	}
}

func TestAnInspectionThatCannotSayWhatIsAtWorkIsRefused(t *testing.T) {
	var seen []evals.View
	tg := withInspect(target(t), newInspection(t, map[string]int{"runs": 0}).srv.URL)
	run := runOneChecked(t, tg, simulatedSpec("old-target", 3, 10), then(fast, &seen, "a"))
	if run.Verdict != evals.VerdictUnrunnable || !strings.Contains(run.Error, "runs_working") || len(seen) != 0 {
		t.Fatalf("%v %q, asked %d times", run.Verdict, run.Error, len(seen))
	}
}
