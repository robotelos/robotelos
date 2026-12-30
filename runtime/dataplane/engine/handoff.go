// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// A handoff (taskplanner.Handoff, robotelos/robotelos#783): a step whose values the person comes back with after they did something
// themselves. Its question is one of the obligations of openinputs.go, so an answer is correlated, checked and kept as any other. What is
// different: it is opened when the tree reaches the step and not with the plan, so nobody is asked for a result before there is anything
// to act on; it carries what the steps before it prepared; it stays open for days; and the person is reminded.
//
// The times are derived and not stored: opening the question sets when it lapses, so it was opened at that time less Handoff.Within, and
// reminder k is due k periods later, by the clock of the database. The Operation of a reminder is named after its number, so each is made
// once, by whichever engine holds the run.

// handoffRoot and reminderRoot are the prefixes of the reports that hand a step over (r/ask/handoff/<wait>) and that remind of it
// (r/ask/remind/<wait>/<n>).
const (
	handoffRoot  = askReportRoot + "handoff/"
	reminderRoot = askReportRoot + "remind/"
)

// handedOver is what the question of a handoff keeps beside its asks, in its payload; the zero value for any other question.
type handedOver struct {
	// Handoff says that the values are what the person comes back with after doing something themselves: the question is open for days,
	// and a turn about something else does not repeat it.
	Handoff bool `json:"handoff,omitempty"`
	// Objective is what the work is for, and Prepared what the steps before made for the person to use, by the names of the facts.
	Objective string         `json:"objective,omitempty"`
	Prepared  map[string]any `json:"prepared,omitempty"`
}

// HandOver adds to the data of a plan.needs_input fact what the person needs to act: that it is theirs to do, what it is for, and what was
// prepared.
func (h handedOver) HandOver(data map[string]any) {
	data["handoff"], data["objective"], data["prepared"] = true, h.Objective, h.Prepared
}

// hasTimer says whether the run can park on a TIMER wait: its plan has a step that observes, or a handoff.
func hasTimer(st *runState) bool {
	return hasWatch(st) || len(st.Unanswered) > 0 || len(st.Early) > 0 || st.Plan != nil && slices.ContainsFunc(st.Plan.Steps, func(s taskplanner.Step) bool { return s.Handoff != nil })
}

// handoffWaitID names the question that hands the step over. A step of a revised plan can have the key of one that went, whose question
// was closed: the revision tells them apart.
func handoffWaitID(runID, step string, revision int) string {
	sum := sha256.Sum256([]byte(runID + "/handoff/" + strconv.Itoa(revision) + "/" + step))
	return "wait_" + hex.EncodeToString(sum[:12])
}

// handOver opens the question of the handoff step that the tree has reached and tells the person, and once it is open reminds them. It
// reports whether it decided anything.
func (e *Engine) handOver(ctx context.Context, st *runState, step taskplanner.Step) (bool, error) {
	if st.OpenInputs[step.Key] {
		return e.remindHandoff(ctx, st, step)
	}
	recorded, err := e.goalFacts(ctx, st.Account, st.GoalID)
	if err != nil {
		return false, err
	}
	given := handedOver{Handoff: true, Objective: st.Plan.Goal.Statement, Prepared: map[string]any{}}
	prepared := preparedFor(st.Plan, step)
	for name, raw := range e.withoutInternal(st.Plan, recorded) {
		var v any
		if prepared(name) && json.Unmarshal(raw, &v) == nil {
			given.Prepared[name] = v
		}
	}
	asks := make([]taskplanner.Ask, 0, len(step.Open))
	for _, field := range step.Open {
		asks = append(asks, taskplanner.Ask{
			Step: step.Key, Capability: step.Capability, Field: field, Reason: taskplanner.AskMissing, Description: e.fieldDescription(step.Capability, field),
			Past: slices.Contains(step.Handoff.Past, field),
		})
	}
	def, _ := e.cfg.Catalog.Lookup(step.Capability)
	var first planCall // for the zone a date in the answer is read in
	if calls := planningCalls(st); len(calls) > 0 {
		if err := json.Unmarshal(calls[0].Input, &first); err != nil {
			return false, fmt.Errorf("engine: read the planning call of %s: %w", st.ID, err)
		}
	}
	payload, err := json.Marshal(struct {
		Ask    []taskplanner.Ask `json:"ask"`
		Zone   string            `json:"zone"`
		Schema map[string]any    `json:"schema,omitempty"`
		handedOver
	}{asks, first.Input.Zone, def.InputSchema, given})
	if err != nil {
		return false, fmt.Errorf("engine: encode the handoff of %s: %w", step.Key, err)
	}
	wait := handoffWaitID(st.ID, step.Key, st.PlanRevision)
	data := needsInputData(reaskEntries(asks, nil), nil)
	given.HandOver(data)
	key := handoffRoot + wait
	in, err := e.reportInput(st, key, st.Request.Text, "plan.needs_input", data)
	if err != nil {
		return false, err
	}
	err = e.decide(ctx, st, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, request, payload, asked, expires_at, task_key, version, responders)
			VALUES ($1, $2, $3, $4, 'INPUT', $5, $6, $7, now() + $8 * interval '1 second', $9, 1, $10::text[])`,
			wait, st.Account, st.Conversation, st.ID, taskplanner.RequestWithAnswers(st.Request.Text, st.Request.Answers), string(payload), st.Request.Asked+1,
			int64(step.Handoff.Within()/time.Second), step.Key, respondersOf(st.Request.Origin.Principal)); err != nil {
			return fmt.Errorf("engine: hand over %s: %w", step.Key, err)
		}
		return e.insertOp(ctx, tx, st, op{Key: key, Kind: "capability", Capability: ReportCapability, Input: in})
	})
	return e.afterReport(key, err)
}

// preparedFor are the facts that the steps before this one prepared for it: those of the steps it depends on directly (and of the branches
// of an alternative it depends on), so that neither the result of unrelated work, nor a draft that a change has replaced, nor what the
// prepared material was made from (a search behind a comparison, facts and guesses behind a draft) is handed over: the person is handed
// what they act on, and the message stays short. A step that depends on none is given all.
func preparedFor(p *taskplanner.Plan, step taskplanner.Step) func(fact string) bool {
	branches := map[string][]string{}
	for _, a := range p.Alternatives {
		branches[a.Key] = a.Branches
	}
	facts, seen := map[string]bool{}, map[string]bool{}
	deps := slices.Clone(step.DependsOn)
	for _, b := range step.Bindings {
		deps = append(deps, b.Step)
	}
	for i := 0; i < len(deps); i++ {
		deps = append(deps, branches[deps[i]]...)
		before, ok := planStep(p, deps[i])
		if !ok || seen[before.Key] {
			continue
		}
		seen[before.Key] = true
		for fact := range before.Produces {
			facts[fact] = true
		}
	}
	return func(fact string) bool { return len(seen) == 0 || facts[fact] }
}

// afterReport ends a decision that made the report key.
func (e *Engine) afterReport(key string, err error) (bool, error) {
	if h := e.cfg.Hooks.AfterIntent; err == nil && h != nil {
		err = h(key)
	}
	return err == nil, err
}

// remindHandoff reminds the person of the open question of the handoff step, when a reminder is due, and otherwise parks the run until the
// next one. Of reminders that were missed while no engine ran only the latest is made. A question that could not be told is handed over
// whole instead, with what was prepared.
func (e *Engine) remindHandoff(ctx context.Context, st *runState, step taskplanner.Step) (bool, error) {
	h := step.Handoff
	if h.RemindSeconds == 0 {
		return false, nil
	}
	wait, opened := st.InputWait[step.Key], st.InputUntil[step.Key].Add(-h.Within())
	due := h.RemindersDue(opened, st.Now)
	key := reminderRoot + wait + "/" + strconv.Itoa(due)
	if _, made := st.Ops[key]; due > 0 && !made {
		return e.remind(ctx, st, step.Key, key)
	}
	if due >= h.MaxReminders {
		return false, nil // the run sleeps until the answer, or until the question lapses
	}
	next := h.ReminderAt(opened, due+1)
	return false, e.fenceOnly(ctx, st, func(tx *sql.Tx) error {
		// One row for each run, written again for each reminder; resolveDueTimers closes it when it is due or no longer waited on.
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, status, request, payload, asked, expires_at)
			VALUES ($1, $2, $3, $4, 'TIMER', 'OPEN', '', '{}', 1, $5)
			ON CONFLICT (wait_id) DO UPDATE SET status = 'OPEN', resolution = '', expires_at = EXCLUDED.expires_at, updated_at = now()`,
			st.ID+"/timer/handoff", st.Account, st.Conversation, st.ID, next); err != nil {
			return fmt.Errorf("engine: write the timer of the next reminder of %s: %w", st.ID, err)
		}
		return nil
	})
}

// remind makes the report of one reminder: what is still open of the question, as it stands now.
func (e *Engine) remind(ctx context.Context, st *runState, step, key string) (bool, error) {
	made := false
	err := e.decide(ctx, st, func(tx *sql.Tx) error {
		o, err := e.openQuestion(ctx, tx, st, st.InputWait[step])
		if err != nil || o == nil {
			return err // it lapsed in the meantime: the next pass sees it
		}
		data := needsInputData(reaskEntries(o.Asks, nil), o.Kept())
		if st.InputUntold[step] {
			o.HandOver(data)
		} else {
			data["handoff"], data["reminder"], data["objective"] = true, true, o.Objective
		}
		in, err := e.reportInput(st, key, st.Request.Text, "plan.needs_input", data)
		if err != nil {
			return err
		}
		made = true
		return e.insertOp(ctx, tx, st, op{Key: key, Kind: "capability", Capability: ReportCapability, Input: in})
	})
	if err != nil || !made {
		return false, err
	}
	return e.afterReport(key, nil)
}

// staleReminder says that the Operation is a reminder that must not be sent any more: its question was answered, lapsed or closed since it
// was decided, or the person asked the work to wait. The run is held by one engine, and an answer or a pause is applied by that engine, so
// what the loaded state says holds when the reminder is sent.
func staleReminder(st *runState, key string) bool {
	rest, ok := strings.CutPrefix(key, reminderRoot)
	if !ok {
		return false
	}
	wait, _, _ := strings.Cut(rest, "/")
	for step, open := range st.InputWait {
		if open == wait {
			return st.Suspended || !st.InputUntil[step].After(st.Now)
		}
	}
	for _, a := range st.Approvals {
		if a.ID == wait {
			return st.Suspended || a.state() != taskplanner.ApprovalOpen || !a.ExpiresAt.After(st.Now)
		}
	}
	return true
}
