// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

// ErrNoSuchStep is returned when a step is named that the plan does not have.
var ErrNoSuchStep = errors.New("taskplanner: the plan has no such step")

// WithStepInput returns the plan with the input of one step replaced, and its digest computed again. It is how an answer fills the open
// values of a step (docs/architecture/robotelos-agent/DESIGN-TASK-CONTRACT.md, step D): the plan that was adopted is not changed, the new
// plan is a revision of it. The answer gives every value the step waited for, so the step has nothing open afterwards. The caller has
// checked the input against the capability's contract.
func (p Plan) WithStepInput(key string, input json.RawMessage) (Plan, error) {
	return p.withStep(key, func(s *Step) {
		s.Input = compact(input)
		s.Open = nil
	})
}

// WithStepOpKey returns the plan with the step keeping the given name of its Operation (Step.OpKey).
func (p Plan) WithStepOpKey(key, opKey string) (Plan, error) {
	return p.withStep(key, func(s *Step) { s.OpKey = opKey })
}

// WithStepConfirm returns the plan with the step marked as one that waits for the person's yes before it is sent (Step.Confirm).
func (p Plan) WithStepConfirm(key string) (Plan, error) {
	return p.withStep(key, func(s *Step) { s.Confirm = true })
}

// WithStepAfterRefusal returns the plan with the step marked as one that may still run after an earlier step was refused
// (Step.AfterRefusal), and its digest computed again.
func (p Plan) WithStepAfterRefusal(key string) (Plan, error) {
	return p.withStep(key, func(s *Step) { s.AfterRefusal = true })
}

// WithOpen returns the plan with the step marked as waiting for the person's values of these fields, sorted and each once; none means
// it waits for nothing. The tree reads the mark and starts nothing for the step until it is cleared.
func (p Plan) WithOpen(key string, fields []string) (Plan, error) {
	open := slices.Clone(fields)
	slices.Sort(open)
	open = slices.Compact(open)
	if len(open) == 0 {
		open = nil
	}
	return p.withStep(key, func(s *Step) { s.Open = open })
}

func (p Plan) withStep(key string, change func(*Step)) (Plan, error) {
	out := p
	out.Steps = append([]Step(nil), p.Steps...)
	for i := range out.Steps {
		if out.Steps[i].Key != key {
			continue
		}
		change(&out.Steps[i])
		d, err := digest(out)
		if err != nil {
			return Plan{}, fmt.Errorf("taskplanner: digest of the changed plan: %w", err)
		}
		out.Digest = d
		return out, nil
	}
	return Plan{}, fmt.Errorf("%w: %s", ErrNoSuchStep, key)
}

// WithStepChange returns the plan with the input of one step replaced and the values the step still waits for left as they were: the
// person changed a value that is not open, and did not answer the question of the step. The caller has checked the input against the
// capability's contract and that no open value was touched.
func (p Plan) WithStepChange(key string, input json.RawMessage) (Plan, error) {
	return p.withStep(key, func(s *Step) { s.Input = compact(input) })
}
