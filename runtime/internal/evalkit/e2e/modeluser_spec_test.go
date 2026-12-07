// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client/dial"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport/websocket"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/simuser"
)

// tableProvider is the provider's record: nothing at the first read, and from then on the table
// of the booking if one is given.
func tableProvider(t *testing.T, booking string) string {
	t.Helper()
	var reads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if reads.Add(1) == 1 || booking == "" {
			_, _ = w.Write([]byte(`[]`))
			return
		}
		_, _ = w.Write([]byte(`[{"capability":"restaurant.reserve","idempotency_key":"k","input":` + booking + `}]`))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// The spec a model-played user books a table with is the twin of the scripted one: the same start and the same effect, graded by the
// effect and the end state only. It runs here with a fake model against the mock agent, with a fake inspection and provider: this
// shows that the spec is driven and graded, not that a real agent or a real model passes it.
func TestTheModelUserSpecIsTheTwinOfTheScriptedBookingAndIsDriven(t *testing.T) {
	specs, err := e2e.LoadSpecFiles("testdata/model-user", []string{"reserve-table-model-en.json"})
	if err != nil || len(specs) != 1 {
		t.Fatalf("%v %d", err, len(specs))
	}
	s := specs[0]
	if issues := evals.Lint(s); len(issues) != 0 {
		t.Fatalf("lint: %+v", issues)
	}
	twins, err := e2e.LoadSpecFiles("testdata/specs", []string{"reserve-table-en.json"})
	if err != nil || len(twins) != 1 {
		t.Fatalf("%v %d", err, len(twins))
	}
	twin := twins[0]
	if !reflect.DeepEqual(s.Start, twin.Start) || !reflect.DeepEqual(s.ExpectedEffects, twin.ExpectedEffects) || !reflect.DeepEqual(s.Success, twin.Success) {
		t.Errorf("start, effects and end state are those of %s: %+v", twin.ID, s)
	}
	if s.User == nil || s.User.Mode != evals.UserModel || s.Stop.MaxTurns > evals.MaxUserTurns || s.Stop.MaxSeconds <= 0 {
		t.Fatalf("user %+v, stop %+v", s.User, s.Stop)
	}
	for _, c := range s.Success {
		if c.Kind != evals.CritStateEquals {
			t.Errorf("graded by effects and end state only, not by %s", c.Kind)
		}
	}
	var values []string
	for _, f := range s.User.Facts {
		values = append(values, f.Value)
	}
	if want := []string{"River Café", "two", "June 15, 2030", "7 p.m."}; !slices.Equal(values, want) {
		t.Errorf("facts %q, want what the scripted user says %q", values, want)
	}

	play := func(booking string) (e2e.RunResult, *simuser.ModelUser) {
		m := &scriptedModel{answers: []string{
			`{"action":"say","text":"Yes: River Café, two people, June 15, 2030, 7 p.m.","choice":"","facts_used":["restaurant","party","date","time"]}`,
			`{"action":"done","text":"","choice":"","facts_used":[]}`,
		}}
		u, err := simuser.New(simuser.Config{Model: m, Block: *s.User})
		if err != nil {
			t.Fatal(err)
		}
		tg := withInspect(target(t), newInspection(t, map[string]int{
			"operations_restaurant_reserve_succeeded": 1, "goals_achieved": 1, "runs_completed": 1, "runs_working": 0,
		}).srv.URL)
		tg.EffectURL = tableProvider(t, booking)
		o := fast
		o.EffectSettle = 20 * time.Millisecond
		o.SimulatedUser = func(evals.Spec, *controlplanev1.PersonaSpec) evals.SimulatedUser { return u }
		return runOneChecked(t, tg, s, o), u
	}

	run, u := play(`{"restaurant_name":"River Café","party_size":2,"date":"2030-06-15","time":"19:00"}`)
	if run.Verdict != evals.VerdictPass || stopOf(t, run) != evals.StopDone || len(userSaid(run)) != 2 || userSaid(run)[0] != s.Start.Say {
		t.Fatalf("%v %q %q: %+v", run.Verdict, run.Error, userSaid(run), run.Findings)
	}
	if st := u.Stats(); st.Turns != 2 || st.InvalidAnswers != 0 || len(st.FactsUsed) != 4 {
		t.Errorf("%+v", st)
	}

	// The same conversation and state without a booking at the provider fails.
	if run, _ = play(""); run.Verdict != evals.VerdictFail {
		t.Fatalf("without the effect: %v %q", run.Verdict, run.Error)
	}
}

// bookingAgent books the table on its first turn, or, when it asks first, on its second.
type bookingAgent struct {
	asks   bool
	turns  atomic.Int32
	booked atomic.Bool
}

func (a *bookingAgent) Reply(context.Context, []protocol.Event) (protocol.AgentTurn, error) {
	if a.turns.Add(1) == 1 && a.asks {
		return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart("For how many people, and at what time?")}}, nil
	}
	a.booked.Store(true)
	return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart("The table is booked.")}}, nil
}

func (a *bookingAgent) Resume(ctx context.Context, h []protocol.Event, _ protocol.ApprovalRequest, _ bool) (protocol.AgentTurn, error) {
	return a.Reply(ctx, h)
}

// bookingTarget serves the agent over a real socket, with a provider that records the booking once the agent has made it.
func bookingTarget(t *testing.T, agent *bookingAgent) e2e.Target {
	t.Helper()
	srv, err := server.New(server.Config{
		MaxConnectionsPerPrincipal: -1, MaxSubscriptionsPerConnection: -1, CommandRate: -1,
		Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Booking", Agent: agent}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	ts := httptest.NewServer(websocket.Handler(srv, func(*http.Request) (server.Principal, bool) {
		return server.Principal{ID: "par_e2e", Account: "acct_e2e", Display: "E2E"}, true
	}))
	t.Cleanup(ts.Close)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !agent.booked.Load() {
			_, _ = w.Write([]byte(`[]`))
			return
		}
		_, _ = w.Write([]byte(`[{"capability":"restaurant.reserve","idempotency_key":"k",` +
			`"input":{"restaurant_name":"River Café","party_size":2,"date":"2030-06-15","time":"19:00"}}]`))
	}))
	t.Cleanup(provider.Close)
	return e2e.Target{Transport: dial.WebSocket, URL: "ws" + strings.TrimPrefix(ts.URL, "http"), Token: "tok", Agent: "mock", EffectURL: provider.URL}
}

// The spec that leaves party size and time out passes only if the system waited for the person's input. The agents are fakes and the
// wait counts are set by the test: only a live run shows that the goal agent opens an INPUT wait.
func TestTheAsksModelUserSpecFailsABookingWithoutAQuestion(t *testing.T) {
	specs, err := e2e.LoadSpecFiles("testdata/model-user", []string{"reserve-table-asks-model-en.json"})
	if err != nil || len(specs) != 1 {
		t.Fatalf("%v %d", err, len(specs))
	}
	s := specs[0]
	if issues := evals.Lint(s); len(issues) != 0 {
		t.Fatalf("lint: %+v", issues)
	}
	twins, err := e2e.LoadSpecFiles("testdata/specs", []string{"reserve-table-en.json"})
	if err != nil || len(twins) != 1 {
		t.Fatalf("%v %d", err, len(twins))
	}
	twin := twins[0]
	want := append(slices.Clone(twin.Success[:2]),
		evals.Criterion{Kind: evals.CritStateEquals, Key: "waits_input_resolved", Value: "1"},
		evals.Criterion{Kind: evals.CritStateEquals, Key: "waits_input_open", Value: "0"})
	if !reflect.DeepEqual(s.ExpectedEffects, twin.ExpectedEffects) || !reflect.DeepEqual(s.Success, want) {
		t.Errorf("effects %+v, criteria %+v", s.ExpectedEffects, s.Success)
	}
	if s.User == nil || s.User.Mode != evals.UserModel || s.Stop.MaxTurns != 10 || s.Stop.MaxSeconds != 600 {
		t.Fatalf("user %+v, stop %+v", s.User, s.Stop)
	}

	play := func(asks bool, resolved int, answers ...string) e2e.RunResult {
		u, err := simuser.New(simuser.Config{Model: &scriptedModel{answers: answers}, Block: *s.User})
		if err != nil {
			t.Fatal(err)
		}
		tg := withInspect(bookingTarget(t, &bookingAgent{asks: asks}), newInspection(t, map[string]int{
			"operations_restaurant_reserve_succeeded": 1, "goals_achieved": 1, "runs_working": 0,
			"waits_input_resolved": resolved, "waits_input_open": 0,
		}).srv.URL)
		o := fast
		o.EffectSettle = 20 * time.Millisecond
		o.SimulatedUser = func(evals.Spec, *controlplanev1.PersonaSpec) evals.SimulatedUser { return u }
		return runOneChecked(t, tg, s, o)
	}
	done := `{"action":"done","text":"","choice":"","facts_used":[]}`

	run := play(true, 1, `{"action":"say","text":"We are two, at 7 pm.","choice":"","facts_used":["party","time"]}`, done)
	if run.Verdict != evals.VerdictPass || stopOf(t, run) != evals.StopDone || len(userSaid(run)) != 2 || userSaid(run)[0] != s.Start.Say {
		t.Fatalf("asked: %v %q %q: %+v", run.Verdict, run.Error, userSaid(run), run.Findings)
	}

	run = play(false, 0, done)
	var failed []evals.Finding
	for _, f := range run.Findings {
		if !f.Pass {
			failed = append(failed, f)
		}
	}
	if run.Verdict != evals.VerdictFail || len(failed) != 1 || failed[0].Criterion.Key != "waits_input_resolved" {
		t.Fatalf("not asked: %v %q: %+v", run.Verdict, run.Error, run.Findings)
	}
}
