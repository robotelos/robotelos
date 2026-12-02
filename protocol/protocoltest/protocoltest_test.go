// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package protocoltest_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/protocoltest"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/faulttest"
)

var (
	user  = protocoltest.NewPrincipal("user-1", "acct-1")
	other = protocoltest.NewPrincipal("user-2", "acct-2")
)

func TestScriptedAgent(t *testing.T) {
	env := protocoltest.Start(t, protocoltest.WithAgent("bot", protocoltest.Reply("one", "two")))
	conv, err := env.Connect(user).Start(env.Context(), "bot", "t")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"one", "two", "two"} {
		r, err := conv.Ask(env.Context(), "q")
		if err != nil || r.Text != want {
			t.Fatalf("want %q, got %+v %v", want, r, err)
		}
	}
}

func TestMockAgentAsksForApproval(t *testing.T) {
	env := protocoltest.Start(t)
	conv, err := env.Connect(user).Start(env.Context(), "mock", "t")
	if err != nil {
		t.Fatal(err)
	}
	if err := conv.Send(env.Context(), "run ls"); err != nil {
		t.Fatal(err)
	}
	a, err := conv.WaitApproval(env.Context())
	if err != nil || !strings.Contains(a.Summary, "ls") {
		t.Fatalf("%+v %v", a, err)
	}
	if err := conv.Reject(env.Context(), a.ID); err != nil {
		t.Fatal(err)
	}
}

func TestAnAgentThatFailsEndsTheTurnAsAFailedOutcome(t *testing.T) {
	env := protocoltest.Start(t, protocoltest.WithAgent("broken", server.TextAgent(
		func(context.Context, string) (string, error) { return "", errors.New("boom") })))
	conv, err := env.Connect(user).Start(env.Context(), "broken", "t")
	if err != nil {
		t.Fatal(err)
	}
	r, err := conv.Ask(env.Context(), "hi")
	if err != nil || r.Type != "robotelos.outcome" {
		t.Fatalf("want an outcome, got %+v %v", r, err)
	}
}

func TestAccountsAreSeparated(t *testing.T) {
	env := protocoltest.Start(t)
	conv, err := env.Connect(user).Start(env.Context(), "mock", "private")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.Connect(other).Open(env.Context(), conv.ID()); err == nil {
		t.Fatal("another account must not open the conversation")
	}
}

// An application using the friendly client sees one message even when the store
// applies the commit and reports an error: the client retries with the same
// command id.
func TestFaultsLetAnApplicationSurviveALostAcknowledgement(t *testing.T) {
	// A slow agent, so that the first update after arming is the user's command,
	// not the agent's reply.
	env := protocoltest.Start(t, protocoltest.WithFaults(), protocoltest.WithAgent("slow", mockagent.Agent{Delay: time.Hour}))
	if env.Faults() == nil {
		t.Fatal("WithFaults must give the test a handle")
	}
	conv, err := env.Connect(user).Start(env.Context(), "slow", "t")
	if err != nil {
		t.Fatal(err)
	}
	env.Faults().Arm(faulttest.Fault{Op: "update", Mode: faulttest.After})
	if err := conv.Send(env.Context(), "hello"); err != nil {
		t.Fatalf("the friendly client must retry a lost acknowledgement: %v", err)
	}
	if env.Faults().Fired() != 1 {
		t.Fatalf("the fault fired %d times, want 1", env.Faults().Fired())
	}
	events := faulttest.CheckJournal(t, env.Faults().Store, user.Account, conv.ID(), 0)
	messages := 0
	for _, e := range events {
		if e.Event.Type == "robotelos.message" && e.Event.Sender == user.ID {
			messages++
		}
	}
	if messages != 1 {
		t.Fatalf("%d messages from the user, want exactly 1", messages)
	}
}

func TestFaultsAreAbsentUnlessAsked(t *testing.T) {
	if protocoltest.Start(t).Faults() != nil {
		t.Fatal("Faults must be nil without WithFaults")
	}
}
