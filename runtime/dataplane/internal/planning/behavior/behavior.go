// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package behavior lowers an admitted Plan to a tree and evaluates it. The
// evaluator is a pure function: it reads committed outcomes and returns what
// should happen next. It performs no I/O, owns no time and never calls a
// capability; the engine turns its intents into durable Operations.
//
// Only what the scenarios need exists: a Sequence of step regions, each holding
// one Capability leaf, and a Fallback for a set of alternatives, which tries its branches in
// order and goes on to the next only after one was refused. Reactive guards, Await and Decision
// leaves arrive with the scenarios that need them. The plan, not the tree, is what is stored: the
// tree is recomputed from it by Lower, whose version is pinned (LoweringVersion), so
// there is no second artifact to keep consistent.
package behavior

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// LoweringVersion identifies the lowering rules. A stored plan is lowered with the
// rules it was admitted under; keep old versions while runs that use them exist.
const LoweringVersion = 1

// Kind is the type of a tree node.
type Kind string

const (
	Sequence Kind = "SEQUENCE"
	Fallback Kind = "FALLBACK"
	Await    Kind = "AWAIT" // waits for the person's approval of the step that follows
	// AwaitInput waits for the values of the step that follows that the person has not given (Step.Open). It is in the tree for as long as
	// the plan says so, and it never finishes: an answer is a new plan without it.
	AwaitInput Kind = "AWAIT_INPUT"
	Capability Kind = "CAPABILITY"
)

// Node is one node. Children are node keys, in order.
type Node struct {
	Key      string
	Kind     Kind
	Children []string
	// For a Fallback: the key of the set of alternatives it stands for.
	Set string
	// For a Capability leaf:
	Step taskplanner.Step
}

// Tree is the lowered form of a Plan.
type Tree struct {
	Root  string
	Nodes map[string]Node
}

// Lower builds the tree: a root Sequence over one region per step, in plan order; each
// region is a Sequence holding the step's Capability leaf. The branches of a set of
// alternatives are together under one Fallback, at the place of the set, in the order they are
// tried. Regions are where preconditions and post-verifications will go.
func Lower(p taskplanner.Plan) Tree {
	t := Tree{Root: "root", Nodes: map[string]Node{}}
	root := Node{Key: "root", Kind: Sequence}
	setOf := map[string]string{}
	branches := map[string][]string{}
	for _, a := range p.Alternatives {
		branches[a.Key] = a.Branches
		for _, b := range a.Branches {
			setOf[b] = a.Key
		}
	}
	region := func(s taskplanner.Step) string {
		reg, leaf := "step:"+s.Key, "cap:"+s.Key
		t.Nodes[leaf] = Node{Key: leaf, Kind: Capability, Step: s}
		children := []string{leaf}
		if s.Approval || s.Confirm {
			ask := "await:" + s.Key
			t.Nodes[ask] = Node{Key: ask, Kind: Await, Step: s}
			children = []string{ask, leaf}
		}
		t.Nodes[reg] = Node{Key: reg, Kind: Sequence, Children: children}
		return reg
	}
	// A plan whose values the person has not all given waits as a whole: the gates come first, in plan order, and nothing with an effect
	// starts until every one is gone. The person may still change their mind about any step until the plan is complete, and a step is
	// never sent before the person has said how many come.
	for _, s := range p.Steps {
		if len(s.Open) > 0 {
			in := "input:" + s.Key
			t.Nodes[in] = Node{Key: in, Kind: AwaitInput, Step: s}
			root.Children = append(root.Children, in)
		}
	}
	byKey := map[string]taskplanner.Step{}
	for _, s := range p.Steps {
		byKey[s.Key] = s
	}
	placed := map[string]bool{}
	for _, s := range p.Steps {
		set, isBranch := setOf[s.Key]
		if !isBranch {
			root.Children = append(root.Children, region(s))
			continue
		}
		if placed[set] {
			continue
		}
		placed[set] = true
		alt := Node{Key: "alt:" + set, Kind: Fallback, Set: set}
		for _, b := range branches[set] {
			if bs, ok := byKey[b]; ok {
				alt.Children = append(alt.Children, region(bs))
			}
		}
		t.Nodes[alt.Key] = alt
		root.Children = append(root.Children, alt.Key)
	}
	t.Nodes["root"] = root
	return t
}

// Status of a node.
type Status string

const (
	Success Status = "SUCCESS"
	Failure Status = "FAILURE"
	Running Status = "RUNNING"
)

// Outcome is what is committed about a leaf. A leaf with no entry has not started.
type Outcome string

const (
	Started   Outcome = "STARTED"   // an Operation exists and has not finished
	Succeeded Outcome = "SUCCEEDED" // the Operation finished with a result
	Failed    Outcome = "FAILED"    // the Operation finished without one, and it is not known that nothing was done
	// Refused is a failure with evidence that nothing was done: the provider said NOT_APPLIED, or the
	// person said no to the approval. Only a refusal hands a set of alternatives to its next branch.
	Refused Outcome = "REFUSED"
)

// Intent asks the engine to start a capability for a leaf. The engine derives the
// Operation key from the plan digest and NodeKey, so asking again for the same leaf
// after a crash names the same Operation, not a second one.
type Intent struct {
	NodeKey    string
	StepKey    string
	Capability string
	Input      json.RawMessage
	// Alternative is the key of the set the step is a branch of, and Branch its place in it, from
	// zero; a Branch above zero means that the branches before it were refused. A step that is
	// no branch has neither.
	Alternative string
	Branch      int
}

// AwaitRequest asks the engine to open the approval of a step: the person has not been asked yet.
// Nothing of the step is sent until the approval is given.
type AwaitRequest struct {
	NodeKey, StepKey string
	// Alternative and Branch say that the step is a branch of a set and which one, as for an Intent.
	Alternative string
	Branch      int
}

// Decision is the result of one evaluation.
type Decision struct {
	Status     Status
	ActivePath []string // root to the running leaf; empty when finished
	Intents    []Intent
	Awaits     []AwaitRequest
	// Inputs are the steps that wait for the person's values. Nothing of them is sent, and nothing after them in a sequence starts.
	Inputs []InputRequest
	// Refused says, for a Failure, that it was a refusal with evidence that nothing was done. A
	// Sequence passes it up, so that the Fallback of a set sees why its branch failed.
	Refused bool
}

// InputRequest says that a step waits for values of the person. The engine has opened the question already, once for all the steps of the
// plan that wait; the request is what the tree finds, with an identity that is the same on every evaluation, so that a restart names the
// same need.
type InputRequest struct {
	ID               string
	NodeKey, StepKey string
	Fields           []string
}

// Next evaluates the tree against the committed outcomes of its leaves. A Sequence
// remembers its progress through the outcomes alone: it runs its children in order,
// stops at the first that is running, and fails at the first that failed.
func Next(t Tree, outcomes map[string]Outcome) (Decision, error) {
	return eval(t, t.Root, outcomes, nil)
}

func eval(t Tree, key string, outcomes map[string]Outcome, path []string) (Decision, error) {
	n, ok := t.Nodes[key]
	if !ok {
		return Decision{}, fmt.Errorf("behavior: tree has no node %q", key)
	}
	path = append(path, key)
	switch n.Kind {
	case Capability:
		switch outcomes[key] {
		case Succeeded:
			return Decision{Status: Success}, nil
		case Failed:
			return Decision{Status: Failure}, nil
		case Refused:
			return Decision{Status: Failure, Refused: true}, nil
		case Started:
			return Decision{Status: Running, ActivePath: path}, nil
		}
		return Decision{Status: Running, ActivePath: path, Intents: []Intent{{
			NodeKey: key, StepKey: n.Step.Key, Capability: n.Step.Capability, Input: n.Step.Input,
		}}}, nil
	case Await:
		// The outcome of an approval: started means it is asked and unanswered, succeeded that the
		// person said yes, refused that they said no, failed that it lapsed or no longer fits.
		switch outcomes[key] {
		case Succeeded:
			return Decision{Status: Success}, nil
		case Failed:
			return Decision{Status: Failure}, nil
		case Refused:
			return Decision{Status: Failure, Refused: true}, nil
		case Started:
			return Decision{Status: Running, ActivePath: path}, nil
		}
		return Decision{Status: Running, ActivePath: path, Awaits: []AwaitRequest{{NodeKey: key, StepKey: n.Step.Key}}}, nil
	case AwaitInput:
		// The step waits for values of the person. It does not finish: the answer is a new plan in which the step has nothing open, and so
		// no node here. A record that the step started or ended while it waits is a record of something that ran with the planner's
		// placeholder, and it is refused, not believed.
		if _, recorded := outcomes["cap:"+n.Step.Key]; recorded {
			return Decision{}, fmt.Errorf("behavior: step %q has open values and an outcome was recorded for it", n.Step.Key)
		}
		return Decision{Status: Running, ActivePath: path, Inputs: []InputRequest{{
			ID: inputID(n.Step), NodeKey: key, StepKey: n.Step.Key, Fields: append([]string(nil), n.Step.Open...),
		}}}, nil
	case Sequence:
		for _, c := range n.Children {
			d, err := eval(t, c, outcomes, path)
			if err != nil {
				return Decision{}, err
			}
			if d.Status != Success {
				return d, nil // running, or failed: later children do not start
			}
		}
		return Decision{Status: Success}, nil
	case Fallback:
		// A refused branch hands over to the next one. A branch that is running, that has
		// succeeded, or that failed without being refused (issue #46: it may have done something),
		// ends the evaluation: nothing after it starts. The state is in the outcomes alone, as in a
		// Sequence.
		for i, c := range n.Children {
			d, err := eval(t, c, outcomes, path)
			if err != nil {
				return Decision{}, err
			}
			if d.Status == Failure && d.Refused {
				continue
			}
			for j := range d.Intents {
				d.Intents[j].Alternative, d.Intents[j].Branch = n.Set, i
			}
			for j := range d.Awaits {
				d.Awaits[j].Alternative, d.Awaits[j].Branch = n.Set, i
			}
			return d, nil
		}
		return Decision{Status: Failure, Refused: true}, nil
	}
	return Decision{}, fmt.Errorf("behavior: node %q has unknown kind %q", key, n.Kind)
}

// inputID is the identity of the need of a step: the same step with the same open fields and the same input always has the same, so that
// repeating the evaluation, or evaluating after a restart, names one need and never two.
func inputID(s taskplanner.Step) string {
	sum := sha256.Sum256([]byte(s.Key + "\x1f" + strings.Join(s.Open, ",") + "\x1f" + string(s.Input)))
	return "in_" + hex.EncodeToString(sum[:12])
}
