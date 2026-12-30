// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/robotelos/robotelos/runtime/dataplane/foreign"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/goals"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// ProgressCapability emits one live progress line to the clients that listen to the run's
// conversation (docs/architecture/protocol-slice-multimodal.md, part A). It is a system
// capability like ReportCapability, with a different promise: the line is best effort and
// at most once. The Operation is committed before it is sent, so a crash cannot send it
// twice; the provider never fails a run, and a line that is lost is simply not shown.
const ProgressCapability = "progress.emit"

// progressPrefix names the Operations of progress lines: p/<goal>/<milestone>.
const progressPrefix = "p/"

func isProgress(opKey string) bool { return strings.HasPrefix(opKey, progressPrefix) }

// progress makes the Operation of the milestone the run has just reached, if the policy
// wants one. A milestone is reported only while it is current: the plan is announced before
// the first step starts, and a step is reported before the next step starts. A line that
// was skipped is not made up for later, because it would be stale.
func (e *Engine) progress(ctx context.Context, st *runState, goal goals.Goal) (bool, error) {
	pol := e.cfg.Progress
	if pol.Off || st.Plan == nil {
		return false, nil
	}
	if _, ok := e.cfg.Providers[ProgressCapability]; !ok {
		return false, nil
	}
	minSteps, most := pol.MinSteps, pol.Max
	if minSteps <= 0 {
		minSteps = 2
	}
	if most <= 0 {
		most = 3
	}
	planSteps := st.Plan.Steps
	n := len(planSteps)
	if n < minSteps {
		return false, nil
	}
	made := 0
	for k := range st.Ops {
		if isProgress(k) {
			made++
		}
	}
	if made >= most {
		return false, nil
	}
	stepOp := func(i int) (op, bool) {
		o, ok := st.Ops[st.current(opKeyFor(st.Plan, "cap:"+planSteps[i].Key))]
		return o, ok
	}

	// The current milestone: the plan if no step has started; else the last finished step, if
	// the next step has not started.
	var milestone string
	var facts []map[string]any
	user := map[string]any{"id": "f1", "kind": "user.message", "data": map[string]any{"text": st.Request.Text}}
	if _, started := stepOp(0); !started {
		keys := make([]string, n)
		for i, s := range planSteps {
			keys[i] = s.Key
		}
		milestone = "plan"
		facts = []map[string]any{user, {"id": "f2", "kind": "progress.plan_ready", "data": map[string]any{"objective": goal.Objective, "steps": keys, "total": n}}}
	} else if d, err := nextDecision(st); err == nil && !d.RootFailed {
		// Once a unit of the root failed and the run goes on past it (robotelos/robotelos#49), the next step of the plan may never come:
		// no step is reported as done with a next one. A set that recovered from a refused branch is no failed unit.
		for i := n - 2; i >= 0; i-- { // the last step is reported by the result, not as progress
			done, ok := stepOp(i)
			if !ok || done.State != steps.StateSucceeded || st.notDone(done) {
				continue
			}
			if _, nextStarted := stepOp(i + 1); nextStarted {
				break
			}
			outputs := map[string]any{}
			if fs, err := factsFor(st.Plan, done, done.Result); err == nil {
				for name, raw := range e.withoutInternal(st.Plan, fs) {
					var v any
					if json.Unmarshal(raw, &v) == nil {
						outputs[name] = v
					}
				}
			}
			milestone = fmt.Sprintf("step%d", i+1)
			data := map[string]any{"step": planSteps[i].Key, "index": i + 1, "total": n, "outputs": outputs, "next": planSteps[i+1].Key}
			if telling := e.telling(st.Plan, outputs); telling != nil {
				data["telling"] = telling
			}
			if own := e.ownWords(st.Plan, outputs); len(own) > 0 {
				data[foreign.OwnWords] = own
			}
			if dates := e.saidDates(st, planSteps[i:i+1]); len(dates) > 0 {
				data["dates"] = dates
			}
			facts = []map[string]any{user, {"id": "f2", "kind": "progress.step_done", "data": data}}
			break
		}
	}
	key := progressPrefix + goal.ID + "/" + milestone
	if milestone == "" {
		return false, nil
	}
	if _, exists := st.Ops[key]; exists {
		return false, nil
	}
	in, err := json.Marshal(map[string]any{
		"account_id": st.Account, "conversation_id": st.Conversation,
		"frame_key": st.ID + "/" + milestone, "facts": facts,
	})
	if err != nil {
		return false, fmt.Errorf("engine: encode progress: %w", err)
	}
	return true, e.createOp(ctx, st, op{Key: key, Kind: "capability", Capability: ProgressCapability, Input: in})
}
