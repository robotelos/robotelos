// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// What a new step takes from the earlier thing that it is for (robotelos/robotelos#1055). Once it is settled which thing is meant (refer.go), code
// gives the step the values that nobody gave and that its capability declares as the same (taskplanner.Take). They come from the list of the
// recorded question, which holds only things of the person and of the agent, so an engine that takes over fills in the same values. A step that
// has such a value is sent only after a yes, and the question for it shows the values.

// referred is the recorded question for the step and what its answer means; false when there is none that was answered.
func referred(st *runState, step string) (referCall, reference, bool, error) {
	o, ok := st.Ops[referPrefix+step]
	if !ok || o.State != steps.StateSucceeded {
		return referCall{}, reference{}, false, nil
	}
	var call referCall
	if err := json.Unmarshal(o.Input, &call); err != nil {
		return referCall{}, reference{}, false, fmt.Errorf("engine: read the question for a thing of %s: %w", step, err)
	}
	return call, call.read(o.Result), true, nil
}

// takeOver gives the steps of a decision the values of the things they are for, and names the steps that got one.
func (e *Engine) takeOver(st *runState, d taskplanner.Decision) (taskplanner.Decision, []string, error) {
	var changed []string
	for _, s := range d.Proposal.Steps {
		def, ok := e.cfg.Catalog.Lookup(s.Capability)
		if !ok || def.Refers == nil {
			continue
		}
		call, ref, ok, err := referred(st, s.Key)
		if err != nil {
			return d, nil, err
		}
		at := slices.Index(call.ThingIDs, ref.thing)
		if !ok || at < 0 {
			continue
		}
		var taken []string
		if d, taken, err = d.TakeOver(s.Key, call.Input.Things[at], call.Takes, def); err != nil {
			return d, nil, fmt.Errorf("engine: %w", err)
		}
		if len(taken) > 0 {
			changed = append(changed, s.Key)
		}
	}
	return d, changed, nil
}

// takenValues are the values that the thing gives for the step of the question, by input.
func (e *Engine) takenValues(call referCall, thing string) map[string]json.RawMessage {
	def, ok := e.cfg.Catalog.Lookup(call.Input.Capability)
	at := slices.Index(call.ThingIDs, thing)
	if !ok || at < 0 {
		return nil
	}
	out := map[string]json.RawMessage{}
	for _, t := range call.Takes {
		if v, ok := t.From(call.Input.Things[at], def.InputSchema); ok {
			out[t.Input] = v
		}
	}
	return out
}

// unlessTaken leaves out the asks that are settled with the question which thing is meant, because each thing on offer has the value. A
// value that would only be suggested is asked for: with the thing in the same question the person can say it at once.
func (e *Engine) unlessTaken(st *runState, asks []taskplanner.Ask) []taskplanner.Ask {
	return slices.DeleteFunc(slices.Clone(asks), func(a taskplanner.Ask) bool {
		call, ref, ok, err := referred(st, a.Step)
		def, known := e.cfg.Catalog.Lookup(a.Capability)
		if err != nil || !ok || !known || len(ref.ask) == 0 || a.Reason == taskplanner.AskInvalid {
			return false
		}
		return !slices.ContainsFunc(ref.ask, func(n int) bool {
			return !slices.ContainsFunc(call.Takes, func(t taskplanner.Take) bool {
				_, has := t.From(call.Input.Things[n-1], def.InputSchema)
				return has && t.Input == a.Field && !t.Suggest
			})
		})
	})
}

// lacksDay says that a day which the model left out is still missing: then there is no plan to adopt.
func lacksDay(undated, now taskplanner.Decision) bool {
	return undated.Undated != nil && slices.ContainsFunc(undated.Asks, func(a taskplanner.Ask) bool {
		return slices.ContainsFunc(now.Asks, func(b taskplanner.Ask) bool { return a.Step == b.Step && a.Field == b.Field })
	})
}

// confirmTaken makes the steps wait for a yes whose capability does not ask for one itself.
func confirmTaken(plan taskplanner.Plan, taken []string) (taskplanner.Plan, error) {
	for _, s := range plan.Steps {
		if s.Approval || !slices.Contains(taken, s.Key) {
			continue
		}
		var err error
		if plan, err = plan.WithStepConfirm(s.Key); err != nil {
			return plan, fmt.Errorf("engine: %w", err)
		}
	}
	return plan, nil
}

// adoptProposal admits a proposal that lacks nothing and adopts it.
func (e *Engine) adoptProposal(ctx context.Context, st *runState, p taskplanner.Proposal, taken []string) (bool, error) {
	plan, err := e.admitReadingAgain(ctx, st, e.withRefresh(ctx, st, p))
	if err == nil {
		plan, err = confirmTaken(plan, taken)
	}
	if errors.Is(err, errNoRuling) {
		return false, err
	}
	if err != nil {
		if errors.Is(err, taskplanner.ErrNotAuthorized) {
			return e.stop(ctx, st, "not_authorized", "the account may not use a capability of the plan: "+err.Error(), stopNotAllowed)
		}
		return e.stop(ctx, st, "plan_refused", "the plan was refused: "+err.Error(), stopInternal)
	}
	return e.adopt(ctx, st, plan)
}
