// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"

	"github.com/robotelos/robotelos/protocol/usage"
)

// withRunUsageOrigin returns a context whose model calls record their usage for the run's account (ADR 0041). A claim
// of the run is an attempt, as a claim of a turn is: a pass that is taken over bills its calls again under other keys,
// and the calls of one claim are numbered. The member is the principal that sent the message that started the run.
// The class is "live", as the gateway sets it for every turn: the run does not know a test or an evaluation yet.
func withRunUsageOrigin(ctx context.Context, st *runState) context.Context {
	if st.Account == "" {
		return ctx
	}
	return usage.WithOrigin(ctx, &usage.Origin{
		AccountID: st.Account, ConversationID: st.Conversation, TurnID: st.ID, Attempt: int(st.Epoch),
		AgentID: st.Request.AgentID, MemberID: st.Request.Origin.Principal, TrafficClass: usage.ClassLive,
	})
}
