// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package conformance

import (
	"context"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
)

// FaultScenarios lists the scenarios that break the store under the server. They
// run only on a Target that has a Faults handle; on any other they are skipped,
// not failed. A server over a faulttest.Store (protocoltest does it with
// WithFaults), or over a database behind a proxy, shows that applications keep their promises on this
// transport when a commit is applied but not acknowledged, or refused.
func FaultScenarios() []Scenario {
	return []Scenario{
		{"AmbiguousCommitIsAppliedOnce", ambiguousCommit},
		{"RefusedCommandIsRetriedAndAppliedOnce", refusedCommand},
	}
}

func needFaults(t *testing.T, tg Target) Faults {
	t.Helper()
	if tg.Faults == nil {
		t.Skip("the target has no fault injection (Target.Faults)")
	}
	return tg.Faults
}

// copies counts how many times text is in the conversation, as the client sees it.
func copies(conv *robotelos.Conversation, self, text string) int {
	n := 0
	for _, m := range client.Project(conv.ID(), self, conv.Subscription().View()).Messages {
		if m.Text == text {
			n++
		}
	}
	return n
}

// settle waits until everything committed so far has reached the client. Events
// arrive in order, so the answer to a message sent now comes after every earlier
// event, including a duplicate that a retry would have committed.
func settle(t *testing.T, ctx context.Context, conv *robotelos.Conversation, self string) {
	t.Helper()
	must(t, conv.Send(ctx, "barrier"), "send the barrier message")
	until(t, ctx, conv, "the answer to the barrier message", func() bool {
		return strings.Contains(lastText(conv, self), "You said: barrier")
	})
}

// The store applies a command's commit and then reports an error. The friendly
// client retries with the same command id and the application sees one message.
func ambiguousCommit(t *testing.T, tg Target) {
	t.Helper()
	faults := needFaults(t, tg)
	ctx := ctxFor(t)
	c := tg.Connect(t, Principals[0])
	conv, err := c.Start(ctx, "mock", "ambiguous commit")
	must(t, err, "start")

	faults.LoseNextCommitAck()
	must(t, conv.Send(ctx, "applied once"), "send after a lost acknowledgement")
	if faults.Fired() < 1 {
		t.Fatal("no fault fired: the scenario did not exercise an ambiguous commit")
	}
	settle(t, ctx, conv, c.Principal())
	if n := copies(conv, c.Principal(), "applied once"); n != 1 {
		t.Fatalf("the message is in the conversation %d times, want exactly 1", n)
	}
}

// The store refuses a command twice, then works. The client's retries end with
// the command accepted, once.
func refusedCommand(t *testing.T, tg Target) {
	t.Helper()
	faults := needFaults(t, tg)
	ctx := ctxFor(t)
	c := tg.Connect(t, Principals[0])
	conv, err := c.Start(ctx, "mock", "refused command")
	must(t, err, "start")

	faults.RefuseNextCommands(2)
	must(t, conv.Send(ctx, "after refusals"), "send while the store refuses")
	if faults.Fired() < 1 {
		t.Fatal("no fault fired: the scenario did not exercise a refused command")
	}
	settle(t, ctx, conv, c.Principal())
	if n := copies(conv, c.Principal(), "after refusals"); n != 1 {
		t.Fatalf("the message is in the conversation %d times, want exactly 1", n)
	}
}
