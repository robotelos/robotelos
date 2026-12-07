// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package interaction

import (
	"strings"
	"unicode"
)

// Turn is one finalized user turn.
type Turn struct {
	Text string
}

// RouteKind says what the router decided.
type RouteKind int

const (
	// NoDomainAction: the router is sure the turn needs no work and no classification
	// model. Acts says what it is; the narrator still writes the reply.
	NoDomainAction RouteKind = iota
	// InterpretNeeded: the router cannot rule the turn out; ask the interpreter.
	InterpretNeeded
)

// Routing is the router's decision. It never contains words for the user.
type Routing struct {
	Kind        RouteKind
	Disposition string
	Acts        []Act
	ReasonCode  string
}

// Route decides cheaply whether a turn can be classified without a model. The only turn it can rule out is an empty one: the code holds
// no list of words in any language, so a thank-you, a greeting and a request are all the interpreter's to read. It performs no I/O and
// never creates work.
func Route(t Turn) Routing {
	norm := normalize(t.Text)
	if norm == "" {
		return Routing{Kind: NoDomainAction, Disposition: Silent, ReasonCode: "EMPTY_TURN"}
	}
	return Routing{Kind: InterpretNeeded, ReasonCode: "NO_DETERMINISTIC_MATCH"}
}

// normalize lowercases, drops punctuation and collapses space, so "Thank you!" and
// "thank   you" match the same entry.
func normalize(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		case unicode.IsSpace(r), r == '-':
			b.WriteRune(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}
