// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/robotelos/robotelos/runtime/dataplane/foreign"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/goals"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// A search that found nothing did not reach what the person asked for (robotelos/robotelos#1053). The run stops, tells what it looked at
// and why nothing fits, and pauses revisable: a change by the person ("then up to 50 euro") goes on with the same goal.

// Why a run that found nothing is paused. The first says that it did nothing else either: such a run holds nothing back and leaves nothing
// to undo, so it takes no room among the open work, and it is over once the person asked for something else.
const (
	pausedNothingFound     = "nothing that fits was found"
	pausedNothingFoundDone = "nothing that fits was found, and something else was done"
)

// foundNothing is the SQL condition that the run of the alias stopped because it found nothing, and did nothing else.
func foundNothing(run string) string {
	return "(" + run + ".status = 'PAUSED' AND " + run + ".revisable AND " + run + ".pause_reason = '" + pausedNothingFound + "')"
}

// leftBehind is the SQL condition that the run of the alias found nothing and the person has asked for something else in the conversation
// since. What they say next is about the later thing. A round of a standing goal and a notice are not asked for, so they do not count.
func leftBehind(run string) string {
	return "(" + foundNothing(run) + ` AND EXISTS (SELECT 1 FROM robotelos_engine_runs later
		WHERE later.conversation_id = ` + run + `.conversation_id AND (later.created_at, later.run_id) > (` + run + `.created_at, ` + run + `.run_id)
		  AND coalesce(later.request::jsonb->'slot', 'null') = 'null' AND coalesce(later.request::jsonb->'notice', 'null') = 'null'))`
}

// criteriaOf is what reaches the goal of the plan in this run. A search promises to find something, with two exceptions that end as soon
// as it has looked: a round of a standing goal, which looks again at the next one, and a watch, whose condition says what is waited for.
func criteriaOf(st *runState, plan taskplanner.Plan) []goals.Criterion {
	out := slices.Clone(plan.Goal.Criteria)
	for i, c := range out {
		if c.Op != goals.OpAtLeast {
			continue
		}
		watched := slices.ContainsFunc(plan.Steps, func(s taskplanner.Step) bool {
			_, writes := s.Produces[c.Fact]
			return writes && s.Watch != nil
		})
		if watched || st.Request.Slot != nil {
			out[i].Op, out[i].Value = goals.OpExists, nil
		}
	}
	return out
}

// onlyNothingFound says whether all that keeps the goal from being reached is that a search found too little.
func onlyNothingFound(criteria []goals.Criterion, ev goals.Evaluation) bool {
	ops := make(map[string]string, len(criteria))
	for _, c := range criteria {
		ops[c.Key] = c.Op
	}
	short := false
	for _, r := range ev.Results {
		if r.Truth == goals.True {
			continue
		}
		if r.Truth != goals.False || ops[r.Key] != goals.OpAtLeast {
			return false
		}
		short = true
	}
	return short
}

// stopNothingFound is the stop of a run whose search found nothing. Its report carries what the steps returned, as the report of a goal
// that was reached does, so that the person hears why nothing fits and what another search of the same goal did find.
func (e *Engine) stopNothingFound(ctx context.Context, st *runState, recorded map[string]json.RawMessage) (bool, error) {
	const code = "nothing_found"
	effects := e.effectsOfExcept(st, e.lookedUp(st))
	key := stopReportKey(st, stopNothingFound)
	if _, made := st.Ops[key]; !made {
		recorded = e.withoutInternal(st.Plan, st.withoutReplaced(recorded))
		extra := e.toldOf(st, recorded)
		extra["code"], extra["effects"] = code, effects
		in, err := e.reportWith(st, key, st.Request.Text, "work.stopped", e.stopData(ctx, st, stopNothingFound, extra), e.widgetsOf(st, recorded))
		if err != nil {
			return false, err
		}
		e.tel.stopReport(ctx, stopNothingFound)
		return true, e.createOp(ctx, st, op{Key: key, Kind: "capability", Capability: ReportCapability, Input: in})
	}
	reason := pausedNothingFound
	if len(effects) > 0 {
		reason = pausedNothingFoundDone
	}
	return e.stop(ctx, st, code, reason, stopNothingFound)
}

// lookedUp are the Operations that only read: they are nothing that was done.
func (e *Engine) lookedUp(st *runState) map[string]bool {
	out := map[string]bool{}
	for key, o := range st.Ops {
		if def, ok := e.capDef(o.Capability); ok && def.Kind == taskplanner.KindQuery && strings.HasPrefix(key, "c/") && o.State == steps.StateSucceeded {
			out[key] = true
		}
	}
	return out
}

// toldOf is what a report says of the facts the steps recorded: the outputs, which of them are the person's own words, and the dates that
// were said.
func (e *Engine) toldOf(st *runState, recorded map[string]json.RawMessage) map[string]any {
	outputs := map[string]any{}
	for k, v := range recorded {
		var x any
		if json.Unmarshal(v, &x) == nil {
			outputs[k] = x
		}
	}
	data := map[string]any{"outputs": outputs}
	if telling := e.telling(st.Plan, outputs); telling != nil {
		data["telling"] = telling
	}
	if own := e.ownWords(st.Plan, outputs); len(own) > 0 {
		data[foreign.OwnWords] = own
	}
	if st.Plan != nil {
		if dates := e.saidDates(st, st.Plan.Steps); len(dates) > 0 {
			data["dates"] = dates
		}
	}
	return data
}

// emptySearches are the steps of the plan that were carried out and found nothing: what they promised to find did not come.
func emptySearches(st *runState) map[string]bool {
	out := map[string]bool{}
	for _, s := range st.Plan.Steps {
		o, ok := st.Ops[opKeyFor(st.Plan, "cap:"+s.Key)]
		if !ok || s.Watch != nil || o.State != steps.StateSucceeded {
			continue
		}
		var result map[string]json.RawMessage
		if json.Unmarshal(o.Result, &result) != nil {
			continue
		}
		for _, c := range st.Plan.Goal.Criteria {
			field, writes := s.Produces[c.Fact]
			if !writes || c.Op != goals.OpAtLeast {
				continue
			}
			ev := goals.Evaluate([]goals.Criterion{c}, map[string]json.RawMessage{c.Fact: result[field]})
			out[s.Key] = out[s.Key] || !ev.Satisfied()
		}
	}
	return out
}

// withoutEmpty takes the searches that found nothing out of what a change by the person keeps: they brought nothing that could stay, and
// the change may search again. One that a kept step rests on stays as what was done, and the goal reads its promise no longer (stale).
func withoutEmpty(st *runState, kept []string) (rest []string, stale map[string]bool) {
	empty := emptySearches(st)
	stale = map[string]bool{}
	needed := func(key string) bool {
		return slices.ContainsFunc(st.Plan.Steps, func(s taskplanner.Step) bool {
			return slices.Contains(s.DependsOn, key) && slices.Contains(kept, s.Key) && (!empty[s.Key] || stale[s.Key])
		})
	}
	// The steps come after those they rest on, so going from the last to the first settles each one before what it needs.
	for _, s := range slices.Backward(st.Plan.Steps) {
		if empty[s.Key] && needed(s.Key) {
			stale[s.Key] = true
		}
	}
	for _, k := range kept {
		if !empty[k] || stale[k] {
			rest = append(rest, k)
		}
	}
	return rest, stale
}

// againName names the Operation of a search that is made again as it was: like any other (opKeyFor), told apart by the plan revision.
func againName(name string, revision int) string {
	_, step, _ := strings.Cut(strings.TrimPrefix(name, "c/"), "/")
	sum := sha256.Sum256([]byte(name + "/" + strconv.Itoa(revision)))
	return "c/" + hex.EncodeToString(sum[:4]) + "/" + step
}
