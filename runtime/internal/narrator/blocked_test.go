// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package narrator

import (
	"errors"
	"testing"
)

var blockedFacts = []Fact{
	{ID: "f1", Kind: KindUserMessage, Data: map[string]any{"text": "maybe"}},
	{ID: "f2", Kind: KindPlanBlocked, Data: map[string]any{"ask": []any{map[string]any{"field": "time"}}}},
}

// The person was asked as often as allowed. What the narrator may say is that this cannot go on:
// it is a refusal, supported by the blocked fact, and it can neither ask once more nor claim a result.
func TestABlockedRunIsToldAsSomethingThatCannotBeDone(t *testing.T) {
	ok := `{"text":"I still need the time, so I cannot go on. Start again with it when you have it.","asserts":[{"kind":"CANNOT_DO","fact":"f2"}]}`
	if _, err := Decode([]byte(ok), blockedFacts); err != nil {
		t.Fatalf("%v", err)
	}
	for name, raw := range map[string]string{
		"asks again":         `{"text":"At what time?","asserts":[{"kind":"NEEDS_INPUT","fact":"f2"}]}`,
		"claims it started":  `{"text":"On it.","asserts":[{"kind":"WORK_ACCEPTED","fact":"f2"}]}`,
		"claims it is done":  `{"text":"Done.","asserts":[{"kind":"GOAL_ACHIEVED","fact":"f2"}]}`,
		"names a fact id":    `{"text":"f2 says no.","asserts":[{"kind":"CANNOT_DO","fact":"f2"}]}`,
		"asserts the user's": `{"text":"Sure.","asserts":[{"kind":"CANNOT_DO","fact":"f1"}]}`,
	} {
		if _, err := Decode([]byte(raw), blockedFacts); !errors.Is(err, ErrRejected) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
