// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"slices"
)

// CodeRepeatsRefusal marks a revision whose new action steps all ask again for what a provider refused with evidence that nothing was done
// (issue #293): the same capability with the same input. It is the same request, refused before, and the revision makes no progress. The
// issue names no step and no provider text, so that a renamed step is the same fault twice.
const CodeRepeatsRefusal Code = "REPEATS_REFUSAL"

// RefusedStep is a step a provider refused with evidence that nothing was done (outcome NOT_APPLIED): the capability and its input in
// canonical form (NewRefusedStep). The engine freezes the list into the first planning call of a revision. It is for the check of code
// (RepeatsRefusal) and is not rendered into the planner's prompt.
type RefusedStep struct {
	Capability string `json:"capability"`
	Input      string `json:"input"` // canonical: fields in a fixed order
}

// NewRefusedStep is the refused step of the capability with the input in canonical form.
func NewRefusedStep(capability string, input json.RawMessage) RefusedStep {
	return RefusedStep{Capability: capability, Input: canonicalInput(input)}
}

// RepeatsRefusal reports the issue of a revision whose added action steps all repeat a refused step. It needs at least one added action
// step whose input is known now: a step with a binding takes part of its input from another step and is not compared.
func RepeatsRefusal(rev Revision, cat Catalog, refused []RefusedStep) []Issue {
	if len(refused) == 0 {
		return nil
	}
	was := make(map[RefusedStep]bool, len(refused))
	for _, r := range refused {
		was[NewRefusedStep(r.Capability, json.RawMessage(r.Input))] = true
	}
	actions := 0
	for _, s := range rev.Proposal.Steps {
		if !slices.Contains(rev.Added, s.Key) {
			continue
		}
		def, ok := cat.Lookup(s.Capability)
		if !ok || def.Kind != KindAction {
			continue
		}
		if len(s.Bindings) > 0 || !was[NewRefusedStep(s.Capability, s.Input)] {
			return nil
		}
		actions++
	}
	if actions == 0 {
		return nil
	}
	return []Issue{{Code: CodeRepeatsRefusal, Path: "steps", Detail: "REFUSED_BEFORE"}}
}

// NextRevisionRefused is NextRevisionStale with the steps that were refused with evidence: a revision whose new action steps only repeat
// one of them goes back to the planner with CodeRepeatsRefusal.
func NextRevisionRefused(answers []json.RawMessage, cat Catalog, w When, old Plan, kept, stale []string, refused []RefusedStep) Decision {
	if len(answers) == 0 {
		return Decision{Kind: DecideStop, Reason: "no answer of the planner to decide on"}
	}
	return decide(answers, reviseJudge(cat, w, old, kept, stale, false, refused))
}

// NextFactRevisionRefused is NextFactRevision with the steps that were refused with evidence. A dropped outcome is judged first, so that
// the stop of a revision that leaves one out is not lost.
func NextFactRevisionRefused(answers []json.RawMessage, cat Catalog, w When, old Plan, kept, stale []string, refused []RefusedStep) Decision {
	if len(answers) == 0 {
		return Decision{Kind: DecideStop, Reason: "no answer of the planner to decide on"}
	}
	d := decide(answers, reviseJudge(cat, w, old, kept, stale, true, refused))
	d.Dropped = RaisedDroppedOutcomes(answers, cat, w, old, kept, stale)
	return d
}
