// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/goals"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
	"github.com/robotelos/robotelos/runtime/internal/obs"
)

// ErrNothingToChange is returned when the conversation has no run whose plan could be revised.
var ErrNothingToChange = errors.New("engine: no work is going on that could be changed")

// ReplanRequest is the wish of a person to change what is being worked on.
type ReplanRequest struct {
	AccountID      string
	ConversationID string
	TriggerEventID string // the message that said it; it names the command
	Words          string // what the person said
	// By is the principal that said it. Only the principal that started the run is taken (ErrNotYourWork).
	By string
	// RunID names the work the change is about. Empty: the only piece of work that could be changed; with several, ErrAmbiguous and nothing is
	// recorded.
	RunID string
	// Owner is the owner of the principal that said it (ADR 0065): the wish can be about the owner's work in any conversation. Zero: the
	// work of the conversation only.
	Owner Owner
}

// MaxPlanRevisions is how often the plan of one run may be revised: a run that keeps being changed is
// a new request, and the person is told so. Only revisions count: a plan that an answer filled, or in which the person changed a
// value, is the same plan with its values (robotelos/robotelos#1011).
const MaxPlanRevisions = 2

// ReplanReceipt says which command was recorded and for which run.
type ReplanReceipt struct {
	CommandID string
	RunID     string
	// Created is false when the same message had been recorded before.
	Created bool
}

// RequestReplan records the wish. It does not change a run: the engine, which owns the progress,
// decides whether the plan can be revised and how. The target is the run of the conversation that has a
// plan, is working, and is not already being stopped or changed. It connects as the application role,
// bound to the account by row level security.
func RequestReplan(ctx context.Context, db *sql.DB, r ReplanRequest) (ReplanReceipt, error) {
	if r.AccountID == "" || r.ConversationID == "" || r.TriggerEventID == "" || strings.TrimSpace(r.Words) == "" {
		return ReplanReceipt{}, errors.New("engine: a change needs account, conversation, message and words")
	}
	sum := sha256.Sum256([]byte("replan\x1f" + r.AccountID + "\x1f" + r.ConversationID + "\x1f" + r.TriggerEventID + runPart(r.RunID)))
	return recordChange(ctx, db, r.AccountID, r.ConversationID, "cmd_"+hex.EncodeToString(sum[:12]), "REPLAN", strings.TrimSpace(r.Words), "{}", &r.By, r.RunID, r.Owner)
}

// recordChange records a command that asks for the plan of the working run of the conversation to be
// changed, once: the same id is the same command. It connects as the application role.
func recordChange(ctx context.Context, db *sql.DB, account, conversation, id, kind, reason, payload string, asker *string, runID string, owner Owner) (ReplanReceipt, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return ReplanReceipt{}, fmt.Errorf("engine: begin the change: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, account); err != nil {
		return ReplanReceipt{}, fmt.Errorf("engine: set account: %w", err)
	}
	rec := ReplanReceipt{CommandID: id}
	err = tx.QueryRowContext(ctx, `SELECT run_id FROM robotelos_engine_commands WHERE command_id = $1`, id).Scan(&rec.RunID)
	switch {
	case err == nil:
		return rec, nil // asked before
	case !errors.Is(err, sql.ErrNoRows):
		return ReplanReceipt{}, fmt.Errorf("engine: look for the command %s: %w", id, err)
	}
	if kind == "FACT_CHANGED" {
		// A fact the world reports is about the conversation, not about a piece of work the person named: the work that has a plan.
		err = tx.QueryRowContext(ctx, `
			SELECT r.run_id FROM robotelos_engine_runs r
			 WHERE r.conversation_id = $1 AND r.status = 'RUNNING' AND r.plan IS NOT NULL
			   AND NOT EXISTS (SELECT 1 FROM robotelos_engine_commands c WHERE c.run_id = r.run_id AND c.status = 'PENDING' AND c.kind IN ('ABANDON', 'REPLAN', 'FACT_CHANGED'))
			 ORDER BY r.created_at DESC LIMIT 1`, conversation).Scan(&rec.RunID)
		if errors.Is(err, sql.ErrNoRows) {
			return ReplanReceipt{}, ErrNothingToChange
		}
		if err != nil {
			return ReplanReceipt{}, fmt.Errorf("engine: find the work of %s: %w", conversation, err)
		}
	} else {
		// The work the person's words can be about: a run that is going on, or stopped revisable, has a plan, and nobody has asked to stop or
		// to change already.
		item, err := resolveWork(ctx, tx, scope{account, conversation, owner}, runID, WorkItem.Amendable)
		switch {
		case errors.Is(err, sql.ErrNoRows), errors.Is(err, ErrNoSuchWork):
			return ReplanReceipt{}, ErrNothingToChange
		case err != nil:
			return ReplanReceipt{}, err
		}
		var pending bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM robotelos_engine_commands WHERE run_id = $1 AND status = 'PENDING' AND kind IN ('ABANDON', 'REPLAN', 'FACT_CHANGED'))`, item.RunID).Scan(&pending); err != nil {
			return ReplanReceipt{}, fmt.Errorf("engine: look for a pending change of %s: %w", item.RunID, err)
		}
		if pending {
			return ReplanReceipt{}, ErrNothingToChange
		}
		rec.RunID = item.RunID
	}
	// A person's command is taken only from the principal that started the run; a fact the world reports (asker nil) is not a
	// person's command.
	if asker != nil {
		if err := requireStarterOf(ctx, tx, rec.RunID, *asker); err != nil {
			return ReplanReceipt{}, err
		}
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind, reason, payload)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, id, account, conversation, rec.RunID, kind, reason, payload); err != nil {
		return ReplanReceipt{}, fmt.Errorf("engine: record the command %s: %w", id, err)
	}
	if err := tx.Commit(); err != nil {
		return ReplanReceipt{}, fmt.Errorf("engine: commit the change: %w", err)
	}
	rec.Created = true
	return rec, nil
}

// Work is the work of a conversation that is going on and could be changed.
type Work struct {
	RunID     string
	Objective string // what the goal is, in the words of the plan
}

// ---- the engine's side -----------------------------------------------------------

// replanCmd is a wish to change the plan that the engine has not decided on yet: the person's own
// (Kind REPLAN, with their words) or a change of a fact from a trusted source (Kind FACT_CHANGED).
type replanCmd struct {
	ID, Kind, Words string
	Fact            *factPayload // set for FACT_CHANGED
	// Revised is how often the plan of the run was revised before this wish: by the person's words or by a changed fact.
	Revised int
}

func (c replanCmd) factChanged() bool { return c.Kind == "FACT_CHANGED" }

func (e *Engine) loadReplan(ctx context.Context, st *runState) error {
	var c replanCmd
	var payload string
	err := e.cfg.DB.QueryRowContext(ctx, `
		SELECT command_id, kind, reason, payload::text,
		       (SELECT count(*) FROM robotelos_engine_commands d
		         WHERE d.run_id = $1 AND d.kind IN ('REPLAN', 'FACT_CHANGED') AND d.status = 'APPLIED' AND d.outcome = 'REVISED')
		  FROM robotelos_engine_commands
		 WHERE run_id = $1 AND kind IN ('REPLAN', 'FACT_CHANGED') AND status = 'PENDING' ORDER BY created_at LIMIT 1`, st.ID).
		Scan(&c.ID, &c.Kind, &c.Words, &payload, &c.Revised)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("engine: read the change of %s: %w", st.ID, err)
	}
	if c.factChanged() {
		var f factPayload
		if err := json.Unmarshal([]byte(payload), &f); err != nil || f.Fact == "" {
			return fmt.Errorf("engine: the change of a fact of %s cannot be read", st.ID)
		}
		c.Fact, c.Words = &f, f.Words()
	}
	st.Replan = &c
	return nil
}

// replanKey is the key prefix of the planning Operations of one change: the first revision of a run, asked for by the command cmd_x, is
// made with mr1/cmd_x/1, mr1/cmd_x/2, and so on. The command is part of the key because a change that was refused does not advance the
// revision: the next change is planned with calls of its own, not judged on the answers to the one before (issue #293).
func replanKey(st *runState) string {
	return "mr" + strconv.Itoa(st.PlanRevision) + "/" + st.Replan.ID + "/"
}

// refusedSteps are the steps a provider refused with evidence that nothing was done (outcome NOT_APPLIED, issue #46): the capability
// Operations of the run that failed with that code, in the order of their keys. A failure without evidence is not in the list: nothing
// says the same request would be refused again.
func refusedSteps(st *runState) []taskplanner.RefusedStep {
	var out []taskplanner.RefusedStep
	for _, o := range orderedOps(st) {
		if o.Kind == "capability" && strings.HasPrefix(o.Key, "c/") && o.State == steps.StateFailed && o.OutcomeCode == codeNotApplied {
			out = append(out, taskplanner.NewRefusedStep(o.Capability, o.Input))
		}
	}
	return out
}

func replanCalls(st *runState) []op {
	var out []op
	for n := 1; ; n++ {
		o, ok := st.Ops[replanKey(st)+strconv.Itoa(n)]
		if !ok {
			return out
		}
		out = append(out, o)
	}
}

// didNothing reports whether the Operation was refused or cancelled, or was never sent.
func (o op) didNothing() bool {
	return o.State == steps.StateFailed || o.State == steps.StateCancelled || (o.State == steps.StateAuthorized && o.Attempt == 0)
}

// keptSteps are the steps of the plan whose Operation took effect, or may have: they stay when the plan
// is revised.
func keptSteps(st *runState) []string {
	var kept []string
	for _, s := range st.Plan.Steps {
		if o, ok := st.Ops[opKeyFor(st.Plan, "cap:"+s.Key)]; ok && !o.didNothing() {
			kept = append(kept, s.Key)
		}
	}
	return kept
}

// sentSteps are the steps of the plan that have an Operation, whatever came of it: a revision does not send them again.
func sentSteps(st *runState) []string {
	var sent []string
	for _, s := range st.Plan.Steps {
		if _, ok := st.Ops[opKeyFor(st.Plan, "cap:"+s.Key)]; ok {
			sent = append(sent, s.Key)
		}
	}
	return sent
}

// changeScope says what the revision keeps. A change that the person asked for keeps what took effect, but not a search that found nothing
// (withoutEmpty).
// A change of a fact keeps that and also the steps nobody has sent that the change does not touch: they
// are told to the planner as unchanged, and what took effect on the changed fact is told as stale. A
// fact that no step produces is no change (taskplanner.ErrUnknownFact).
func changeScope(st *runState) (kept []string, stale, unchanged map[string]bool, err error) {
	effective := keptSteps(st)
	kept = slices.Clone(effective)
	if !st.Replan.factChanged() {
		kept, stale = withoutEmpty(st, kept)
		return kept, stale, nil, nil
	}
	inv, err := taskplanner.Invalidate(*st.Plan, []string{st.Replan.Fact.Fact})
	if err != nil {
		return nil, nil, nil, err
	}
	stale, unchanged = map[string]bool{}, map[string]bool{}
	for _, k := range inv.Invalidated {
		if slices.Contains(effective, k) {
			stale[k] = true
		}
	}
	for _, k := range inv.Retained {
		if !slices.Contains(effective, k) {
			unchanged[k] = true
			kept = append(kept, k)
		}
	}
	return kept, stale, unchanged, nil
}

// replanning revises the plan of the run, because the person changed what is wanted. The plan is made
// first, with the model told what is done and what the change is; only a plan that is valid is
// switched to, in one decision that also cancels what was never sent and closes the approval that
// waited. Until then the run goes on as it was, but sends nothing new: an Operation that is in flight
// is settled first. A change that cannot be planned is refused, and the person is told.
func (e *Engine) replanning(ctx context.Context, st *runState) (bool, error) {
	cmd := st.Replan
	// A revision that was stopped because it left out a promised outcome (decision A) is finished first, before anything else here can
	// refuse it: a crash between the two decisions must not lead to a second report (refuseReplan).
	if cmd.factChanged() {
		if rep, ok := st.Ops[droppedStopKey(cmd)]; ok {
			return e.finishDroppedStop(ctx, st, rep)
		}
	}
	goal, err := goals.Load(ctx, e.cfg.DB, st.GoalID)
	if err != nil {
		return false, err
	}
	if goal.Status != goals.Active {
		return true, e.refuseReplan(ctx, st, "ALREADY_DONE", "work.none", map[string]any{"reason": "ALREADY_DONE"})
	}
	if cmd.Revised >= MaxPlanRevisions {
		return true, e.refuseReplan(ctx, st, "TOO_MANY_CHANGES", "plan.unsupported", map[string]any{"reason": "the plan was changed as often as it can be"})
	}
	// What was sent comes back first, so that what the plan keeps is known.
	for _, o := range orderedOps(st) {
		if o.Kind == "capability" && strings.HasPrefix(o.Key, "c/") && (o.State == steps.StateDispatching || o.State == steps.StateUnknown || (o.State == steps.StateAuthorized && o.Attempt > 0)) {
			return true, e.advanceOp(ctx, st, o)
		}
	}
	kept, stale, unchanged, err := changeScope(st)
	if errors.Is(err, taskplanner.ErrUnknownFact) {
		return true, e.dismissChange(ctx, st, "UNKNOWN_FACT")
	}
	if err != nil {
		return false, err
	}
	calls := replanCalls(st)
	if len(calls) == 0 {
		call, err := e.planningCall(ctx, st)
		if err != nil {
			return false, err
		}
		for _, s := range st.Plan.Steps {
			if !slices.Contains(kept, s.Key) {
				continue
			}
			d := taskplanner.DoneStep{Key: s.Key, Capability: s.Capability, Input: e.shownInput(s.Capability, s.Input), Stale: stale[s.Key]}
			if unchanged[s.Key] {
				call.Input.Unchanged = append(call.Input.Unchanged, d)
			} else {
				call.Input.Done = append(call.Input.Done, d)
			}
		}
		if st.Request.Redo != nil {
			// The request names more than this run does: what else it asked for was done by the goals before and still stands.
			stands, err := e.stillStanding(ctx, st)
			if err != nil {
				return false, err
			}
			for _, s := range stands {
				if _, taken := planStep(st.Plan, s.step.Key); !taken {
					call.Input.Done = append(call.Input.Done, taskplanner.DoneStep{Key: s.step.Key, Capability: s.step.Capability, Input: s.shown})
				}
			}
		}
		call.Input.Change = cmd.Words
		if !cmd.factChanged() {
			// What was answered and changed since the request is part of what a step that is planned again has to keep.
			agreed, err := agreedSince(ctx, e.cfg.DB, st.ID)
			if err != nil {
				return false, err
			}
			call.Input.Request = taskplanner.RequestWithAnswers(call.Input.Request, agreed)
		}
		// Frozen into the first call and copied to every repair, so that a restart between the calls judges on the same list.
		call.Input.Refused = refusedSteps(st)
		in, err := json.Marshal(call)
		if err != nil {
			return false, fmt.Errorf("engine: encode the planning call of a revision: %w", err)
		}
		return true, e.createOp(ctx, st, op{Key: replanKey(st) + "1", Kind: "model", Capability: "planner", Input: in})
	}
	var first planCall
	if err := json.Unmarshal(calls[0].Input, &first); err != nil {
		return false, e.pause(ctx, st, "plan_unreadable", "the recorded planning call of a revision cannot be read: "+err.Error())
	}
	seen := frozenCatalog(first.Input.Catalog)
	when := taskplanner.When{Request: cmd.Words, Now: first.Input.Now, Zone: first.Input.Zone}
	if !cmd.factChanged() {
		when.Earlier = first.Input.Request
	}
	staleKeys := make([]string, 0, len(stale))
	for k := range stale {
		staleKeys = append(staleKeys, k)
	}
	sort.Strings(staleKeys)
	answers := make([]json.RawMessage, len(calls))
	for i, c := range calls {
		answers[i] = c.Result
	}
	for i, o := range calls {
		switch o.State {
		case steps.StateAuthorized, steps.StateDispatching, steps.StateUnknown:
			return true, e.advanceOp(ctx, st, o)
		case steps.StateFailed, steps.StateCancelled:
			if cmd.factChanged() {
				if dropped := taskplanner.RaisedDroppedOutcomes(answers[:i], seen, when, *st.Plan, kept, staleKeys); len(dropped) > 0 {
					return true, e.stopDroppedOutcome(ctx, st, dropped)
				}
			}
			return true, e.refuseReplan(ctx, st, "PLANNER_FAILED", "plan.unsupported", map[string]any{"reason": "the plan could not be changed"})
		}
	}
	var d taskplanner.Decision
	if cmd.factChanged() {
		// A revision nobody asked for must keep every outcome the goal still promises; the person's own may drop one.
		d = taskplanner.NextFactRevisionRefused(answers, seen, when, *st.Plan, kept, staleKeys, first.Input.Refused)
	} else {
		d = taskplanner.NextRevisionRefused(answers, seen, when, *st.Plan, kept, staleKeys, first.Input.Refused)
	}
	// After an outcome was left out, a revision that ends without a plan stops the run instead of leaving it going with the old plan.
	if d.Kind != taskplanner.DecidePlan && d.Kind != taskplanner.DecideAsk && cmd.factChanged() && len(d.Dropped) > 0 {
		return true, e.stopDroppedOutcome(ctx, st, d.Dropped)
	}
	switch d.Kind {
	case taskplanner.DecideAsk:
		next := first
		next.Input.Feedback = d.Feedback
		in, err := json.Marshal(next)
		if err != nil {
			return false, fmt.Errorf("engine: encode the planning call of a revision: %w", err)
		}
		return true, e.createOp(ctx, st, op{Key: replanKey(st) + strconv.Itoa(len(calls)+1), Kind: "model", Capability: "planner", Input: in})
	case taskplanner.DecidePlan:
		plan, err := e.admitReadingAgain(ctx, st, e.withRefresh(ctx, st, d.Proposal))
		if errors.Is(err, errNoRuling) {
			return false, err
		}
		if err != nil {
			if cmd.factChanged() && len(d.Dropped) > 0 {
				return true, e.stopDroppedOutcome(ctx, st, d.Dropped)
			}
			return true, e.refuseReplan(ctx, st, "NOT_ALLOWED", "plan.unsupported", map[string]any{"reason": "the plan could not be changed"})
		}
		said := cmd.Words
		if cmd.factChanged() {
			said = "" // code wrote the words of a changed fact
		}
		if plan, err = plan.WithEndings(e.cfg.Catalog, st.Plan, keptSteps(st), said); err != nil {
			return false, fmt.Errorf("engine: %w", err)
		}
		if !cmd.factChanged() {
			// What the person's change books beside a booking that took effect waits for their yes (robotelos/robotelos#1010). A changed
			// fact made the earlier booking stale, and booking again is what its revision is for.
			if plan, err = plan.WithBeside(e.cfg.Catalog, keptSteps(st), sentSteps(st)); err != nil {
				return false, fmt.Errorf("engine: %w", err)
			}
		}
		return true, e.applyReplan(ctx, st, goal, plan, withRestated(st, plan, d.Revision), d.Dropped)
	case taskplanner.DecideUnsupported:
		return true, e.refuseReplan(ctx, st, "UNSUPPORTED", "plan.unsupported", map[string]any{"reason": d.Reason})
	}
	return true, e.refuseReplan(ctx, st, "NOT_PLANNED", "plan.unsupported", map[string]any{"reason": "the plan could not be changed"})
}

// refuseReplan ends the wish without changing the plan, and tells the person why: the run goes on as
// it was.
func (e *Engine) refuseReplan(ctx context.Context, st *runState, outcome, factKind string, data map[string]any) error {
	key := "r/replan/" + st.Replan.ID
	said := st.Replan.Words
	if st.Replan.factChanged() {
		said = st.Request.Text // nobody said the change: the person is answered in the words of their request
	}
	in, err := e.reportInput(st, key, said, factKind, data)
	if err != nil {
		return err
	}
	err = e.decide(ctx, st, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `
			UPDATE robotelos_engine_commands SET status = 'REJECTED', outcome = $2, updated_at = now() WHERE command_id = $1`, st.Replan.ID, outcome); err != nil {
			return fmt.Errorf("engine: refuse the command %s: %w", st.Replan.ID, err)
		}
		return e.insertOp(ctx, tx, st, op{Key: key, Kind: "capability", Capability: ReportCapability, Input: in})
	})
	if err == nil {
		e.tel.replan(ctx, "rejected", st.Replan.kindLabel())
		event(ctx, "robotelos.command.applied", obs.KeyKind.String(st.Replan.kindLabel()), obs.KeyOutcome.String("rejected"))
	}
	return err
}

// kindLabel is what caused the change, for telemetry: a closed set.
func (c replanCmd) kindLabel() string {
	if c.factChanged() {
		return "fact_changed"
	}
	return "replan"
}

// dismissChange ends a change that cannot affect the plan, without telling the person: a source
// named something the plan does not rest on, which is not their business.
func (e *Engine) dismissChange(ctx context.Context, st *runState, outcome string) error {
	err := e.decide(ctx, st, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `
			UPDATE robotelos_engine_commands SET status = 'REJECTED', outcome = $2, updated_at = now() WHERE command_id = $1`, st.Replan.ID, outcome); err != nil {
			return fmt.Errorf("engine: dismiss the command %s: %w", st.Replan.ID, err)
		}
		return nil
	})
	if err == nil {
		e.tel.replan(ctx, "dismissed", st.Replan.kindLabel())
		event(ctx, "robotelos.command.applied", obs.KeyKind.String(st.Replan.kindLabel()), obs.KeyOutcome.String("dismissed"))
	}
	return err
}

// withRestated is the revision with the steps that stay by name and end another thing now, or may (taskplanner.Step.Said), among those that
// are cancelled: what was asked or planned for them is not for the step any more.
func withRestated(st *runState, plan taskplanner.Plan, rev taskplanner.Revision) taskplanner.Revision {
	for _, s := range plan.Steps {
		if before, ok := planStep(st.Plan, s.Key); ok && before.Said != s.Said && !slices.Contains(rev.Cancelled, s.Key) {
			rev.Cancelled = append(slices.Clone(rev.Cancelled), s.Key)
		}
	}
	return rev
}

// carryOpKeys keeps the Operations of the steps that stay as they were although the revision pinned their capability anew, which would
// give them another name (taskplanner.StepIdentity). A step whose Operation was sent, or may have been, keeps its name, so that it is
// not sent again. The Operation of a step that was never sent is returned to be cancelled, so that it is not sent with the old pin. The
// revised plan is compiled without the names carried before, so this holds for every revision. kept are the steps that the revision keeps.
func carryOpKeys(st *runState, plan taskplanner.Plan, kept []string) (taskplanner.Plan, []string, error) {
	var unsent []string
	out := plan
	empty := emptySearches(st)
	for _, s := range plan.Steps {
		if name := opKeyFor(&plan, "cap:"+s.Key); empty[s.Key] && !slices.Contains(kept, s.Key) {
			// The same search was asked for again: it looks again, under a name of its own.
			if _, sent := st.Ops[name]; sent {
				var err error
				if out, err = out.WithStepOpKey(s.Key, againName(name, st.PlanRevision+1)); err != nil {
					return taskplanner.Plan{}, nil, fmt.Errorf("engine: name the search %s anew: %w", s.Key, err)
				}
			}
			continue
		}
		before, ok := planStep(st.Plan, s.Key)
		// With no plan around them, the identities compare the key, the capability and the input alone.
		if !ok || taskplanner.StepIdentity(taskplanner.Plan{}, before) != taskplanner.StepIdentity(taskplanner.Plan{}, s) {
			continue
		}
		old := opKeyFor(st.Plan, "cap:"+s.Key)
		o, exists := st.Ops[old]
		switch {
		case !exists || o.State == steps.StateCancelled || old == opKeyFor(&plan, "cap:"+s.Key):
		case o.State == steps.StateAuthorized && o.Attempt == 0:
			unsent = append(unsent, old)
		default:
			var err error
			if out, err = out.WithStepOpKey(s.Key, old); err != nil {
				return taskplanner.Plan{}, nil, fmt.Errorf("engine: keep the operation of step %s: %w", s.Key, err)
			}
		}
	}
	return out, unsent, nil
}

// applyReplan switches the run to the revised plan, in one decision: the plan that is replaced is kept,
// what was never sent is cancelled, the approval that waited is closed, the criteria of the Goal are the
// ones the new plan promises, and the command is done. The Goal stays the same Goal.
func (e *Engine) applyReplan(ctx context.Context, st *runState, goal goals.Goal, plan taskplanner.Plan, rev taskplanner.Revision, dropped []taskplanner.Issue) error {
	criteria := criteriaOf(st, plan)
	revised, evs, err := goal.ReviseCriteria(criteria, time.Now().UTC())
	if !st.Replan.factChanged() && rev.Statement != "" && rev.Statement != goal.Objective {
		// The person changed what they want: the goal is told in the words of the change from now on (robotelos/robotelos#1013). A fact
		// that changed leaves what they want as it is.
		revised, evs, err = goal.Restate(rev.Statement, criteria, time.Now().UTC())
	}
	if err != nil {
		if st.Replan.factChanged() && len(dropped) > 0 {
			return e.stopDroppedOutcome(ctx, st, dropped)
		}
		return e.refuseReplan(ctx, st, "GOAL_REFUSED", "plan.unsupported", map[string]any{"reason": "the plan could not be changed"})
	}
	oldPlan, err := json.Marshal(st.Plan)
	if err != nil {
		return fmt.Errorf("engine: encode the plan that is replaced: %w", err)
	}
	// cancel starts with the never-sent Operations of kept steps that the revision pinned anew.
	plan, cancel, err := carryOpKeys(st, plan, rev.Kept)
	if err != nil {
		return err
	}
	newPlan, err := json.Marshal(plan)
	if err != nil {
		return fmt.Errorf("engine: encode the revised plan: %w", err)
	}
	// What was planned and never sent, and the question that asked for it, is not done any more.
	awaits := []string{}
	for _, key := range rev.Cancelled {
		cancel = append(cancel, opKeyFor(st.Plan, "cap:"+key))
		for n := range st.Approvals["await:"+key].Asked {
			cancel = append(cancel, approvalReportKey(key, n))
		}
		awaits = append(awaits, "await:"+key)
	}
	gone, err := json.Marshal(rev.Cancelled)
	if err != nil {
		return fmt.Errorf("engine: encode the steps that go: %w", err)
	}
	awaitsJSON, err := json.Marshal(awaits)
	if err != nil {
		return fmt.Errorf("engine: encode the steps that go: %w", err)
	}
	reason := "the person changed it"
	var report *op
	if st.Replan.factChanged() {
		reason = "a fact changed"
		// The person is told that the plan changed and why, in what the source said it is: not in numbers
		// of steps. The report is an Operation of the run, one per change.
		key := "r/revised/" + st.Replan.ID
		in, err := e.reportInput(st, key, st.Request.Text, "work.revised", map[string]any{"objective": plan.Goal.Statement, "reason": "FACT"})
		if err != nil {
			return err
		}
		report = &op{Key: key, Kind: "capability", Capability: ReportCapability, Input: in}
	}
	err = e.decide(ctx, st, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO robotelos_engine_plan_revisions (run_id, revision, account_id, plan, reason) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (run_id, revision) DO NOTHING`, st.ID, st.PlanRevision, st.Account, string(oldPlan), reason); err != nil {
			return fmt.Errorf("engine: keep the plan that is replaced: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE robotelos_engine_runs SET plan = $2, plan_revision = $3 WHERE run_id = $1`, st.ID, string(newPlan), st.PlanRevision+1); err != nil {
			return fmt.Errorf("engine: switch to the revised plan: %w", err)
		}
		for _, k := range cancel {
			if _, err := tx.ExecContext(ctx, `
				UPDATE robotelos_engine_operations SET state = 'CANCELLED', updated_at = now()
				 WHERE run_id = $1 AND op_key = $2 AND state = 'AUTHORIZED' AND attempt = 0`, st.ID, k); err != nil {
				return fmt.Errorf("engine: cancel what was never sent: %w", err)
			}
		}
		// Only the questions of steps that go are closed: a step that stays keeps its yes to ask for.
		if _, err := tx.ExecContext(ctx, `
			UPDATE robotelos_engine_waits SET status = 'CANCELLED', resolution = $3, updated_at = now()
			 WHERE run_id = $1 AND kind = 'APPROVAL' AND status = 'OPEN' AND node_key IN (SELECT jsonb_array_elements_text($2::jsonb))`, st.ID, string(awaitsJSON), resolutionPlanChanged); err != nil {
			return fmt.Errorf("engine: close the approval of the plan that is replaced: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE robotelos_engine_waits SET status = 'CANCELLED', resolution = $3, untold_since = NULL, updated_at = now()
			 WHERE run_id = $1 AND kind = 'INPUT' AND status = 'OPEN' AND jsonb_typeof($2::jsonb) = 'array' AND task_key IN (SELECT jsonb_array_elements_text($2::jsonb))`,
			st.ID, string(gone), resolutionPlanChanged); err != nil {
			return fmt.Errorf("engine: close the questions of the plan that is replaced: %w", err)
		}
		if st.Replan.factChanged() {
			if err := recordChangedFact(ctx, tx, st); err != nil {
				return err
			}
		}
		if report != nil {
			if err := e.insertOp(ctx, tx, st, *report); err != nil {
				return err
			}
		}
		if err := goals.Save(ctx, tx, revised, goal.Revision, evs); err != nil {
			return fmt.Errorf("engine: revise the criteria of the goal: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE robotelos_engine_commands SET status = 'APPLIED', outcome = 'REVISED', updated_at = now() WHERE command_id = $1`, st.Replan.ID); err != nil {
			return fmt.Errorf("engine: apply the command %s: %w", st.Replan.ID, err)
		}
		return nil
	})
	if err == nil {
		e.tel.replan(ctx, "applied", st.Replan.kindLabel())
		event(ctx, "robotelos.plan.revised",
			obs.KeyKept.Int(len(rev.Kept)), obs.KeyCancelled.Int(len(rev.Cancelled)), obs.KeyAdded.Int(len(rev.Added)))
	}
	return err
}
