// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/protocol/usage"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/obstest"
)

// gateFunc is a gate made of a function; it counts how often it was asked.
type gateFunc struct {
	mu    sync.Mutex
	asked int
	fn    func(*usage.Origin) error
}

func (g *gateFunc) Admit(_ context.Context, o *usage.Origin) error {
	g.mu.Lock()
	g.asked++
	g.mu.Unlock()
	return g.fn(o)
}

func openWithGate(t *testing.T, srv *ollama, gate usage.Gate) (*models.Models, *recorder, *obstest.Observer) {
	t.Helper()
	o := obstest.New(t)
	rec := &recorder{}
	m, err := models.Open(context.Background(), models.Config{
		OllamaURL: srv.srv.URL, Interpreter: models.Spec{Name: "qwen3:8b"}, Telemetry: o.Providers, Usage: rec, Gate: gate,
	})
	if err != nil {
		t.Fatal(err)
	}
	return m, rec, o
}

func (o *ollama) requests() int { o.mu.Lock(); defer o.mu.Unlock(); return len(o.chats) }

func withOrigin(account, member, class string) context.Context {
	return usage.WithOrigin(context.Background(), &usage.Origin{AccountID: account, MemberID: member, TurnID: "turn_1", Attempt: 1, TrafficClass: class})
}

// A call the gate refuses never reaches the provider, costs nothing, records no usage and says why.
func TestARefusedCallNeverReachesTheProviderAndRecordsNothing(t *testing.T) {
	srv := newOllama(t, interpretation)
	gate := &gateFunc{fn: func(o *usage.Origin) error {
		if o.AccountID == "acct_blocked" {
			return &usage.LimitError{Reason: usage.ReasonSuspended}
		}
		return nil
	}}
	m, rec, o := openWithGate(t, srv, gate)
	err := infer(withOrigin("acct_blocked", "u1", usage.ClassLive), m)
	if !errors.Is(err, usage.ErrLimitReached) {
		t.Fatalf("err = %v, want a limit error", err)
	}
	var le *usage.LimitError
	if !errors.As(err, &le) || le.Reason != usage.ReasonSuspended {
		t.Fatalf("the reason is lost: %v", err)
	}
	if models.IsOutage(err) {
		t.Error("a limit is not an outage: retrying it cannot help")
	}
	if srv.requests() != 0 {
		t.Fatalf("the provider got %d requests for a refused call", srv.requests())
	}
	if len(rec.calls) != 0 {
		t.Fatalf("a refused call recorded usage: %+v", rec.calls)
	}
	if n := o.Count("robotelos.usage.refused"); n != 1 {
		t.Fatalf("refused = %d, want 1", n)
	}
	// Another account is not affected.
	if err := infer(withOrigin("acct_ok", "u1", usage.ClassLive), m); err != nil {
		t.Fatalf("an account that is not blocked: %v", err)
	}
}

// Every traffic class is gated alike: a test run costs money like a live call (owner decision Q15).
func TestEveryTrafficClassIsGatedAlike(t *testing.T) {
	for _, class := range []string{usage.ClassLive, usage.ClassTestPlayground, usage.ClassTestAutomation, usage.ClassTestWorkflow, usage.ClassEvaluation, usage.ClassControlPlane} {
		srv := newOllama(t, interpretation)
		m, _, _ := openWithGate(t, srv, &gateFunc{fn: func(*usage.Origin) error { return &usage.LimitError{Reason: usage.ReasonAllowance} }})
		if err := infer(withOrigin("acct_1", "", class), m); !errors.Is(err, usage.ErrLimitReached) {
			t.Errorf("%s: err = %v, want a limit error", class, err)
		}
		if srv.requests() != 0 {
			t.Errorf("%s reached the provider", class)
		}
	}
}

// The gate fails open: a gate that cannot answer must not stop the platform's own calls.
func TestAGateThatFailsLetsTheCallThroughAndCountsIt(t *testing.T) {
	srv := newOllama(t, interpretation)
	gate := &gateFunc{fn: func(*usage.Origin) error { return errors.New("the limit state is unreadable") }}
	m, rec, o := openWithGate(t, srv, gate)
	if err := infer(withOrigin("acct_1", "u1", usage.ClassLive), m); err != nil {
		t.Fatalf("a broken gate stopped the call: %v", err)
	}
	if srv.requests() != 1 || len(rec.calls) != 1 {
		t.Fatalf("requests = %d, records = %d; the call must run and be recorded", srv.requests(), len(rec.calls))
	}
	if n := o.Count("robotelos.usage.gate_failed"); n != 1 {
		t.Fatalf("gate_failed = %d, want 1", n)
	}
}

// A call with no origin names no account, so no limit applies to it; without a gate nothing is asked.
func TestACallWithoutAnOriginOrWithoutAGateIsNotGated(t *testing.T) {
	srv := newOllama(t, interpretation)
	gate := &gateFunc{fn: func(*usage.Origin) error { return &usage.LimitError{Reason: usage.ReasonSuspended} }}
	m, _, _ := openWithGate(t, srv, gate)
	if err := infer(context.Background(), m); err != nil {
		t.Fatalf("no origin: %v", err)
	}
	if gate.asked != 0 {
		t.Errorf("the gate was asked %d times without an origin", gate.asked)
	}
	m2, _, _ := openWithGate(t, newOllama(t, interpretation), nil)
	if err := infer(withOrigin("acct_1", "", usage.ClassLive), m2); err != nil {
		t.Fatalf("no gate: %v", err)
	}
}

// The gate is asked once per call, before the provider, with the origin of the call.
func TestTheGateIsAskedOncePerCallWithTheOrigin(t *testing.T) {
	srv := newOllama(t, interpretation)
	var seen []usage.Origin
	gate := &gateFunc{fn: func(o *usage.Origin) error {
		seen = append(seen, usage.Origin{AccountID: o.AccountID, MemberID: o.MemberID, TrafficClass: o.TrafficClass})
		return nil
	}}
	m, _, _ := openWithGate(t, srv, gate)
	for range 3 {
		if err := infer(withOrigin("acct_1", "u7", usage.ClassTestPlayground), m); err != nil {
			t.Fatal(err)
		}
	}
	if len(seen) != 3 || seen[0].AccountID != "acct_1" || seen[0].MemberID != "u7" || seen[0].TrafficClass != usage.ClassTestPlayground {
		t.Fatalf("gate saw %+v", seen)
	}
}
