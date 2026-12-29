// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/inputschema"
)

// MaxPlanningCalls is how many times one run may ask the model for a plan: the first call and
// two repairs. Attempts of the transport layer to send one call are counted apart.
const MaxPlanningCalls = 3

// DecisionKind says what the engine does next with the answers it has.
type DecisionKind int

// The kinds of decision.
const (
	DecideStop        DecisionKind = iota // pause the run: the model cannot be repaired or asked again
	DecideAsk                             // ask the model again, with the feedback
	DecidePlan                            // admit the derived proposal
	DecideLegacy                          // a semantic-v1 proposal: validate and admit it as before
	DecideClarify                         // tell the person which values are missing
	DecideUnsupported                     // tell the person that the catalog cannot do this
	DecideStanding                        // set up the standing schedule of Standing: the work is kept, a round at a time
)

// Decision is the outcome of looking at the answers so far.
type Decision struct {
	Kind     DecisionKind
	Proposal Proposal // DecidePlan and DecideLegacy
	// Standing is the checked schedule of DecideStanding.
	Standing *Standing
	// Revision is the plan of a revision, for DecidePlan of NextRevisionFor.
	Revision Revision
	Feedback []Issue // DecideAsk: codes and paths of the last answer, nothing else
	// Questions for DecideClarify; Reason for DecideUnsupported (the model's) and DecideStop (ours).
	Questions []string
	Reason    string
	// Asks for DecideClarify: what the person is to be asked, as data, in the order of the
	// fields. When the model wrote the question itself, Questions carries its words too; when
	// the labels of a plan made it a question (FromSlots), only Asks does and the words are
	// written later, in the person's language.
	Asks      []Ask
	FromSlots bool
	// Undated is set beside a question for days that the model left out of an otherwise good plan (take.go): the same plan with a
	// placeholder for each of them, and all that it asks for.
	Undated *Decision
	// Dropped lists, for NextFactRevision, every DROPPED_OUTCOME issue that one of the answers so far raised, whatever the decision is:
	// a revision that ends without a plan after an outcome was left out stops the run (the engine), it does not leave it going.
	Dropped []Issue
	// ModelOrder names, for a decision that carries a plan, the sets of alternatives whose branches stay in the order the model wrote them,
	// because the words of the request did not decide it (orderBranches): a quote is missing or not in the request, the quotes hold one
	// another, another quoted field of the answer quotes a branch's words, two or more branch quotes repeat in the request, or the
	// revision follows a fact change, whose words are code's and not the person's. It is for the reports and is not part of the plan:
	// the plan, its digest and its keys are the same whether the order was decided or kept.
	ModelOrder []string
	// chained are the CHAINED_ALTERNATIVE issues of a plan that is otherwise fine (ChainedAlternatives). decide gives them back once in a
	// planning while a call is left, and otherwise takes the plan; a decision that leaves decide never has them.
	chained []Issue
}

// NextPlanning decides from the answers of the planning calls so far, oldest first. It is a
// pure function of them: the feedback is computed, never stored, so a restart that recomputes
// the decision from the recorded answers arrives at the same call.
//
// A fault of the model goes back as codes and paths while there are calls left and the model
// has not made the same fault twice; it never sees a technical error or its own earlier text.
// An answer that is no answer at all (cut off, wrong format) is not repaired: feedback does
// not fix a prompt that did not fit.
func NextPlanning(answers []json.RawMessage, cat Catalog) Decision {
	return NextPlanningFor(answers, cat, When{})
}

// NextPlanningFor is NextPlanning with the context of the request, so that a date that is not
// the day the person named is a fault like any other. Without the context nothing is checked.
func NextPlanningFor(answers []json.RawMessage, cat Catalog, w When) Decision {
	if len(answers) == 0 {
		return Decision{Kind: DecideStop, Reason: "no answer of the planner to decide on"}
	}
	last := answers[len(answers)-1]

	var head struct {
		PlanFormat string `json:"planFormat"`
	}
	if err := json.Unmarshal(last, &head); err == nil && head.PlanFormat == Format {
		p, err := Decode(last)
		if err != nil {
			return Decision{Kind: DecideStop, Reason: "the answer is not a proposal: " + err.Error()}
		}
		// A step that ends a thing keeps nothing that the model wrote for it (ending.go).
		return Decision{Kind: DecideLegacy, Proposal: proposalWithoutNamedThing(p, cat)}
	}
	return decide(answers, func(raw json.RawMessage, retried bool) ([]Issue, Decision, error) { return judge(raw, cat, w, retried) })
}

// decide is the decision of the planning calls so far, whatever the plan is for: look at the last
// answer; if it has faults, ask again with them while there are calls left and the model has not made
// the same fault twice.
func decide(answers []json.RawMessage, judgeOne func(raw json.RawMessage, retried bool) ([]Issue, Decision, error)) Decision {
	last := answers[len(answers)-1]
	issues, decision, err := judgeOne(last, len(answers) > 1)
	if err != nil {
		return Decision{Kind: DecideStop, Reason: "the answer of the planner cannot be used: " + err.Error()}
	}
	if len(issues) == 0 {
		// A chain that looks like a choice goes back once, and only while a call is left: a person who wants two bookings one after the
		// other gets them when the model writes the chain again, and the run is never stopped for it.
		if len(decision.chained) > 0 && len(answers) < MaxPlanningCalls && !chainRaised(answers[:len(answers)-1], judgeOne) {
			return Decision{Kind: DecideAsk, Feedback: decision.chained}
		}
		decision.chained = nil
		return decision
	}
	if len(answers) >= MaxPlanningCalls {
		return Decision{Kind: DecideStop, Reason: fmt.Sprintf("the planner did not produce a usable plan in %d calls", MaxPlanningCalls)}
	}
	if len(answers) > 1 {
		if prev, _, err := judgeOne(answers[len(answers)-2], len(answers) > 2); err == nil && sameIssues(prev, issues) {
			return Decision{Kind: DecideStop, Reason: "the planner made the same fault twice"}
		}
	}
	return Decision{Kind: DecideAsk, Feedback: issues}
}

// chainRaised says whether one of the earlier answers of a planning had a chain given back: an earlier answer without other faults was
// not taken only because its chain went back.
func chainRaised(earlier []json.RawMessage, judgeOne func(raw json.RawMessage, retried bool) ([]Issue, Decision, error)) bool {
	for i, raw := range earlier {
		if issues, d, err := judgeOne(raw, i > 0); err == nil && len(issues) == 0 && len(d.chained) > 0 {
			return true
		}
	}
	return false
}

// NextRevisionFor is NextPlanningFor for a plan that is revised in the middle of a run: the answer is
// for the rest of the work, and is merged with what took effect (Revise). Dates are checked for the new
// steps only, against the words of the change; what was done was checked when it was planned.
func NextRevisionFor(answers []json.RawMessage, cat Catalog, w When, old Plan, kept []string) Decision {
	return NextRevisionStale(answers, cat, w, old, kept, nil)
}

// NextRevisionStale is NextRevisionFor for a change of facts: the steps of stale took effect on a fact
// that changed, and the goal of the revised plan does not read what they promised (ReviseStale).
func NextRevisionStale(answers []json.RawMessage, cat Catalog, w When, old Plan, kept, stale []string) Decision {
	if len(answers) == 0 {
		return Decision{Kind: DecideStop, Reason: "no answer of the planner to decide on"}
	}
	return decide(answers, reviseJudge(cat, w, old, kept, stale, false, nil))
}

// reviseJudge judges one answer of a revision. With demand, the revision must keep every outcome the goal still promises
// (DroppedOutcomes): only a revision caused by a changed fact sets it, never one the person asked for. A revision whose new action steps
// only repeat one of refused is a fault (RepeatsRefusal), judged after the outcomes so that a dropped outcome is not hidden by it.
func reviseJudge(cat Catalog, w When, old Plan, kept, stale []string, demand bool, refused []RefusedStep) func(raw json.RawMessage, retried bool) ([]Issue, Decision, error) {
	return func(raw json.RawMessage, retried bool) ([]Issue, Decision, error) {
		a, err := DecodeAnswer(raw)
		if err != nil {
			return nil, Decision{}, err
		}
		if a.Status == StatusStanding {
			// A change of work that runs is no request for a schedule: a schedule is set up by a request of its own.
			return []Issue{{Code: CodeStanding, Path: "status", Detail: "NOT_IN_REVISION"}}, Decision{}, nil
		}
		if a.Status != StatusPlan {
			return judge(raw, cat, w, retried)
		}
		// A step planned again quotes the original request, and the request of a revision is only the words of the change.
		said := strings.TrimSpace(w.Earlier + " " + w.Request)
		leaveOpen(a.Plan, cat, strings.TrimSpace(old.Goal.Statement+" "+said))
		keepQuoted(a.Plan, cat, said)
		// The day a label names is worked out by code, not counted by the model.
		ApplyDays(w, a.Plan, cat)
		// The branches of a set are tried in the order the person named them, when their words decide it (order.go). A fact change's
		// request is written by code from the change (the engine's factPayload.Words), not said by the person, so it does not decide
		// the order: demand is set only for such a revision. Every other check keeps w.Request.
		request := w.Request
		if demand {
			request = ""
		}
		var modelOrder []string
		*a.Plan, modelOrder = orderBranches(*a.Plan, request)
		*a.Plan = withoutSelfWait(*a.Plan)
		written := a.Plan.Steps // as the model wrote them, for the paths of CHAINED_ALTERNATIVE
		// A step that ends a thing keeps nothing that the model wrote for it (ending.go).
		withoutNamedThing(a.Plan, cat)
		if issues := DuplicateEffects(*a.Plan, cat); len(issues) > 0 {
			return issues, Decision{}, nil
		}
		// The steps the contracts require before the ones the model wrote, and the bindings, are derived by code.
		expanded, err := ExpandAnswer(*a.Plan, cat)
		if err != nil {
			if reason, gap := capabilityGap(err); gap {
				return nil, Decision{Kind: DecideUnsupported, Reason: reason}, nil
			}
			if ve, ok := errors.AsType[*ValidationError](err); ok {
				return ve.Issues, Decision{}, nil
			}
			return nil, Decision{}, err
		}
		*a.Plan = expanded
		rev, err := ReviseStale(old, kept, stale, *a.Plan, cat)
		if err != nil {
			var ve *ValidationError
			if !errors.As(err, &ve) {
				return nil, Decision{}, err
			}
			if onlyInputValueIssues(ve.Issues) {
				if asks := planInvalidAsks(*a.Plan, cat); len(asks) > 0 {
					return nil, Decision{Kind: DecideClarify, Asks: asks, FromSlots: true}, nil
				}
			}
			if retried && onlyMissingDays(ve.Issues, *a.Plan, cat) {
				if asks := missingDayAsks(*a.Plan, cat); len(asks) > 0 {
					return nil, Decision{Kind: DecideClarify, Asks: asks, FromSlots: true}, nil
				}
			}
			return ve.Issues, Decision{}, nil
		}
		if issues := ApplyWatches(w, PlanAnswer{Steps: written}, &rev.Proposal, cat); len(issues) > 0 {
			return issues, Decision{}, nil
		}
		if demand {
			if issues := DroppedOutcomes(old, rev, stale, cat); len(issues) > 0 {
				return issues, Decision{}, nil
			}
		}
		// A chain of new steps that looks like a choice is feedback for decide, never a fault of its own (it does not reach RaisedDroppedOutcomes).
		chained := ChainedAlternatives(written, rev.Proposal, cat, rev.Added)
		if issues := RepeatsRefusal(rev, cat, refused); len(issues) > 0 {
			return issues, Decision{}, nil
		}
		fresh := rev.Proposal
		fresh.Steps = nil
		for _, s := range rev.Proposal.Steps {
			if slices.Contains(rev.Added, s.Key) {
				fresh.Steps = append(fresh.Steps, s)
			}
		}
		if issues := CheckDates(w, fresh, cat); len(issues) > 0 {
			return issues, Decision{}, nil
		}
		if asks := planAsks(*a.Plan, cat, strings.TrimSpace(old.Goal.Statement+" "+said)); len(asks) > 0 {
			return nil, Decision{Kind: DecideClarify, Asks: asks, FromSlots: true, chained: chained}, nil
		}
		return nil, Decision{Kind: DecidePlan, Proposal: rev.Proposal, Revision: rev, ModelOrder: modelOrder, chained: chained}, nil
	}
}

// judge decodes one answer and checks it. It returns the issues to give back, or the
// decision when there are none; an error means the answer is no answer.
func judge(raw json.RawMessage, cat Catalog, w When, retried bool) ([]Issue, Decision, error) {
	a, err := DecodeAnswer(raw)
	if err != nil {
		return nil, Decision{}, err
	}
	var check error
	var ok Decision
	switch a.Status {
	case StatusPlan:
		leaveOpen(a.Plan, cat, w.Request)
		keepQuoted(a.Plan, cat, w.Request)
		// The day a label names is worked out by code, not counted by the model.
		ApplyDays(w, a.Plan, cat)
		// The branches of a set are tried in the order the person named them, when their words decide it (order.go).
		var modelOrder []string
		*a.Plan, modelOrder = orderBranches(*a.Plan, w.Request)
		*a.Plan = withoutSelfWait(*a.Plan)
		written := a.Plan.Steps // as the model wrote them, for the paths of CHAINED_ALTERNATIVE
		// A step that ends a thing keeps nothing that the model wrote for it (ending.go).
		withoutNamedThing(a.Plan, cat)
		if issues := DuplicateEffects(*a.Plan, cat); len(issues) > 0 {
			return issues, Decision{}, nil
		}
		// The steps the contracts require before the ones the model wrote, and the bindings, are derived by code.
		expanded, err := ExpandAnswer(*a.Plan, cat)
		if err != nil {
			if reason, gap := capabilityGap(err); gap {
				return nil, Decision{Kind: DecideUnsupported, Reason: reason}, nil
			}
			if ve, ok := errors.AsType[*ValidationError](err); ok {
				return ve.Issues, Decision{}, nil
			}
			return nil, Decision{}, err
		}
		*a.Plan = expanded
		var p Proposal
		p, check = DerivePlan(*a.Plan, cat)
		ok = Decision{Kind: DecidePlan, Proposal: p, ModelOrder: modelOrder}
		if check != nil {
			var ve *ValidationError
			if errors.As(check, &ve) && onlyInputValueIssues(ve.Issues) {
				if asks := planInvalidAsks(*a.Plan, cat); len(asks) > 0 {
					return nil, Decision{Kind: DecideClarify, Asks: asks, FromSlots: true}, nil
				}
			}
			if errors.As(check, &ve) && retried && onlyMissingDays(ve.Issues, *a.Plan, cat) {
				if asks := missingDayAsks(*a.Plan, cat); len(asks) > 0 {
					return nil, Decision{Kind: DecideClarify, Asks: asks, FromSlots: true, Undated: undated(*a.Plan, asks, cat, w)}, nil
				}
			}
		} else {
			if issues := ApplyWatches(w, PlanAnswer{Steps: written}, &p, cat); len(issues) > 0 {
				return issues, Decision{}, nil
			}
			ok.Proposal = p
			ok.chained = ChainedAlternatives(written, p, cat, nil)
			if issues := CheckDates(w, p, cat); len(issues) > 0 {
				return issues, Decision{}, nil
			}
			if asks := planAsks(*a.Plan, cat, w.Request); len(asks) > 0 {
				// The plan is kept: an engine that adopts a plan with open slots needs it, and one that asks first does not look at it.
				ok = Decision{Kind: DecideClarify, Proposal: p, Asks: asks, FromSlots: true, ModelOrder: modelOrder, chained: ok.chained}
			}
		}
	case StatusClarify:
		check = CheckClarification(*a.Clarify, cat)
		ok = Decision{Kind: DecideClarify, Questions: slices.Clone(a.Clarify.Questions), Asks: clarifyAsks(*a.Clarify)}
	case StatusUnsupported:
		check = CheckUnsupported(*a.Unsupported)
		ok = Decision{Kind: DecideUnsupported, Reason: a.Unsupported.Reason}
	case StatusStanding:
		if ask, missing := missingTime(a.Standing.Standing, w); missing {
			return nil, Decision{Kind: DecideClarify, Asks: []Ask{ask}}, nil
		}
		s, issues := CheckStanding(a.Standing.Standing, w)
		if len(issues) > 0 {
			return issues, Decision{}, nil
		}
		return nil, Decision{Kind: DecideStanding, Standing: &s}, nil
	}
	if check == nil {
		return nil, ok, nil
	}
	var ve *ValidationError
	if !errors.As(check, &ve) {
		return nil, Decision{}, check
	}
	return ve.Issues, Decision{}, nil
}

func onlyInputValueIssues(issues []Issue) bool {
	if len(issues) == 0 {
		return false
	}
	for _, issue := range issues {
		if issue.Code != CodeInput {
			return false
		}
		switch issue.Detail {
		case inputschema.Type, inputschema.Enum, inputschema.Range, inputschema.Length, inputschema.Format:
		default:
			return false
		}
	}
	return true
}

// planInvalidAsks catches values that violate the trusted capability contract before plan
// derivation can return them to the model for repair. The person owns the value; the model may
// not silently replace it with a nearby value that happens to pass validation.
func planInvalidAsks(p PlanAnswer, cat Catalog) []Ask {
	var out []Ask
	for _, s := range p.Steps {
		def, ok := cat.Lookup(s.Capability)
		if !ok {
			continue
		}
		in := s.Input
		if len(in) == 0 {
			in = json.RawMessage(`{}`)
		}
		var invalid []Slot
		for _, slot := range withoutBound(ClassifySlots(def, in, s.Provenance), s.Bindings) {
			source, labelled := s.Provenance[slot.Field]
			if slot.Status == SlotInvalid && labelled && source.Source == SourceUser {
				invalid = append(invalid, slot)
			}
		}
		out = append(out, Asks(s.Capability, invalid, in)...)
	}
	if len(out) > MaxQuestions {
		out = out[:MaxQuestions]
	}
	return out
}

func sameIssues(a, b []Issue) bool {
	return slices.EqualFunc(a, b, func(x, y Issue) bool { return x == y })
}

// planAsks lists what the labels of a plan say has to be asked, over all its steps. The plan has
// been derived and checked, so every capability is in the catalog.
func planAsks(p PlanAnswer, cat Catalog, request string) []Ask {
	var out []Ask
	shared := newQuoteLedger(request)
	for _, s := range p.Steps {
		def, ok := cat.Lookup(s.Capability)
		if !ok || def.Handoff != nil { // what a handoff waits for is asked when it is reached
			continue
		}
		in := s.Input
		if len(in) == 0 {
			in = json.RawMessage(`{}`)
		}
		var fields map[string]json.RawMessage
		_ = json.Unmarshal(in, &fields)
		slots := withoutBound(shared.check(s.Key, s.Capability, s.Provenance, ClassifySlotsFor(def, in, s.Provenance, request), fields, dayFields(def)), s.Bindings)
		out = append(out, forStep(s.Key, Asks(s.Capability, slots, in))...)
	}
	return out
}

// forStep says which step of the plan waits for each ask, so that two steps of one capability are told apart.
func forStep(key string, asks []Ask) []Ask {
	for i := range asks {
		asks[i].Step = key
	}
	return asks
}

// clarifyAsks lists the missing values the model named in its own question in the same form.
func clarifyAsks(c Clarification) []Ask {
	out := make([]Ask, 0, len(c.Missing))
	for _, m := range c.Missing {
		reason := m.Reason
		if reason == "" {
			reason = AskMissing
		}
		out = append(out, Ask{Capability: m.Capability, Field: m.Field, Reason: reason})
	}
	return out
}

// A day the model left out goes back to it once, as every other fault does (the code does not put a day in from a word list, see
// DESIGN-LANGUAGE-FREE-DAYS.md). When the model leaves it out again, the person is asked for it: onlyMissingDays says that the faults of the
// plan are nothing else than required fields of a day, and missingDayAsks makes the asks.
func onlyMissingDays(issues []Issue, p PlanAnswer, cat Catalog) bool {
	if len(issues) == 0 {
		return false
	}
	for _, is := range issues {
		var step int
		var field string
		if is.Code != CodeInput || is.Detail != inputschema.Required {
			return false
		}
		if n, _ := fmt.Sscanf(strings.Replace(is.Path, "/", " ", 1), "steps[%d].input %s", &step, &field); n != 2 || step < 0 || step >= len(p.Steps) {
			return false
		}
		def, ok := cat.Lookup(p.Steps[step].Capability)
		if !ok || !dayFields(def)[field] {
			return false
		}
	}
	return true
}

func missingDayAsks(p PlanAnswer, cat Catalog) []Ask {
	var out []Ask
	for _, s := range p.Steps {
		def, ok := cat.Lookup(s.Capability)
		if !ok {
			continue
		}
		in := s.Input
		if len(in) == 0 {
			in = json.RawMessage(`{}`)
		}
		days := dayFields(def)
		var missing []Slot
		for _, slot := range withoutBound(ClassifySlots(def, in, s.Provenance), s.Bindings) {
			if slot.Status == SlotMissing && days[slot.Field] {
				missing = append(missing, slot)
			}
		}
		out = append(out, forStep(s.Key, Asks(s.Capability, missing, in))...)
	}
	if len(out) > MaxQuestions {
		out = out[:MaxQuestions]
	}
	return out
}

// withoutBound leaves out the slots of inputs that come from the output of another step: nobody has to give them.
func withoutBound(slots []Slot, bindings map[string]Binding) []Slot {
	if len(bindings) == 0 {
		return slots
	}
	out := make([]Slot, 0, len(slots))
	for _, s := range slots {
		if _, bound := bindings[s.Field]; !bound {
			out = append(out, s)
		}
	}
	return out
}
