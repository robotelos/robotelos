// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"context"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

// A question that could not be told (docs/architecture/design-lost-question.md, L1b): the engine marks it untold when the report that
// asks gives up, and the agent's turn for the person's next message asks it.

// untoldObligations are the questions the turn for the message trigger is to ask (engine.Obligation.Untold). A handoff is told alone, with
// what was prepared for it, so one comes at a time and after the ordinary questions; the others stay untold for a later turn.
func untoldObligations(obligations []engine.Obligation, trigger string) []engine.Obligation {
	var out, handoffs []engine.Obligation
	for _, o := range obligations {
		switch {
		case !o.Untold(trigger):
		case o.Handoff:
			handoffs = append(handoffs, o)
		default:
			out = append(out, o)
		}
	}
	if len(out) == 0 && len(handoffs) > 0 {
		return handoffs[:1]
	}
	return out
}

// asksFor says whether the message asserts that it asks for the values of the fact (NEEDS_INPUT).
func asksFor(msg narrator.Message, fact string) bool {
	for _, a := range msg.Asserts {
		if a.Kind == narrator.AssertNeedsInput && a.Fact == fact {
			return true
		}
	}
	return false
}

// withoutFact is facts without the fact of that id.
func withoutFact(facts []narrator.Fact, id string) []narrator.Fact {
	out := make([]narrator.Fact, 0, len(facts))
	for _, f := range facts {
		if f.ID != id {
			out = append(out, f)
		}
	}
	return out
}

// markTold records that the reply to the message trigger asked the questions. A question that was told or marked again meanwhile is
// left alone. A failure does not fail the turn, whose reply is written: the question stays untold, and the next turn asks it again.
func (a *Agent) markTold(ctx context.Context, account string, untold []engine.Obligation, trigger string) {
	for _, o := range untold {
		if _, err := engine.MarkTold(ctx, a.DB, account, o, trigger); err != nil {
			a.log().Warn("goalagent: the question was asked but could not be marked told; the next turn asks it again", "wait", o.ID, "error", err)
		}
	}
}
