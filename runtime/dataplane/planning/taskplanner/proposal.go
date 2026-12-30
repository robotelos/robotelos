// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"sort"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/goals"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/inputschema"
)

// Format is the version of the proposal a model returns.
const Format = "semantic-v1"

// Limits bound what a model can make the runtime do. A proposal over a limit is
// refused, not truncated.
const (
	MaxSteps    = 16
	MaxCriteria = 32
	MaxInput    = 16 << 10 // bytes of JSON input per step
)

// Proposal is what the model returns for a request that is work. It is untrusted
// input: Validate checks it, the caller admits it, Compile turns it into a Plan.
//
// This is the subset of the planned semantic-v1 that the first scenario needs: a
// goal with criteria, and steps that call capabilities. Alternatives, task
// hierarchy and desired outcomes are added when a scenario needs them.
type Proposal struct {
	PlanFormat string `json:"planFormat"`
	Intent     string `json:"intent"` // GOAL for now
	Goal       struct {
		Statement       string            `json:"statement"`
		SuccessCriteria []goals.Criterion `json:"successCriteria"`
	} `json:"goal"`
	Steps []ProposedStep `json:"steps"`
	// Alternatives are sets of steps that stand for each other: the first branch is tried, and
	// the next one only if the one before was refused. A step is in at most one set.
	Alternatives []ProposedAlternative `json:"alternatives,omitempty"`
}

// ProposedAlternative is one set: Key names it (it can be depended on and it names the facts
// its branches write), Branches are the keys of its steps in the order they are tried.
type ProposedAlternative struct {
	Key      string   `json:"key"`
	Branches []string `json:"branches"`
}

// Bounds of the alternatives. With at most MaxPlanSteps steps a plan holds one set of three
// branches, or two sets of two only in a plan of four, so these are limits of the schema and not
// of what a plan can hold today.
const (
	MaxAlternativeSets = 2
	MinBranches        = 2
	MaxBranches        = 3
)

// ProposedStep is one call of a capability.
type ProposedStep struct {
	Key        string            `json:"key"`
	Capability string            `json:"capability"`
	Input      json.RawMessage   `json:"input"`
	DependsOn  []string          `json:"dependsOn"`
	Produces   map[string]string `json:"produces"` // fact name -> field of the capability's result
	// Bindings say that an input is the output of another step; code derives them (ExpandAnswer).
	Bindings map[string]Binding `json:"bindings,omitempty"`
	// Open are the inputs the step waits for the person to give (Step.Open); code sets them.
	Open []string `json:"-"`
	// Satisfies and SatisfiedWhen are set for a branch of a set whose branches do not promise the same
	// result: see Step.
	Satisfies     string   `json:"satisfies,omitempty"`
	SatisfiedWhen *Outcome `json:"satisfiedWhen,omitempty"`
	// Watch makes the step an observation over time (see Watch).
	Watch *Watch `json:"watch,omitempty"`
}

// Decode parses a model answer strictly: unknown fields and trailing data are errors,
// so a model cannot smuggle an instruction in a field the runtime ignores.
func Decode(raw []byte) (Proposal, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var p Proposal
	if err := dec.Decode(&p); err != nil {
		return Proposal{}, fmt.Errorf("%w: %w", ErrMalformed, err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return Proposal{}, fmt.Errorf("%w: data after the proposal", ErrMalformed)
	}
	return p, nil
}

// ErrMalformed marks a model answer that is not a proposal at all.
var ErrMalformed = errors.New("taskplanner: malformed proposal")

// Code names a reason a proposal is refused. The codes are the part a repair prompt
// may show the model: they say what is wrong, not how the runtime works inside.
type Code string

const (
	CodeFormat        Code = "FORMAT"
	CodeIntent        Code = "INTENT"
	CodeStatement     Code = "STATEMENT"
	CodeNoSteps       Code = "NO_STEPS"
	CodeTooManySteps  Code = "TOO_MANY_STEPS"
	CodeStepKey       Code = "STEP_KEY"
	CodeDuplicateStep Code = "DUPLICATE_STEP"
	// CodeDuplicateEffect marks a step that makes the same booking as an earlier step: the same capability with the same input.
	CodeDuplicateEffect Code = "DUPLICATE_EFFECT"
	// CodeChainedAlternative marks an action step that depends on another action step of the same capability, or of one with a purpose in
	// common, with nothing passed between them and neither in a set of alternatives: a choice written as a sequence, which sends both. It
	// goes back to the model once in a planning and only while a call is left (ChainedAlternatives); the path is the dependency.
	CodeChainedAlternative Code = "CHAINED_ALTERNATIVE"
	CodeUnknownCap         Code = "UNKNOWN_CAPABILITY"
	// CodePrecondition marks a typed input the model did not give and that no capability of the catalog can produce for this step: the step
	// cannot be planned (a gap of the catalog, or a value to ask for).
	CodePrecondition Code = "PRECONDITION_UNMET"
	// CodeAmbiguousProducer marks a precondition that several capabilities could produce: the model names the one it means by planning it.
	CodeAmbiguousProducer Code = "AMBIGUOUS_PRODUCER"
	// CodeBindingByModel marks bindings written by the model: they are derived by code and never the model's to write.
	CodeBindingByModel  Code = "BINDING_BY_MODEL"
	CodeInput           Code = "INPUT"
	CodeUnknownDep      Code = "UNKNOWN_DEPENDENCY"
	CodeCycle           Code = "DEPENDENCY_CYCLE"
	CodeSelfDep         Code = "SELF_DEPENDENCY"
	CodeDuplicateDep    Code = "DUPLICATE_DEPENDENCY"
	CodeAltStep         Code = "ALTERNATIVE_STEP"          // a branch names no step
	CodeAltStepRepeated Code = "ALTERNATIVE_STEP_REPEATED" // a step is a branch twice
	CodeAltBranches     Code = "ALTERNATIVE_BRANCHES"      // fewer than two or more than three branches
	CodeAltKey          Code = "ALTERNATIVE_KEY"           // the key of a set is not a key, or is one already
	CodeAltOutcome      Code = "ALTERNATIVE_OUTCOME"       // the branches do not promise the same result
	CodeAltDependency   Code = "ALTERNATIVE_DEPENDENCY"    // a dependency on a branch, or of a branch on its own set
	CodeKeptStep        Code = "KEPT_STEP"                 // a revision names a step that took effect already
	// CodeDroppedOutcome marks an outcome the goal promised that a revision caused by a changed fact leaves out: the path names the
	// step or set that promised it ("outcomes.<key>"), the detail its capabilities (DroppedOutcomes).
	CodeDroppedOutcome Code = "DROPPED_OUTCOME"
	CodeProduces       Code = "UNKNOWN_OUTPUT"
	// CodeWatch and CodeWatchHorizon: a watch whose period, condition or capability is not allowed, and one without a horizon in range.
	CodeWatch           Code = "BAD_WATCH"
	CodeWatchHorizon    Code = "BAD_WATCH_HORIZON"
	CodeCriteria        Code = "CRITERIA"
	CodeUnreachableFact Code = "CRITERION_FACT_NOT_PRODUCED"
)

// Issue is one reason; Path points into the proposal.
type Issue struct {
	Code Code   `json:"code"`
	Path string `json:"path"`
	// Detail narrows a code, for example the input fault REQUIRED under INPUT. It names what
	// is wrong, never how the runtime works inside.
	Detail string `json:"detail,omitempty"`
}

// ValidationError lists every issue found, so a repair gets all of them at once.
type ValidationError struct{ Issues []Issue }

func (e *ValidationError) Error() string {
	return fmt.Sprintf("taskplanner: proposal refused with %d issue(s), first %s at %s", len(e.Issues), e.Issues[0].Code, e.Issues[0].Path)
}

var stepKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// Validate checks a proposal against the format, the limits and the catalog. It is
// pure and reports all issues. It does not decide whether the account may use the
// capabilities: that is admission, which comes after.
func Validate(p Proposal, cat Catalog) error {
	var issues []Issue
	add := func(c Code, path string) { issues = append(issues, Issue{Code: c, Path: path}) }

	if p.PlanFormat != Format {
		add(CodeFormat, "planFormat")
	}
	if p.Intent != "GOAL" {
		add(CodeIntent, "intent")
	}
	if p.Goal.Statement == "" || len(p.Goal.Statement) > 1024 {
		add(CodeStatement, "goal.statement")
	}
	if n := len(p.Goal.SuccessCriteria); n == 0 || n > MaxCriteria {
		add(CodeCriteria, "goal.successCriteria")
	}
	switch n := len(p.Steps); {
	case n == 0:
		add(CodeNoSteps, "steps")
	case n > MaxSteps:
		add(CodeTooManySteps, "steps")
	}

	keys := map[string]int{}
	for i, s := range p.Steps {
		path := fmt.Sprintf("steps[%d]", i)
		if !stepKeyPattern.MatchString(s.Key) {
			add(CodeStepKey, path+".key")
		} else if _, dup := keys[s.Key]; dup {
			add(CodeDuplicateStep, path+".key")
		} else {
			keys[s.Key] = i
		}
		def, ok := cat.Lookup(s.Capability)
		if !ok {
			add(CodeUnknownCap, path+".capability")
		}
		if len(s.Input) > MaxInput || (len(s.Input) > 0 && !json.Valid(s.Input)) {
			add(CodeInput, path+".input")
		} else if ok {
			for _, is := range inputschema.Validate(def.InputSchema, orEmpty(s.Input)) {
				if is.Code != inputschema.Required { // the person may still be asked for a value that is missing (Plan.WithOpen)
					issues = append(issues, Issue{Code: CodeInput, Path: path + ".input" + is.Path, Detail: is.Code})
				}
			}
		}
		if s.Watch != nil {
			var d *CapabilityDef
			if ok {
				d = &def
			}
			for _, c := range s.Watch.issues(d, time.Now().UTC()) {
				add(c, path+".watch")
			}
		}
		for fact, field := range s.Produces {
			if ok && !contains(def.Outputs, field) {
				add(CodeProduces, fmt.Sprintf("%s.produces[%s]", path, fact))
			}
		}
	}
	setKeys := map[string]bool{}
	for _, a := range p.Alternatives {
		setKeys[a.Key] = true
	}
	for i, s := range p.Steps {
		for j, d := range s.DependsOn {
			if _, ok := keys[d]; !ok && !setKeys[d] {
				add(CodeUnknownDep, fmt.Sprintf("steps[%d].dependsOn[%d]", i, j))
			}
		}
	}
	issues = append(issues, alternativeIssues(p)...)
	if len(issues) == 0 || !hasCode(issues, CodeUnknownDep, CodeDuplicateStep, CodeStepKey, CodeAltStep, CodeAltStepRepeated, CodeAltKey, CodeAltBranches, CodeAltDependency) {
		if cyc := firstCycle(p.Steps, p.Alternatives); cyc >= 0 {
			add(CodeCycle, fmt.Sprintf("steps[%d]", cyc))
		}
	}
	for i, c := range p.Goal.SuccessCriteria {
		if !reachable(c.Fact, p.Steps, p.Alternatives) {
			add(CodeUnreachableFact, fmt.Sprintf("goal.successCriteria[%d].fact", i))
		}
	}
	if len(issues) == 0 {
		// The criteria themselves are checked by the Goal when it is proposed; run the
		// same check here so a repair prompt can show it before admission.
		if _, _, err := goals.Propose(goals.ProposeInput{
			ID: "check", AccountID: "check", ConversationID: "check", Objective: p.Goal.Statement, Criteria: p.Goal.SuccessCriteria,
		}); err != nil {
			add(CodeCriteria, "goal.successCriteria")
		}
	}
	if len(issues) == 0 {
		return nil
	}
	sort.SliceStable(issues, func(i, j int) bool { return issues[i].Path < issues[j].Path })
	return &ValidationError{Issues: issues}
}

// orEmpty is an input, {} for none.
func orEmpty(in json.RawMessage) json.RawMessage {
	if len(in) == 0 {
		return json.RawMessage(`{}`)
	}
	return in
}

func contains(list []string, s string) bool {
	return slices.Contains(list, s)
}

func hasCode(issues []Issue, codes ...Code) bool {
	for _, is := range issues {
		if slices.Contains(codes, is.Code) {
			return true
		}
	}
	return false
}

// membersOf maps the key of a step that is a branch to the key of its set.
func membersOf(alts []ProposedAlternative) map[string]string {
	m := map[string]string{}
	for _, a := range alts {
		for _, b := range a.Branches {
			if _, taken := m[b]; !taken {
				m[b] = a.Key
			}
		}
	}
	return m
}

// alternativeIssues checks the sets: a branch is a step and in one set only, a set has two or
// three branches and a key of its own, and no step depends on a branch or a branch on its own
// set (a step waits for the set). The keys of the steps must be valid and unique already.
func alternativeIssues(p Proposal) []Issue {
	var out []Issue
	add := func(c Code, path string) { out = append(out, Issue{Code: c, Path: path}) }
	if len(p.Alternatives) > MaxAlternativeSets {
		add(CodeAltBranches, "alternatives")
	}
	keys := map[string]bool{}
	for _, s := range p.Steps {
		keys[s.Key] = true
	}
	setKeys := map[string]bool{}
	member := map[string]string{}
	for i, a := range p.Alternatives {
		path := fmt.Sprintf("alternatives[%d]", i)
		if !stepKeyPattern.MatchString(a.Key) || keys[a.Key] || setKeys[a.Key] {
			add(CodeAltKey, path+".key")
		}
		setKeys[a.Key] = true
		if len(a.Branches) < MinBranches || len(a.Branches) > MaxBranches {
			add(CodeAltBranches, path+".branches")
		}
		for j, b := range a.Branches {
			bp := fmt.Sprintf("%s.branches[%d]", path, j)
			switch {
			case !keys[b]:
				add(CodeAltStep, bp)
			case member[b] != "":
				add(CodeAltStepRepeated, bp)
			default:
				member[b] = a.Key
			}
		}
	}
	for i, s := range p.Steps {
		for j, d := range s.DependsOn {
			if _, isBranch := member[d]; isBranch || (setKeys[d] && member[s.Key] == d) {
				add(CodeAltDependency, fmt.Sprintf("steps[%d].dependsOn[%d]", i, j))
			}
		}
	}
	return out
}

// reachable says whether a fact will exist when the plan is done: a step writes it, and where
// the writer is a branch every branch of its set writes it, because only one of them runs.
func reachable(fact string, steps []ProposedStep, alts []ProposedAlternative) bool {
	writers := map[string]bool{}
	for _, s := range steps {
		if _, ok := s.Produces[fact]; ok {
			writers[s.Key] = true
		}
		// "<set>.satisfied" is written by a branch that says it satisfies the set.
		if s.Satisfies != "" && s.SatisfiedWhen != nil && fact == s.Satisfies+".satisfied" {
			writers[s.Key] = true
		}
	}
	if len(writers) == 0 {
		return false
	}
	for _, a := range alts {
		some, all := false, true
		for _, b := range a.Branches {
			if writers[b] {
				some = true
			} else {
				all = false
			}
		}
		if some && !all {
			return false
		}
	}
	return true
}

// firstCycle returns the index of a step on a dependency cycle, or -1. A set is one node: what
// waits for the set waits for all of it, and the set waits for what its branches wait for. Steps
// with an unknown dependency are ignored: they are reported separately.
func firstCycle(steps []ProposedStep, alts []ProposedAlternative) int {
	member := membersOf(alts)
	unit := func(k string) string {
		if set, ok := member[k]; ok {
			return set
		}
		return k
	}
	edges := map[string][]string{}
	var units []string
	seenUnit := map[string]bool{}
	for _, s := range steps {
		u := unit(s.Key)
		if !seenUnit[u] {
			seenUnit[u] = true
			units = append(units, u)
		}
		for _, d := range s.DependsOn {
			if du := unit(d); du != u {
				edges[u] = append(edges[u], du)
			}
		}
	}
	const (
		unseen = iota
		inProgress
		done
	)
	state := map[string]int{}
	var visit func(u string) string
	visit = func(u string) string {
		state[u] = inProgress
		for _, d := range edges[u] {
			if !seenUnit[d] {
				continue
			}
			switch state[d] {
			case inProgress:
				return d
			case unseen:
				if c := visit(d); c != "" {
					return c
				}
			}
		}
		state[u] = done
		return ""
	}
	for _, u := range units {
		if state[u] == unseen {
			if c := visit(u); c != "" {
				for i, s := range steps {
					if unit(s.Key) == c {
						return i
					}
				}
			}
		}
	}
	return -1
}
