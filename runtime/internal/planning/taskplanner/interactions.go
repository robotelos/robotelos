// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import "strings"

// DefaultMaxAsks is how often a person is asked for values in one request before the run is
// blocked. It is the default of interactions.ts in the predecessor.
const DefaultMaxAsks = 2

// InteractionKind is what the person is to be given next.
type InteractionKind string

// The kinds of interaction.
const (
	InteractionReady   InteractionKind = "READY"   // nothing is missing: go on with the plan
	InteractionAsk     InteractionKind = "ASK"     // ask for the values, or have a guess confirmed
	InteractionBlocked InteractionKind = "BLOCKED" // the limit of questions is reached: stop asking
)

// Interaction is the pure decision of NextInteraction.
type Interaction struct {
	Kind InteractionKind
	Asks []Ask
	// Asked is how many times the person has been asked after this decision: one more than
	// before for an ASK, unchanged otherwise.
	Asked int
}

// NextInteraction decides from the asks that the slots produced and from how often the person
// was asked already. A request that needs values is asked for them up to maxAsks times; after
// that the run is blocked, so that a person who cannot give a value is told so and is not
// asked again and again. A maxAsks of zero or less selects DefaultMaxAsks. Pure and total.
func NextInteraction(asks []Ask, asked, maxAsks int) Interaction {
	if maxAsks <= 0 {
		maxAsks = DefaultMaxAsks
	}
	switch {
	case len(asks) == 0:
		return Interaction{Kind: InteractionReady, Asked: asked}
	case asked >= maxAsks:
		return Interaction{Kind: InteractionBlocked, Asks: asks, Asked: asked}
	}
	return Interaction{Kind: InteractionAsk, Asks: asks, Asked: asked + 1}
}

// RequestWithAnswers is the text the planner is given once the person has answered: the
// request as it was made and the answers, one to a line, in the order they came. The
// planner reads the whole of it as the request, so a day named in an answer is resolved like
// any other. An answer without words is left out.
func RequestWithAnswers(request string, answers []string) string {
	var b strings.Builder
	b.WriteString(request)
	for _, a := range answers {
		if a = strings.TrimSpace(a); a != "" {
			b.WriteString("\n")
			b.WriteString(a)
		}
	}
	return b.String()
}
