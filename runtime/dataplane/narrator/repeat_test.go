// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package narrator

import (
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/prompts"
)

// A person who asks to hear an approval question again gets the whole question again (robotelos/robotelos#522): the message is written
// by a model, never by a fixed sentence, and asserts that it asks the approval again.
func TestARepeatedApprovalQuestionIsWrittenByAModelAndAsksTheApprovalAgain(t *testing.T) {
	if got := AllowedAsserts([]Fact{{ID: "q1", Kind: KindApprovalRepeated}}); !slices.Equal(got, []string{AssertAsksApprovalAgain}) {
		t.Errorf("a repeated question offers %v, want only %s", got, AssertAsksApprovalAgain)
	}
	if text, ok := Fallback(Fact{ID: "q1", Kind: KindApprovalRepeated, Data: map[string]any{"what": "book a taxi"}}); ok {
		t.Errorf("the repeated question has a fixed sentence: %q", text)
	}
}

// The prompt tells the model how to write a repeated question, and that a spoken yes given up on is told with the two ways that are
// left: to ask to hear the question again, or to agree in writing on a screen. The wording is the model's.
func TestTheNarratorPromptCoversTheRepeatAndTheWaysLeftAfterAGiveUp(t *testing.T) {
	text := prompts.Narrator().Text
	rule := func(fact string) string {
		for line := range strings.SplitSeq(text, "\n") {
			if strings.Contains(line, "An "+fact+" fact") || strings.Contains(line, "A "+fact+" fact") {
				return line
			}
		}
		return ""
	}
	if r := rule(KindApprovalRepeated); r == "" || !strings.Contains(r, "ASKS_APPROVAL_AGAIN") {
		t.Errorf("no rule for %s that declares ASKS_APPROVAL_AGAIN: %q", KindApprovalRepeated, r)
	}
	gaveUp := rule(KindSpokenYesGaveUp)
	if !strings.Contains(gaveUp, "hear the question again") || !strings.Contains(gaveUp, "in writing") || strings.Contains(gaveUp, "do not offer another way") {
		t.Errorf("the rule for %s does not offer the repeat and the written yes: %q", KindSpokenYesGaveUp, gaveUp)
	}
	if !strings.Contains(rule(KindGuessSpokenGaveUp), "hear the question again") {
		t.Errorf("the rule for %s does not mention the repeat", KindGuessSpokenGaveUp)
	}
}
