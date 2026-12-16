// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// The wait of a question asked before a plan exists (a planless plan.needs_input report, answered with SubmitAnswer) keeps a guess to
// confirm when the decision's asks hold one, and its report carries no confirm_refs, so its message names no guess key
// (robotelos/robotelos#522, part 3b, item 6). The decision is built by hand: no planning path that gives this question a guess was found
// (see design-voice-barge-in.md 3.6). The spoken-guess rule of the goal agent does not judge answers to it.
func TestAQuestionWithoutAPlanKeepsAGuessItIsGivenWithoutAKey(t *testing.T) {
	d := taskplanner.Decision{Kind: taskplanner.DecideClarify, FromSlots: true, Asks: []taskplanner.Ask{
		{Capability: "taxi.book", Field: "time", Reason: taskplanner.AskConfirm, Assumed: json.RawMessage(`"18:30"`)},
	}}
	st := &runState{ID: "run_1", Conversation: "conv_1", Request: Request{AgentID: "agent", Text: "book a taxi"}}
	in, err := planlessReportInput(st, reportNeedsInput, narratorFact("plan.needs_input", needsInput(d, emptyCatalog(t))))
	if err != nil {
		t.Fatal(err)
	}
	w := Wait{Payload: askedPayload(in)}
	lines := w.Descriptions()
	if len(lines) != 1 || !strings.Contains(lines[0], "a guess is on offer") || !strings.Contains(lines[0], "18:30") {
		t.Fatalf("the wait does not keep the guess: %v (payload %s)", lines, w.Payload)
	}
	if strings.Contains(string(in), "confirm_refs") {
		t.Fatalf("the planless report names guess keys: %s", in)
	}
}
