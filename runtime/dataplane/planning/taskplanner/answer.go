// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/goals"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/inputschema"
)

// FormatV2 is the version of the answer a model gives the planner. It is a different
// contract from semantic-v1, not an extension of it: the model no longer writes criteria,
// produced facts or dependencies. Code derives them from the trusted capability entries.
const FormatV2 = "semantic-v2"

// Statuses of an answer.
const (
	StatusPlan        = "PLAN"
	StatusClarify     = "CLARIFY"
	StatusUnsupported = "UNSUPPORTED"
)

// Bounds. A plan of the first end-to-end slice has at most three independent steps.
const (
	MaxPlanSteps   = 3
	MaxQuestionLen = 300
	MaxQuestions   = 5
	MaxReasonLen   = 300
	maxStatement   = 1024
)

// CodeUnneededClarification marks a question about a field that is optional or unknown:
// the person is not asked for what the capability can do without.
const CodeUnneededClarification Code = "UNNEEDED_CLARIFICATION"

// Answer is what a model returns for a request that is work: a plan, a question about a
// missing value, or the statement that the catalog cannot do it. It is untrusted.
type Answer struct {
	Status      string
	Plan        *PlanAnswer
	Clarify     *Clarification
	Unsupported *Unsupported
	Standing    *StandingAnswer
}

// PlanAnswer is the plan a model proposes: a goal statement and independent steps.
type PlanAnswer struct {
	PlanFormat string `json:"planFormat"`
	Status     string `json:"status"`
	Goal       struct {
		Statement string `json:"statement"`
	} `json:"goal"`
	Steps []AnswerStep `json:"steps"`
	// Alternatives say which steps stand for each other: the first branch is tried and the next
	// only if the one before was refused. An answer without the member has none.
	Alternatives []AnswerAlternative `json:"alternatives,omitempty"`
}

// AnswerAlternative is a set of two or three steps of the answer, by key, in the order they are
// tried. The key names the set: other steps may depend on it, and its branches write their facts
// under it.
type AnswerAlternative struct {
	Key      string   `json:"key"`
	Branches []string `json:"branches"`
}

// AnswerStep is one call of a capability. There is nothing in it that the model could use
// to name a provider, a retry or a result; the only thing it says about other steps is which
// ones must come first.
type AnswerStep struct {
	Key        string          `json:"key"`
	Capability string          `json:"capability"`
	Input      json.RawMessage `json:"input"`
	// DependsOn names the steps whose result this step needs: it runs after them. Most steps
	// need nothing, and an answer without the member says the same as an empty list.
	DependsOn []string `json:"dependsOn,omitempty"`
	// Provenance says where each required value came from. The answer schema makes the model
	// write it; an answer without it is taken as before.
	Provenance map[string]FieldSource `json:"provenance,omitempty"`
	// Bindings say that an input is the output of an earlier step. Code derives them (ExpandAnswer); an answer of the model that has
	// them is refused.
	Bindings map[string]Binding `json:"bindings,omitempty"`
	// Open are the inputs the step still waits for the person to give: code sets them (leaveOpen, and a revision for a step that stays).
	Open []string `json:"-"`
	// Watch makes the step wait for a value of its result to cross a line, reading it again and again (AnswerWatch). Only a watchable
	// capability has it in its schema.
	Watch *AnswerWatch `json:"watch,omitempty"`
}

// Binding is a reference to an output of another step of the plan.
type Binding struct {
	Step   string `json:"step"`
	Output string `json:"output"`
}

// Clarification asks for values the request did not give.
type Clarification struct {
	PlanFormat string    `json:"planFormat"`
	Status     string    `json:"status"`
	Missing    []Missing `json:"missing"`
	Questions  []string  `json:"questions"`
}

// Missing names one required input field that the request left out.
type Missing struct {
	Capability string `json:"capability"`
	Field      string `json:"field"`
	// Reason is INVALID when the request supplied a value outside the capability contract.
	// Empty means the required value was missing, preserving earlier answers.
	Reason string `json:"reason,omitempty"`
}

// Unsupported says that no capability of the catalog can do what was asked.
type Unsupported struct {
	PlanFormat string `json:"planFormat"`
	Status     string `json:"status"`
	Reason     string `json:"reason"`
}

// DecodeAnswer parses a model answer strictly, choosing the shape by its status. A field
// that its shape does not have is an error, so a model cannot pass an instruction in a
// field the runtime ignores.
func DecodeAnswer(raw []byte) (Answer, error) {
	var head struct {
		PlanFormat string `json:"planFormat"`
		Status     string `json:"status"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return Answer{}, fmt.Errorf("%w: %w", ErrMalformed, err)
	}
	if head.PlanFormat != FormatV2 {
		return Answer{}, fmt.Errorf("%w: the format is %q, not %s", ErrMalformed, head.PlanFormat, FormatV2)
	}
	switch head.Status {
	case StatusPlan:
		var p PlanAnswer
		if err := strict(raw, &p); err != nil {
			return Answer{}, err
		}
		return Answer{Status: StatusPlan, Plan: &p}, nil
	case StatusClarify:
		var c Clarification
		if err := strict(raw, &c); err != nil {
			return Answer{}, err
		}
		return Answer{Status: StatusClarify, Clarify: &c}, nil
	case StatusUnsupported:
		var u Unsupported
		if err := strict(raw, &u); err != nil {
			return Answer{}, err
		}
		return Answer{Status: StatusUnsupported, Unsupported: &u}, nil
	case StatusStanding:
		var st StandingAnswer
		if err := strict(raw, &st); err != nil {
			return Answer{}, err
		}
		return Answer{Status: StatusStanding, Standing: &st}, nil
	}
	return Answer{}, fmt.Errorf("%w: the status is %q", ErrMalformed, head.Status)
}

func strict(raw []byte, into any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return fmt.Errorf("%w: %w", ErrMalformed, err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return fmt.Errorf("%w: data after the answer", ErrMalformed)
	}
	return nil
}

// DerivePlan checks a plan against the catalog and turns it into a proposal in the form the
// rest of the planner works with. What the model did not write is derived here from the
// trusted entries: every output of a step's capability becomes a fact named
// "<step>.<output>", and the capability's outcome becomes one criterion of the Goal, so
// every criterion reads a fact that a step produces. All issues are reported at once.
func DerivePlan(p PlanAnswer, cat Catalog) (Proposal, error) {
	return derivePlan(p, cat, MaxPlanSteps)
}

// withoutSelfWait drops the dependency of the only step of a plan on itself: nothing is meant by it. With more steps another one may be
// meant, so that goes back to the model. It runs before code adds the steps the contracts require.
func withoutSelfWait(p PlanAnswer) PlanAnswer {
	if len(p.Steps) != 1 || !slices.Contains(p.Steps[0].DependsOn, p.Steps[0].Key) {
		return p
	}
	key := p.Steps[0].Key
	p.Steps = slices.Clone(p.Steps)
	p.Steps[0].DependsOn = slices.DeleteFunc(slices.Clone(p.Steps[0].DependsOn), func(d string) bool { return d == key })
	return p
}

// derivePlan is DerivePlan with a limit on the number of steps of its own: a revision holds the
// steps that took effect and the new ones.
func derivePlan(p PlanAnswer, cat Catalog, maxSteps int) (Proposal, error) {
	return derivePlanWithout(p, cat, maxSteps, nil)
}

// derivePlanWithout derives a plan whose goal does not read what the steps of skip promise: they are in
// the plan as what was done, and what they promised is no longer true. A set of alternatives is read by
// its first branch, so a stale first branch takes the criterion of the set with it.
func derivePlanWithout(p PlanAnswer, cat Catalog, maxSteps int, skip map[string]bool) (Proposal, error) {
	var issues []Issue
	add := func(c Code, path, detail string) { issues = append(issues, Issue{Code: c, Path: path, Detail: detail}) }

	if p.Goal.Statement == "" || utf8.RuneCountInString(p.Goal.Statement) > maxStatement {
		add(CodeStatement, "goal.statement", "")
	}
	switch n := len(p.Steps); {
	case n == 0:
		add(CodeNoSteps, "steps", "")
	case n > maxSteps:
		add(CodeTooManySteps, "steps", "")
	}
	out := Proposal{PlanFormat: Format, Intent: "GOAL"}
	out.Goal.Statement = p.Goal.Statement
	for _, a := range p.Alternatives {
		out.Alternatives = append(out.Alternatives, ProposedAlternative{Key: a.Key, Branches: append([]string{}, a.Branches...)})
	}
	member := membersOf(out.Alternatives)
	setKeys := map[string]bool{}
	for _, a := range out.Alternatives {
		setKeys[a.Key] = true
	}
	defs := map[string]CapabilityDef{}
	seen := map[string]bool{}
	for i, s := range p.Steps {
		path := fmt.Sprintf("steps[%d]", i)
		switch {
		case !stepKeyPattern.MatchString(s.Key):
			add(CodeStepKey, path+".key", "")
		case seen[s.Key]:
			add(CodeDuplicateStep, path+".key", "")
		}
		seen[s.Key] = true
		def, ok := cat.Lookup(s.Capability)
		if !ok {
			add(CodeUnknownCap, path+".capability", "")
			continue
		}
		defs[s.Key] = def
		in := s.Input
		if len(in) == 0 {
			in = json.RawMessage(`{}`)
		}
		for _, is := range inputschema.Validate(def.InputSchema, in) {
			if _, bound := s.Bindings[strings.TrimPrefix(is.Path, "/")]; bound && is.Code == inputschema.Required {
				continue // the value comes from the output of another step
			}
			if is.Code == inputschema.Required && slices.Contains(s.Open, strings.TrimPrefix(is.Path, "/")) {
				continue // the person gives it later
			}
			add(CodeInput, path+".input"+is.Path, is.Code)
		}
		for field, b := range s.Bindings {
			if detail := bindingFault(field, b, def, p.Steps, cat); detail != "" {
				add(CodeInput, path+".bindings/"+field, detail)
			}
		}
		deps := append([]string{}, s.DependsOn...)
		sort.Strings(deps)
		step := ProposedStep{
			Key: s.Key, Capability: s.Capability, Input: in, DependsOn: deps, Produces: map[string]string{}, Bindings: s.Bindings, Open: s.Open,
			Watch: proposedWatch(s.Watch, def),
		}
		// The facts of a step carry its name; the facts of a branch carry the name of its set,
		// so that whichever branch ran, the Goal finds what it reads.
		owner := s.Key
		if set, ok := member[s.Key]; ok {
			owner = set
		}
		for _, field := range def.Outputs {
			step.Produces[owner+"."+field] = field
		}
		out.Steps = append(out.Steps, step)
	}
	for i, s := range p.Steps {
		seenDep := map[string]bool{}
		for j, d := range s.DependsOn {
			path := fmt.Sprintf("steps[%d].dependsOn[%d]", i, j)
			switch {
			case seenDep[d]:
				add(CodeDuplicateDep, path, "")
			case d == s.Key:
				add(CodeSelfDep, path, "a step does not depend on itself: leave it out")
			case !seen[d] && !setKeys[d]:
				add(CodeUnknownDep, path, "no step has this key: plan the step, or leave it out when nothing has to be done before")
			}
			seenDep[d] = true
		}
	}
	if len(issues) == 0 {
		// Without other issues the steps of the proposal are those of the answer, in order.
		for _, is := range alternativeIssues(out) {
			add(is.Code, is.Path, is.Detail)
		}
		satisfied := map[string]bool{}
		if len(issues) == 0 {
			for i, a := range out.Alternatives {
				switch {
				case sameOutcome(a, defs):
				case sharePurpose(a, defs):
					satisfied[a.Key] = true
				default:
					add(CodeAltOutcome, fmt.Sprintf("alternatives[%d]", i), "")
				}
			}
			for i := range out.Steps {
				if set := member[out.Steps[i].Key]; satisfied[set] {
					out.Steps[i].Satisfies = set
					o := *defs[out.Steps[i].Key].Outcome
					out.Steps[i].SatisfiedWhen = &o
				}
			}
		}
		if len(issues) == 0 {
			if c := firstCycle(out.Steps, out.Alternatives); c >= 0 {
				add(CodeCycle, fmt.Sprintf("steps[%d]", c), "")
			}
		}
	}
	if len(issues) > 0 {
		sort.SliceStable(issues, func(i, j int) bool { return issues[i].Path < issues[j].Path })
		return Proposal{}, &ValidationError{Issues: issues}
	}
	// One criterion for every step and every set that promises a result, read from the fact it
	// writes. A set promises what its first branch does: sameOutcome has shown that all do. The
	// criteria are listed by key, so that the order in which the model wrote independent steps
	// does not change the plan or its digest.
	for _, s := range out.Steps {
		if skip[s.Key] {
			continue
		}
		owner := s.Key
		if set, ok := member[s.Key]; ok {
			if out.Alternatives[indexOfSet(out.Alternatives, set)].Branches[0] != s.Key {
				continue
			}
			owner = set
			if s.Satisfies != "" {
				out.Goal.SuccessCriteria = append(out.Goal.SuccessCriteria, goals.Criterion{Key: owner, Fact: owner + ".satisfied", Op: goals.OpExists})
				continue
			}
		}
		if def := defs[s.Key]; def.Outcome != nil {
			out.Goal.SuccessCriteria = append(out.Goal.SuccessCriteria, goals.Criterion{
				Key: owner, Fact: owner + "." + def.Outcome.Field, Op: def.Outcome.Op, Value: def.Outcome.Value,
			})
		}
	}
	sort.Slice(out.Goal.SuccessCriteria, func(i, j int) bool { return out.Goal.SuccessCriteria[i].Key < out.Goal.SuccessCriteria[j].Key })
	return out, nil
}

func indexOfSet(alts []ProposedAlternative, key string) int {
	for i, a := range alts {
		if a.Key == key {
			return i
		}
	}
	return -1
}

// sharePurpose says whether the branches of a set serve a purpose in common, by the words of the
// owner of the catalog, and every branch can say that it was satisfied: each has an outcome. It is
// what lets a taxi and the way on foot stand for each other although they return different things.
func sharePurpose(a ProposedAlternative, defs map[string]CapabilityDef) bool {
	var common []string
	for i, b := range a.Branches {
		d := defs[b]
		if d.Outcome == nil {
			return false
		}
		if i == 0 {
			common = slices.Clone(d.Serves)
			continue
		}
		common = slices.DeleteFunc(common, func(p string) bool { return !slices.Contains(d.Serves, p) })
	}
	return len(common) > 0
}

// sameOutcome says whether every branch of a set promises the same result: the same field with
// the same comparison and value, or none of them a result at all. Branches that promise
// different things cannot stand for each other, because the Goal reads one criterion for the set.
func sameOutcome(a ProposedAlternative, defs map[string]CapabilityDef) bool {
	var first *Outcome
	for i, b := range a.Branches {
		o := defs[b].Outcome
		if i == 0 {
			first = o
			continue
		}
		switch {
		case first == nil && o == nil:
		case first == nil || o == nil:
			return false
		case first.Field != o.Field || first.Op != o.Op || !bytes.Equal(compact(first.Value), compact(o.Value)):
			return false
		}
	}
	return true
}

// CheckClarification accepts a clarification only for what code can see is required: every
// missing field must be a required input field of a capability in the catalog, and there
// must be one to a few short questions.
func CheckClarification(c Clarification, cat Catalog) error {
	var issues []Issue
	add := func(code Code, path, detail string) {
		issues = append(issues, Issue{Code: code, Path: path, Detail: detail})
	}
	if len(c.Missing) == 0 {
		add(CodeUnneededClarification, "missing", "NOTHING_MISSING")
	}
	for i, m := range c.Missing {
		path := fmt.Sprintf("missing[%d]", i)
		def, ok := cat.Lookup(m.Capability)
		switch {
		case !ok:
			add(CodeUnknownCap, path+".capability", "")
		case !isRequired(def.InputSchema, m.Field):
			add(CodeUnneededClarification, path+".field", "NOT_REQUIRED")
		case def.Handoff != nil:
			// The person can know it only after the steps before it: it is planned, and asked for when it is reached.
			add(CodeUnneededClarification, path+".field", "HANDOFF")
		case m.Reason != "" && m.Reason != AskMissing && m.Reason != AskInvalid:
			add(CodeUnneededClarification, path+".reason", "UNKNOWN_REASON")
		}
	}
	if n := len(c.Questions); n == 0 || n > MaxQuestions {
		add(CodeUnneededClarification, "questions", "COUNT")
	}
	for i, q := range c.Questions {
		if strings.TrimSpace(q) == "" || utf8.RuneCountInString(q) > MaxQuestionLen {
			add(CodeUnneededClarification, fmt.Sprintf("questions[%d]", i), "LENGTH")
		}
	}
	if len(issues) == 0 {
		return nil
	}
	return &ValidationError{Issues: issues}
}

func isRequired(schema map[string]any, field string) bool {
	req, _ := schema["required"].([]any)
	return slices.ContainsFunc(req, func(v any) bool { s, _ := v.(string); return s == field })
}

// CheckUnsupported accepts a reason of bounded length.
func CheckUnsupported(u Unsupported) error {
	if strings.TrimSpace(u.Reason) == "" || utf8.RuneCountInString(u.Reason) > MaxReasonLen {
		return &ValidationError{Issues: []Issue{{Code: CodeFormat, Path: "reason", Detail: "LENGTH"}}}
	}
	return nil
}

// DuplicateEffects lists the steps of a model's answer that make the same booking as an earlier step of the same answer: the same
// capability with the same input. It is one request made twice, never what a person asked for (measured with a real model: a request with a
// calendar date came back with a step for the table and a second step "for the date", and both were sent). A read of the world may be asked
// twice. It looks at the answer only: a plan that is revised may book again what an earlier plan did and a changed fact has made stale.
func DuplicateEffects(p PlanAnswer, cat Catalog) []Issue {
	var issues []Issue
	first := map[string]string{} // the key of the step that makes it first
	// The branches of a set of alternatives stand for each other: the second runs only if the first was refused, so two equal branches (a taxi
	// from either of two companies) are no double booking.
	setOf := map[string]string{}
	for _, a := range p.Alternatives {
		for _, b := range a.Branches {
			setOf[b] = a.Key
		}
	}
	for i, s := range p.Steps {
		def, ok := cat.Lookup(s.Capability)
		if !ok || def.Kind != KindAction {
			continue
		}
		key := s.Capability + "|" + canonicalInput(s.Input) // a capability id has no bar
		if of, dup := first[key]; dup {
			if set := setOf[s.Key]; set != "" && set == setOf[of] {
				continue
			}
			issues = append(issues, Issue{Code: CodeDuplicateEffect, Path: fmt.Sprintf("steps[%d]", i), Detail: "SAME AS " + of})
			continue
		}
		first[key] = s.Key
	}
	return issues
}

// canonicalInput is the input with its fields in a fixed order, so that two inputs that say the same compare equal.
func canonicalInput(in json.RawMessage) string {
	var v any
	if json.Unmarshal(in, &v) != nil {
		return string(in)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return string(in)
	}
	return string(b)
}
