// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
)

type scripted struct {
	err   error
	calls int
}

func (s *scripted) Reply(context.Context, []protocol.Event) (protocol.AgentTurn, error) {
	s.calls++
	return protocol.AgentTurn{}, s.err
}

func (s *scripted) Resume(ctx context.Context, h []protocol.Event, _ protocol.ApprovalRequest, _ bool) (protocol.AgentTurn, error) {
	return s.Reply(ctx, h)
}

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// A model server that is down opens the breaker, and the agent is no longer called; the turn is
// given back to the queue instead of ending as failed.
func TestTheGoalAgentIsGuardedAgainstAnOutageOfItsModels(t *testing.T) {
	inner := &scripted{err: fmt.Errorf("interpret: %w", models.ErrProviderUnavailable)}
	guarded := guard(inner, quiet())
	for range 5 {
		_, _ = guarded.Reply(context.Background(), nil)
	}
	calls := inner.calls
	_, err := guarded.Reply(context.Background(), nil)
	if !errors.Is(err, server.ErrAgentUnavailable) {
		t.Fatalf("after five outages the breaker must refuse: %v", err)
	}
	if inner.calls != calls {
		t.Fatalf("an open breaker must not call the agent (%d calls, %d before)", inner.calls, calls)
	}
}

// What the model said or what the agent made of it is not an outage: those turns fail one by one and
// do not hold back the others.
func TestOtherFailuresOfTheGoalAgentNeverOpenTheBreaker(t *testing.T) {
	inner := &scripted{err: errors.New("the narrator's claim was rejected")}
	guarded := guard(inner, quiet())
	for range 50 {
		if _, err := guarded.Reply(context.Background(), nil); errors.Is(err, server.ErrAgentUnavailable) {
			t.Fatal("a failure that is not an outage opened the breaker")
		}
	}
	if inner.calls != 50 {
		t.Fatalf("calls: %d", inner.calls)
	}
}
