// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sort"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/inputschema"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// resolveBindings puts into the input of a step the outputs that the steps it is bound to have recorded. The plan holds the reference
// (taskplanner.Binding), not the value, so its digest does not change with the world; the resolved input is what the Operation records, so
// that a replay sends the same input. It is deterministic: the same plan and the same recorded results give the same input.
//
// A producer that has not succeeded, an output its result does not have, or an input that does not satisfy the capability's schema once the
// outputs are in, is an error: nothing is sent.
func (e *Engine) resolveBindings(st *runState, stepKey string, input json.RawMessage) (json.RawMessage, error) {
	step, ok := planStep(st.Plan, stepKey)
	if !ok || len(step.Bindings) == 0 {
		return input, nil
	}
	fields := map[string]json.RawMessage{}
	if len(input) > 0 {
		if err := json.Unmarshal(input, &fields); err != nil {
			return nil, fmt.Errorf("the input of step %q is not an object: %w", stepKey, err)
		}
	}
	bound, err := boundValues(st, step)
	if err != nil {
		return nil, err
	}
	maps.Copy(fields, bound)
	resolved, err := json.Marshal(fields)
	if err != nil {
		return nil, fmt.Errorf("resolve the input of step %q: %w", stepKey, err)
	}
	if def, found := e.cfg.Catalog.Lookup(step.Capability); found {
		if issues := inputschema.Validate(def.InputSchema, resolved); len(issues) > 0 {
			return nil, fmt.Errorf("step %q: the input with its bound values is not valid: %s %s", stepKey, issues[0].Path, issues[0].Code)
		}
	}
	return resolved, nil
}

// boundValues are the outputs that the steps a step is bound to have recorded, by the step's input field. A producer that has not
// succeeded, or an output its result does not have, is an error.
func boundValues(st *runState, step taskplanner.Step) (map[string]json.RawMessage, error) {
	stepKey := step.Key
	fields := map[string]json.RawMessage{}
	names := make([]string, 0, len(step.Bindings))
	for field := range step.Bindings {
		names = append(names, field)
	}
	sort.Strings(names)
	for _, field := range names {
		b := step.Bindings[field]
		producer, ok := st.Ops[st.current(opKeyFor(st.Plan, b.Step))]
		if !ok {
			producer, _, ok = lastCycleOp(st.Ops, opKeyFor(st.Plan, b.Step)) // a step that watches: its latest call
		}
		if !ok || producer.State != steps.StateSucceeded {
			return nil, fmt.Errorf("step %q needs %s.%s for %s, and %s has not succeeded", stepKey, b.Step, b.Output, field, b.Step)
		}
		var result map[string]json.RawMessage
		if err := json.Unmarshal(producer.Result, &result); err != nil {
			return nil, fmt.Errorf("the result of step %q is not an object: %w", b.Step, err)
		}
		value, has := result[b.Output]
		if !has || string(value) == "null" {
			return nil, fmt.Errorf("the result of step %q has no %q for the input %s of step %q", b.Step, b.Output, field, stepKey)
		}
		fields[field] = value
	}
	return fields, nil
}

// approvalFingerprint is what a yes to a step is for: the step (taskplanner.ApprovalFingerprint) and, when it takes values from earlier
// steps, those values as they are recorded now. The person is asked about the bound values (openApproval), so a yes given for one quote's
// time is no yes for another's: when a revision makes an earlier step record other values, or none yet, the question no longer speaks for
// the step and is asked again. The identity of the step stays first, so the Operation a yes lets be sent is named as before
// (approvalRow.authorizedOpKey).
func approvalFingerprint(st *runState, step taskplanner.Step) string {
	base := taskplanner.ApprovalFingerprint(*st.Plan, step)
	if len(step.Bindings) == 0 {
		return base
	}
	bound, err := boundValues(st, step)
	if err != nil {
		return base + "+unbound"
	}
	raw, _ := json.Marshal(bound) // keys sorted
	sum := sha256.Sum256(raw)
	return base + "+bound:" + hex.EncodeToString(sum[:8])
}

// withoutBound is the capability as the person's answer to a step is judged: what the step takes from an earlier step is not required of
// them, because resolveBindings puts it in when the step is sent, and checks the whole input then.
func withoutBound(def taskplanner.CapabilityDef, bindings map[string]taskplanner.Binding) taskplanner.CapabilityDef {
	required, ok := def.InputSchema["required"].([]any)
	if !ok || len(bindings) == 0 {
		return def
	}
	def.InputSchema = maps.Clone(def.InputSchema)
	def.InputSchema["required"] = slices.DeleteFunc(slices.Clone(required), func(field any) bool {
		name, _ := field.(string)
		_, bound := bindings[name]
		return bound
	})
	return def
}

func planStep(p *taskplanner.Plan, key string) (taskplanner.Step, bool) {
	if p == nil {
		return taskplanner.Step{}, false
	}
	for _, s := range p.Steps {
		if s.Key == key {
			return s, true
		}
	}
	return taskplanner.Step{}, false
}
