// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"testing"

	"github.com/robotelos/robotelos/protocol/usage"
)

func TestAModelCallOfARunCarriesTheRunsOrigin(t *testing.T) {
	st := runState{
		ID: "run-1", Account: "acc-1", Conversation: "conv-1", Epoch: 3,
		Request: Request{AgentID: "agent-1", Origin: Origin{Principal: "user-7"}},
	}
	ctx := withRunUsageOrigin(t.Context(), &st)
	o, ok := usage.From(ctx)
	if !ok {
		t.Fatal("the context of a run has no usage origin")
	}
	if o.AccountID != "acc-1" || o.ConversationID != "conv-1" || o.AgentID != "agent-1" || o.MemberID != "user-7" || o.TrafficClass != usage.ClassLive {
		t.Errorf("origin = %+v", o)
	}
	if o.TurnID != "run-1" || o.Attempt != 3 {
		t.Errorf("a claim of a run is an attempt: turn %q attempt %d, want run-1 and 3", o.TurnID, o.Attempt)
	}
	if k1, k2 := o.SourceKey(), o.SourceKey(); k1 == k2 || k1 != "run-1/3/1" {
		t.Errorf("source keys %q, %q: want run-1/3/1 then a new one", k1, k2)
	}
}

func TestARunWithoutAnAccountHasNoOrigin(t *testing.T) {
	ctx := withRunUsageOrigin(t.Context(), &runState{ID: "run-1"})
	if _, ok := usage.From(ctx); ok {
		t.Error("a run with no account must carry no origin: the call is counted as unattributed")
	}
}
