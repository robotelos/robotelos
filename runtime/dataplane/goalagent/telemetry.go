// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"context"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/internal/obs"
)

// instruments are the numbers of the agent: what it made of a turn, and what it did with a question
// that was open or with a wish to stop. The words of the turn are never an attribute.
type instruments struct {
	turns metric.Int64Counter // robotelos.agent.turns by outcome
	stops metric.Int64Counter // robotelos.agent.stops by outcome
	waits metric.Int64Counter // robotelos.waits by kind and state (shared with the engine)
	// resolutions counts what came of a wish that is about one of several pieces of work: single (one candidate), chosen, asked.
	resolutions metric.Int64Counter // robotelos.agent.work_resolutions by outcome
	// guesses counts what came of a guessed value a spoken answer took without its words showing it (robotelos/robotelos#522, part 3b):
	// heard, unheard, gave_up. It is kept apart from the turns of a spoken yes to an approval.
	guesses metric.Int64Counter // robotelos.agent.spoken_guesses by outcome
}

func (a *Agent) instruments() *instruments {
	a.once.Do(func() {
		m := a.Telemetry.MeterOf(obs.ScopeAgent)
		turns, _ := m.Int64Counter("robotelos.agent.turns", metric.WithDescription("Turns of a person, by what the agent made of them"), metric.WithUnit("{turn}"))
		stops, _ := m.Int64Counter("robotelos.agent.stops", metric.WithDescription("Wishes to stop the work, by what came of them"), metric.WithUnit("{wish}"))
		waits, _ := m.Int64Counter("robotelos.waits", metric.WithDescription("Waits for a person, by kind and state (opened, resolved, cancelled)"), metric.WithUnit("{wait}"))
		resolutions, _ := m.Int64Counter("robotelos.agent.work_resolutions", metric.WithDescription("Wishes about one piece of work while several are open, by how the work was found"), metric.WithUnit("{wish}"))
		guesses, _ := m.Int64Counter("robotelos.agent.spoken_guesses", metric.WithDescription("Guessed values a spoken answer took without its words showing them, by what came of them"), metric.WithUnit("{guess}"))
		a.inst = &instruments{turns: turns, stops: stops, waits: waits, resolutions: resolutions, guesses: guesses}
	})
	return a.inst
}

func count(ctx context.Context, c metric.Int64Counter, kv ...attribute.KeyValue) {
	c.Add(ctx, 1, metric.WithAttributes(kv...))
}

// turnOutcome is what the agent made of a turn, in a word from a closed set. A yes that was not typed (robotelos/robotelos#522) is
// counted on its own by what came of it (spoken: "", spokenHeard, spokenUnheard or spokenGaveUp), not as a decision.
func turnOutcome(out interaction.Outcome, spoken string) string {
	switch {
	case spoken != "":
		return "spoken_yes_" + spoken
	case out.Disposition != interaction.Respond:
		return "silent"
	case out.Cancel:
		return "cancel"
	case out.Answer:
		return "answer"
	case out.Amend:
		return "amend"
	case out.Approve || out.Reject:
		return "decision"
	case out.Work:
		return "work"
	case out.Status:
		return "status"
	}
	for _, a := range out.Acts {
		if a.Kind == interaction.ActQuestion {
			return "question"
		}
	}
	return "chat"
}

// interpreted records what a turn was, as a number and as an event of the turn's span.
func (a *Agent) interpreted(ctx context.Context, outcome string) {
	count(ctx, a.instruments().turns, obs.KeyOutcome.String(outcome))
	trace.SpanFromContext(ctx).AddEvent("robotelos.turn.interpreted", trace.WithAttributes(obs.KeyOutcome.String(outcome)))
}

func (a *Agent) waitState(ctx context.Context, state string) {
	count(ctx, a.instruments().waits, obs.KeyKind.String("input"), obs.KeyState.String(state))
}
