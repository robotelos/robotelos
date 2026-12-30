// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package usage

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func TestTheKeyOfACallIsTurnAttemptAndOrdinal(t *testing.T) {
	o := &Origin{TurnID: "turn_1", Attempt: 2}
	if a, b := o.SourceKey(), o.SourceKey(); a != "turn_1/2/1" || b != "turn_1/2/2" {
		t.Fatalf("keys %q and %q, want turn_1/2/1 and turn_1/2/2", a, b)
	}
}

func TestAnotherAttemptOfTheSameTurnHasOtherKeys(t *testing.T) {
	first, second := &Origin{TurnID: "t", Attempt: 1}, &Origin{TurnID: "t", Attempt: 2}
	if first.SourceKey() == second.SourceKey() {
		t.Fatal("a re-executed turn reused the key of its first attempt")
	}
}

func TestTheOriginTravelsInTheContext(t *testing.T) {
	if _, ok := From(context.Background()); ok {
		t.Fatal("an empty context has an origin")
	}
	o := &Origin{AccountID: "acct_1"}
	got, ok := From(WithOrigin(context.Background(), o))
	if !ok || got != o {
		t.Fatalf("From = %v, %v; want the same origin", got, ok)
	}
	if _, ok := From(WithOrigin(context.Background(), nil)); ok {
		t.Fatal("a nil origin counts as an origin")
	}
}

func TestALimitErrorMatchesTheSentinelAndKeepsItsReason(t *testing.T) {
	var err error = &LimitError{Reason: ReasonMemberBudget}
	wrapped := fmt.Errorf("call the model: %w", err)
	if !errors.Is(wrapped, ErrLimitReached) {
		t.Fatal("a wrapped limit error must match ErrLimitReached")
	}
	var le *LimitError
	if !errors.As(wrapped, &le) || le.Reason != ReasonMemberBudget {
		t.Fatalf("reason lost: %v", wrapped)
	}
	if errors.Is(errors.New("other"), ErrLimitReached) {
		t.Fatal("an unrelated error matched")
	}
	if got := err.Error(); got != "usage: the limit is reached (member_budget)" {
		t.Fatalf("message = %q", got)
	}
}
