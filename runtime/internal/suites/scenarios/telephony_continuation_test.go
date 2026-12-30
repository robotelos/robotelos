//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

func telephoneScenarioClient(t *testing.T, w *world, principal server.Principal, kind string) *robotelos.Client {
	t.Helper()
	link, peer := transport.Pipe()
	go func() { _ = w.srv.Serve(w.ctx, peer, principal) }()
	c, err := robotelos.FromConn(w.ctx, link, "telephony-"+kind, robotelos.WithKind(kind))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

// The separate mixed-speech connection can leave while an action the owner
// authorized on a companion is in flight. The real engine and journal own
// the result through hang-up and through a fresh companion subscription.
func TestTelephonyHangupPreservesCompanionAuthorizedWork(t *testing.T) {
	w, _ := approvalWorld(t, RideAfterTable)
	w.interp.On("yes, go ahead", InterpretApprove)
	taxi := &holdingRestaurant{Restaurant: w.taxi, release: make(chan struct{})}
	t.Cleanup(taxi.Release)
	w.providers = map[string]engine.Provider{"restaurant.reserve": w.rest, "taxi.book": taxi}
	w.start(w.engine("telephony-test-engine", engine.Hooks{}))

	mixed := telephoneScenarioClient(t, w, server.Principal{
		Via: server.ViaDirect,
		ID:  "par_lab_mixed", Account: alice.Account, Display: "Shared telephone call",
	}, "voice")
	if _, err := mixed.Start(w.ctx, "concierge", "Shared call"); err != nil {
		t.Fatal(err)
	}
	companion := telephoneScenarioClient(t, w, alice, "text")
	personal, err := companion.Start(w.ctx, "concierge", "Private work")
	if err != nil {
		t.Fatal(err)
	}
	convID := personal.ID()
	if _, err := mixed.Open(w.ctx, convID); err == nil {
		t.Fatal("mixed-speech principal could subscribe to the owner's conversation")
	} else if rejected, ok := errors.AsType[*protocol.Error](err); !ok || rejected.Code != protocol.CodeUnknownConversation {
		t.Fatalf("private subscription returned %v, want unknown conversation", err)
	}
	if err := personal.Send(w.ctx, askRide); err != nil {
		t.Fatal(err)
	}
	awaitTelephonyApproval(t, w, personal.Next)
	if err := personal.Send(w.ctx, "yes, go ahead"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the authorized provider call to be in flight", taxi.Entered)
	goal := w.str(`SELECT goal_id FROM robotelos_engine_runs`)
	operation := w.str(`SELECT op_key FROM robotelos_engine_operations WHERE capability = 'taxi.book'`)
	if goal == "" || operation == "" {
		t.Fatal("work lacks durable identity")
	}

	if err := mixed.Close(); err != nil {
		t.Fatal(err)
	}
	if err := companion.Close(); err != nil {
		t.Fatal(err)
	}
	taxi.Release()

	w.eventually("the same goal to complete without active clients", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	if got := w.str(`SELECT goal_id FROM robotelos_engine_runs`); got != goal {
		t.Fatalf("goal changed: %q, want %q", got, goal)
	}
	if got := w.str(`SELECT op_key FROM robotelos_engine_operations WHERE capability = 'taxi.book' AND state = 'SUCCEEDED'`); got != operation {
		t.Fatalf("operation changed: %q, want %q", got, operation)
	}
	if got := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'taxi.book'`); got != 1 {
		t.Fatalf("taxi operation count = %d, want one", got)
	}
	if applied, invoked := w.taxi.Counts(); applied != 1 || invoked != 1 {
		t.Fatalf("taxi applied=%d invoked=%d, want one each", applied, invoked)
	}

	reconnected := telephoneScenarioClient(t, w, alice, "text")
	reopened, err := reconnected.Open(w.ctx, convID)
	if err != nil {
		t.Fatal(err)
	}
	done := func(m client.Message) bool { return !m.Mine && strings.Contains(m.Text, "Done:") }
	if slices.ContainsFunc(reopened.Projection().Messages, done) {
		return
	}
	for {
		message, err := reopened.Next(w.ctx)
		if err != nil {
			t.Fatalf("read durable result: %v", err)
		}
		if done(message) {
			return
		}
	}
}

func awaitTelephonyApproval(t *testing.T, w *world, next func(context.Context) (client.Message, error)) {
	t.Helper()
	for {
		message, err := next(w.ctx)
		if err != nil {
			t.Fatalf("read companion approval: %v", err)
		}
		if !message.Mine && strings.Contains(message.Text, "yes or no") {
			return
		}
	}
}

func TestTelephonyHangupRetainsApprovalWithoutDispatch(t *testing.T) {
	w, _ := approvalWorld(t, RideAfterTable)
	w.interp.On("no, don't", InterpretReject)
	w.start(w.engine("telephony-test-engine", engine.Hooks{}))

	mixed := telephoneScenarioClient(t, w, server.Principal{
		Via: server.ViaDirect,
		ID:  "par_lab_mixed", Account: alice.Account, Display: "Shared telephone call",
	}, "voice")
	if _, err := mixed.Start(w.ctx, "concierge", "Shared call"); err != nil {
		t.Fatal(err)
	}
	companion := telephoneScenarioClient(t, w, alice, "text")
	personal, err := companion.Start(w.ctx, "concierge", "Private work")
	if err != nil {
		t.Fatal(err)
	}
	if err := personal.Send(w.ctx, askRide); err != nil {
		t.Fatal(err)
	}
	awaitTelephonyApproval(t, w, personal.Next)
	goal := w.str("SELECT goal_id FROM robotelos_engine_runs")
	if goal == "" {
		t.Fatal("pending approval lacks a durable goal")
	}

	if err := mixed.Close(); err != nil {
		t.Fatal(err)
	}
	if err := companion.Close(); err != nil {
		t.Fatal(err)
	}

	reconnected := telephoneScenarioClient(t, w, alice, "text")
	reopened, err := reconnected.Open(w.ctx, personal.ID())
	if err != nil {
		t.Fatal(err)
	}
	if applied, invoked := w.taxi.Counts(); applied != 0 || invoked != 0 {
		t.Fatalf("hang-up dispatched an unapproved action: applied=%d invoked=%d", applied, invoked)
	}
	if err := reopened.Send(w.ctx, "no, don't"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the same goal to be cancelled by the authenticated owner", func() bool {
		return w.count("SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED'") == 1
	})
	if got := w.str("SELECT goal_id FROM robotelos_engine_runs"); got != goal {
		t.Fatalf("goal changed: %q, want %q", got, goal)
	}
	if applied, invoked := w.taxi.Counts(); applied != 0 || invoked != 0 {
		t.Fatalf("rejected action: applied=%d invoked=%d, want zero", applied, invoked)
	}
}
