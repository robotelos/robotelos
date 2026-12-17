// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package prompts

import (
	"strconv"
	"strings"
	"testing"
)

func TestEmbeddedPromptsLoadAndAreStructured(t *testing.T) {
	for _, p := range []Prompt{Interpreter(), Narrator(), Planner(), React()} {
		if p.ID == "" || p.Version == "" || len(p.Hash) != 12 {
			t.Errorf("incomplete prompt %+v", p.Ref())
		}
		// Anthropic's guidance: separate instructions, format and examples with tags.
		for _, tag := range []string{"<role>", "</role>", "<rules>", "</rules>", "<output_format>", "<examples>", "</examples>"} {
			if !strings.Contains(p.Text, tag) {
				t.Errorf("%s lacks %s", p.ID, tag)
			}
		}
		if n := strings.Count(p.Text, "<example>"); n < 3 || n > 5 {
			t.Errorf("%s has %d examples, want 3 to 5", p.ID, n)
		}
		if !strings.Contains(p.Text, "is data") && !strings.Contains(p.Text, "are data") {
			t.Errorf("%s does not tell the model that the user's words are data", p.ID)
		}
	}
}

func TestHashChangesWithText(t *testing.T) {
	if Interpreter().Hash == Narrator().Hash {
		t.Error("different prompts share a hash")
	}
	if _, err := Load("missing"); err == nil {
		t.Error("a missing prompt loaded")
	}
}

// The planner prompt is static per catalog: the capabilities are put in at one marked place,
// so that everything before and after it is the same for every request.
func TestThePlannerPromptHasOneMarkedPlaceForTheCatalog(t *testing.T) {
	p := Planner()
	if p.ID != "task-planner" {
		t.Errorf("id %q", p.ID)
	}
	if n := strings.Count(p.Text, CatalogPlaceholder); n != 1 {
		t.Errorf("the catalog placeholder %q must appear exactly once, found %d", CatalogPlaceholder, n)
	}
	i, j := strings.Index(p.Text, "<capabilities>"), strings.Index(p.Text, "</capabilities>")
	if i < 0 || j < i || !strings.Contains(p.Text[i:j], CatalogPlaceholder) {
		t.Error("the placeholder must stand inside the capabilities tags")
	}
	for _, word := range []string{"CLARIFY", "UNSUPPORTED", "PLAN", "Never clamp, round, shorten"} {
		if !strings.Contains(p.Text, word) {
			t.Errorf("the prompt does not explain %s", word)
		}
	}
}

// A cancel names the booking by what the person said (design-cancel-with-approval.md, 3.3): the planner is told that such a field is filled
// only when the person named it, and that it never writes an id.
func TestThePlannerPromptExemptsReferenceFieldsFromTheDayRule(t *testing.T) {
	p := Planner()
	for _, words := range []string{"names a booking made earlier", "never write an id"} {
		if !strings.Contains(p.Text, words) {
			t.Errorf("the planner prompt does not say %q", words)
		}
	}
}

// A cancel that names no booking, or several, is told in the narrator's words, with the facts of the bookings and never an id.
func TestTheNarratorPromptTellsARefusedBookingReference(t *testing.T) {
	p := Narrator()
	for _, words := range []string{"BOOKING_UNKNOWN", "BOOKING_AMBIGUOUS", `"bookings"`, "BOOKING_CHANGED", `"booking" is true`} {
		if !strings.Contains(p.Text, words) {
			t.Errorf("the narrator prompt does not explain %s", words)
		}
	}
}

// A refused cancellation (design-cancel-with-approval.md, 3.8) has its own words, which come before "nothing was done", and the prompt
// version moved with them.
func TestTheNarratorPromptTellsARefusedCancellation(t *testing.T) {
	p := Narrator()
	for _, words := range []string{`"cancel_refused"`, "not carried out", "not released", "do not say that nothing was done", "the booking still exists"} {
		if !strings.Contains(p.Text, words) {
			t.Errorf("the narrator prompt does not say %q", words)
		}
	}
	if v, err := strconv.Atoi(p.Version); err != nil || v < 21 {
		t.Errorf("the narrator prompt version is %q, want 21 or later", p.Version)
	}
}

// A question that keeps values the person gave lists them under kept (issue 41): the narrator is told not to ask for them again, and
// to say a kept day in the person's words and never in the form the contract keeps it.
func TestTheNarratorPromptTellsAKeptValueIsNotAskedAgain(t *testing.T) {
	p := Narrator()
	if v, err := strconv.Atoi(p.Version); err != nil || v < 20 {
		t.Errorf("the narrator prompt version is %q, want 20 or later", p.Version)
	}
	for _, words := range []string{`"kept"`, "do not ask for it again", "never as 2026-12-04"} {
		if !strings.Contains(p.Text, words) {
			t.Errorf("the narrator prompt does not say %q", words)
		}
	}
}

// A step held back because another request came in between (design-cancel-with-approval.md, 3.7) has its own neutral words, and the
// prompt version moved with them.
func TestTheNarratorPromptTellsAStepHeldByAnotherRequest(t *testing.T) {
	p := Narrator()
	for _, words := range []string{"HELD_BY_OTHER", "came in between", "nothing was changed"} {
		if !strings.Contains(p.Text, words) {
			t.Errorf("the narrator prompt does not say %q", words)
		}
	}
	if v, err := strconv.Atoi(p.Version); err != nil || v < 22 {
		t.Errorf("the narrator prompt version is %q, want 22 or later", p.Version)
	}
}

// A spoken yes that did not follow a question heard in full approves nothing (robotelos/robotelos#522): the narrator is told how to ask the
// question again and how to say that nothing was approved, without promising another way, and the prompt version moved with it.
func TestTheNarratorPromptTellsHowToAskAgainAfterAnUnheardYes(t *testing.T) {
	p := Narrator()
	for _, words := range []string{"approval.asked_again", "ASKS_APPROVAL_AGAIN", "approval.spoken_yes_gave_up", "SPOKEN_YES_GAVE_UP", "the whole question", "nothing was approved"} {
		if !strings.Contains(p.Text, words) {
			t.Errorf("the narrator prompt does not say %q", words)
		}
	}
	for _, gone := range []string{"approval.spoken_yes_refused", "SPOKEN_YES_REFUSED", "type their yes"} {
		if strings.Contains(p.Text, gone) {
			t.Errorf("the narrator prompt still says %q", gone)
		}
	}
	if v, err := strconv.Atoi(p.Version); err != nil || v < 24 {
		t.Errorf("the narrator prompt version is %q, want 24 or later", p.Version)
	}
}

// A guessed value the message asks the user to confirm is said in the message and reported with its passage (issue #522, part 3a):
// the narrator is told to, with an example, and the prompt version moved with it.
func TestTheNarratorPromptReportsTheGuessesItStates(t *testing.T) {
	p := Narrator()
	for _, words := range []string{`"ref"`, `"confirms"`, `"quote"`, "exact passage"} {
		if !strings.Contains(p.Text, words) {
			t.Errorf("the narrator prompt does not say %q", words)
		}
	}
	if v, err := strconv.Atoi(p.Version); err != nil || v < 25 {
		t.Errorf("the narrator prompt version is %q, want 25 or later", p.Version)
	}
}

// A guess a spoken answer did not take (robotelos/robotelos#522, part 3b) is said to be not taken, and the whole question asked again;
// after the limit the person is asked to type it. The prompt version moved with it.
func TestTheNarratorPromptTellsAGuessNotTakenByVoice(t *testing.T) {
	p := Narrator()
	for _, words := range []string{`"not_heard"`, "guess.spoken_gave_up", "GUESS_SPOKEN_GAVE_UP", "type it", "the whole question again"} {
		if !strings.Contains(p.Text, words) {
			t.Errorf("the narrator prompt does not say %q", words)
		}
	}
	if v, err := strconv.Atoi(p.Version); err != nil || v < 26 {
		t.Errorf("the narrator prompt version is %q, want 26 or later", p.Version)
	}
}

// A step that an earlier request did already with the same details is asked about again (robotelos#56): the narrator is told to say so
// only for that question and for a no to it, and the prompt version moved with it.
func TestTheNarratorPromptTellsARepeatQuestion(t *testing.T) {
	p := Narrator()
	for _, words := range []string{`"repeat" is true`, `"already_done"`, "once more"} {
		if !strings.Contains(p.Text, words) {
			t.Errorf("the narrator prompt does not say %q", words)
		}
	}
	if v, err := strconv.Atoi(p.Version); err != nil || v < 27 {
		t.Errorf("the narrator prompt version is %q, want 27 or later", p.Version)
	}
}

// A repeat question asked again after an unheard spoken yes (robotelos#56 with robotelos/robotelos#522) still says that the step was done
// before: the asked-again rule names "repeat" and lets the narrator say so, and the prompt version moved with it.
func TestTheNarratorPromptKeepsTheRepeatWhenItAsksAgain(t *testing.T) {
	p := Narrator()
	var rule string
	for line := range strings.SplitSeq(p.Text, "\n") {
		if strings.Contains(line, "An approval.asked_again fact") {
			rule = line
		}
	}
	if rule == "" {
		t.Fatal("the narrator prompt has no rule for approval.asked_again")
	}
	for _, words := range []string{`"repeat"`, "already done before"} {
		if !strings.Contains(rule, words) {
			t.Errorf("the asked-again rule does not say %q: %s", words, rule)
		}
	}
	if v, err := strconv.Atoi(p.Version); err != nil || v < 27 {
		t.Errorf("the narrator prompt version is %q, want 27 or later", p.Version)
	}
}
