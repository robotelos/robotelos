// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/goals"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/prompts"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
	"github.com/robotelos/robotelos/runtime/internal/obs"
)

// planCall is the input of a planning Operation. It is frozen when the Operation is
// created: what the model is shown, the time and the zone are recorded with it, so that a
// restart asks the same question and a recorded call can be read later.
type planCall struct {
	Kind          string                    `json:"kind"`
	PromptVersion string                    `json:"promptVersion"`
	CatalogDigest string                    `json:"catalogDigest"`
	Input         taskplanner.PlanningInput `json:"input"`
}

// Keys of the Operations that tell the person why there is no plan.
const (
	reportNeedsInput   = "r/plan/needs_input"
	reportUnsupported  = "r/plan/unsupported"
	reportNotice       = "r/plan/notice"   // a standing goal tells the person that a slot was skipped, or that the goal stopped
	reportBlocked      = "r/plan/blocked"  // the person was asked as often as allowed and still did not give the values
	reportStanding     = "r/plan/standing" // a standing schedule was set up: the person is told what, when and until when
	planningKeyPrefix  = "m"
	planningReportRoot = "r/plan/"
)

// ---- planning -----------------------------------------------------------------

// planning asks the model for a plan with the Operations m1, m2, ... and decides from their
// answers (taskplanner.NextPlanning): ask again with the faults, take the plan, tell the
// person which value is missing or that nothing can do it, or stop. A plan is admitted,
// compiled and turned into the Goal in one decision.
func (e *Engine) planning(ctx context.Context, st *runState) (bool, error) {
	if done, err := e.finishPlanless(ctx, st); done || err != nil {
		return done, err
	}
	if n := st.Request.Notice; n != nil {
		rep, made := st.Ops[reportNotice]
		switch {
		case !made:
			if n.Telling != nil {
				fact, err := e.tellingFact(ctx, st, *n.Telling)
				if err != nil {
					return true, err
				}
				return true, e.reportAlone(ctx, st, reportNotice, fact)
			}
			data := map[string]any{"objective": st.Request.Text, "reason": n.Reason, "code": n.Reason, "effects": []any{}, "uncertain": []any{}}
			return true, e.reportPlanless(ctx, st, reportNotice, narratorFact("work.stopped", data))
		case rep.State == steps.StateAuthorized || rep.State == steps.StateDispatching || rep.State == steps.StateUnknown:
			return true, e.advanceOp(ctx, st, rep)
		}
		// A notice is best effort: a run that cannot post it ends, so that it does not hold one of the open places of the conversation.
		err := e.decide(ctx, st, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, `UPDATE robotelos_engine_runs SET status = 'COMPLETED', wake_at = NULL WHERE run_id = $1`, st.ID); err != nil {
				return fmt.Errorf("engine: complete %s: %w", st.ID, err)
			}
			return nil
		})
		if err == nil {
			e.runEnded(ctx, st, "completed")
		}
		return true, err
	}
	if st.Request.Press != nil {
		return e.pressed(ctx, st)
	}
	if st.Request.Cancel != nil {
		return e.cancelPlan(ctx, st)
	}
	if st.Request.Redo != nil {
		return e.redo(ctx, st)
	}
	calls := planningCalls(st)
	if len(calls) == 0 {
		allowed, err := e.plannableCatalog(ctx, st)
		if err != nil {
			return false, err
		}
		// With many capabilities the model first chooses from an index of one line each, and the planning call holds the contracts of what it
		// chose and of what their typed inputs need, and nothing else (DESIGN-HTP-METHODS.md 3.4).
		if taskplanner.NeedsSelection(allowed) {
			held, again, narrowed, err := e.selection(ctx, st, allowed)
			if held || err != nil {
				return again, err
			}
			allowed = narrowed
		}
		in, err := e.planningInputFor(ctx, st, allowed)
		if err != nil {
			return false, err
		}
		return true, e.createPlanningOp(ctx, st, 1, in)
	}
	// Every call is SUCCEEDED here: the other states were handled before.
	answers := make([]json.RawMessage, len(calls))
	for i, c := range calls {
		answers[i] = c.Result
	}
	var first planCall
	if err := json.Unmarshal(calls[0].Input, &first); err != nil {
		return e.stop(ctx, st, "plan_unreadable", "the recorded planning call cannot be read: "+err.Error(), stopInternal)
	}
	// Decide on the catalog the model was shown, not on today's.
	seen := frozenCatalog(first.Input.Catalog)
	when := taskplanner.When{Request: first.Input.Request, Now: first.Input.Now, Zone: first.Input.Zone, Answers: first.Input.Answers}
	d := taskplanner.NextPlanningFor(answers, seen, when)

	switch d.Kind {
	case taskplanner.DecideAsk:
		e.tel.planRejected(ctx, d.Feedback)
		next := first
		next.Input.Feedback = d.Feedback
		in, err := json.Marshal(next)
		if err != nil {
			return false, fmt.Errorf("engine: encode the planning call: %w", err)
		}
		return true, e.createPlanningOp(ctx, st, len(calls)+1, in)
	case taskplanner.DecideClarify:
		data := needsInput(d, seen)
		// Asking is bounded: after enough questions the person is told that the run cannot
		// go on, and no new question is opened.
		if ix := taskplanner.NextInteraction(d.Asks, st.Request.Asked, e.cfg.MaxAsks); ix.Kind == taskplanner.InteractionBlocked || (len(d.Asks) == 0 && st.Request.Asked >= e.maxAsks()) {
			return true, e.reportPlanless(ctx, st, reportBlocked, narratorFact("plan.blocked", data))
		}
		undated := d
		if d.Undated != nil {
			d = *d.Undated
		}
		if d.FromSlots && len(d.Proposal.Steps) > 0 {
			// What a step is for is asked before there is a plan, together with the first values that nobody gave. A guess is not asked here:
			// the answer is planned anew, and a plain yes would leave it a guess. The step waits for it in the next plan.
			held, which, err := e.references(ctx, st, d, first.Input)
			if held || err != nil {
				return true, err
			}
			if len(which) > 0 {
				some := d
				some.Asks = slices.DeleteFunc(firstRoundAsks(e.unlessTaken(st, d.Asks)), func(a taskplanner.Ask) bool { return a.Reason == taskplanner.AskConfirm })
				return true, e.reportPlanless(ctx, st, reportNeedsInput, narratorFact("plan.needs_input", askingWhich(needsInput(some, seen), which)))
			}
			d, taken, err := e.takeOver(st, d)
			if err != nil {
				return false, err
			}
			if lacksDay(undated, d) {
				return true, e.reportPlanless(ctx, st, reportNeedsInput, narratorFact("plan.needs_input", data))
			}
			if len(d.Asks) == 0 {
				return e.adoptProposal(ctx, st, d.Proposal, taken)
			}
			// The plan is good except for values the person has to give: adopt it, and let each step that lacks a
			// value wait for it, instead of throwing the plan away and asking before there is one.
			plan, err := e.admit(ctx, st, d.Proposal)
			if errors.Is(err, errNoRuling) {
				return false, err
			}
			if err != nil {
				if errors.Is(err, taskplanner.ErrNotAuthorized) {
					return e.stop(ctx, st, "not_authorized", "the account may not use a capability of the plan: "+err.Error(), stopNotAllowed)
				}
				return e.stop(ctx, st, "plan_refused", "the plan was refused: "+err.Error(), stopInternal)
			}
			if plan, err = confirmTaken(plan, taken); err != nil {
				return e.stop(ctx, st, "plan_refused", "the plan could not be marked: "+err.Error(), stopInternal)
			}
			// The plan says which steps wait and for which values, so that the tree holds them back: what may not be sent is decided in
			// the plan, not beside it.
			open := map[string][]string{}
			for _, a := range d.Asks {
				if a.Step != "" {
					open[a.Step] = append(open[a.Step], a.Field)
				}
			}
			for step, fields := range open {
				if plan, err = plan.WithOpen(step, fields); err != nil {
					return e.stop(ctx, st, "plan_refused", "the plan could not be marked: "+err.Error(), stopInternal)
				}
			}
			usual, err := e.inputTTL(ctx, st)
			if err != nil {
				return false, err
			}
			lives := map[string]time.Duration{}
			for _, s := range plan.Steps {
				if len(s.Open) == 0 {
					continue
				}
				if lives[s.Key], err = e.questionLife(ctx, st, s, s.Input, e.cfg.InputTTL, DefaultInputTTL); err != nil {
					return false, err
				}
			}
			return e.adoptWith(ctx, st, plan, func(tx *sql.Tx) error {
				// The person is told the first round; the steps of the later rounds wait as well, and are told in their turn.
				first := d
				first.Asks = firstRoundAsks(d.Asks)
				return e.openTaskInputs(ctx, tx, st, d.Asks, needsInput(first, seen), when, answers[len(answers)-1], usual, lives)
			})
		}
		return true, e.reportPlanless(ctx, st, reportNeedsInput, narratorFact("plan.needs_input", data))
	case taskplanner.DecideUnsupported:
		return true, e.reportPlanless(ctx, st, reportUnsupported, narratorFact("plan.unsupported", map[string]any{"reason": d.Reason}))
	case taskplanner.DecideStanding:
		// A round cannot set up a schedule at all (standUp), so it is not asked about the rhythm of one.
		if d.Standing.NeedsRhythm() && st.Request.Slot == nil {
			if held, again, err := e.otherRhythm(ctx, st, first.Input.Request); held || err != nil {
				return again, err
			}
		}
		return true, e.standUp(ctx, st, *d.Standing)
	case taskplanner.DecidePlan, taskplanner.DecideLegacy:
		held, which, err := e.references(ctx, st, d, first.Input)
		if held || err != nil {
			return true, err
		}
		if len(which) > 0 {
			return true, e.reportPlanless(ctx, st, reportNeedsInput, narratorFact("plan.needs_input", askingWhich(map[string]any{}, which)))
		}
		d, taken, err := e.takeOver(st, d)
		if err != nil {
			return false, err
		}
		return e.adoptProposal(ctx, st, d.Proposal, taken)
	}
	return e.stop(ctx, st, "planning_stopped", d.Reason, stopInternal)
}

// planningInput builds the first planning call. The catalog holds only what the account may
// use: the model cannot propose what it is not shown, and a refusal at admission is rare.
func (e *Engine) planningInputFor(ctx context.Context, st *runState, allowed []taskplanner.CapabilityDef) (json.RawMessage, error) {
	call, err := e.planningCallFor(ctx, st, allowed)
	if err != nil {
		return nil, err
	}
	in, err := json.Marshal(call)
	if err != nil {
		return nil, fmt.Errorf("engine: encode the planning call: %w", err)
	}
	return in, nil
}

// planningCall is what the model is asked, before it is frozen into an Operation.
func (e *Engine) planningCall(ctx context.Context, st *runState) (planCall, error) {
	allowed, err := e.plannableCatalog(ctx, st)
	if err != nil {
		return planCall{}, err
	}
	return e.planningCallFor(ctx, st, allowed)
}

// plannableCatalog is what the planner's model is shown: what the account may use, without what only the engine plans
// (taskplanner.CapabilityDef.EngineOnly). The model cannot propose what it is not shown.
func (e *Engine) plannableCatalog(ctx context.Context, st *runState) ([]taskplanner.CapabilityDef, error) {
	allowed, err := e.allowedCatalog(ctx, st)
	return slices.DeleteFunc(allowed, func(d taskplanner.CapabilityDef) bool { return d.EngineOnly }), err
}

// allowedCatalog is the capabilities the account may use.
func (e *Engine) allowedCatalog(ctx context.Context, st *runState) ([]taskplanner.CapabilityDef, error) {
	var allowed []taskplanner.CapabilityDef
	for _, d := range e.cfg.Catalog.List() {
		// A tool-carried capability is offered only if the release of the run pins it (ADR 0058 decision 1): runPolicy refuses it otherwise.
		_, err := runPolicy{e: e, st: st}.Authorize(ctx, taskplanner.Question{Account: st.Account, Capability: d.ID, Class: d.Kind})
		switch {
		case err == nil:
			allowed = append(allowed, d)
		case errors.Is(err, taskplanner.ErrNotAuthorized):
		default:
			return nil, fmt.Errorf("engine: ask the policy about %s: %w", d.ID, err)
		}
	}
	return allowed, nil
}

// admit admits a proposal as the plan of the run: every plan of the engine, a first one, a changed one and that of a press, passes here.
// In a run that nobody started each step with an effect waits for the person's yes (taskplanner.Plan.Unattended); an allowance may give
// it in advance (coverByAllowance).
func (e *Engine) admit(ctx context.Context, st *runState, p taskplanner.Proposal) (taskplanner.Plan, error) {
	plan, err := taskplanner.Admit(ctx, st.Account, p, e.cfg.Catalog, runPolicy{e: e, st: st})
	if err != nil {
		return plan, err
	}
	if st.Request.unattended() {
		if plan, err = plan.Unattended(e.cfg.Catalog); err != nil {
			return plan, fmt.Errorf("engine: %w", err)
		}
	}
	if st.Replan != nil {
		return plan, nil // marked with what the change keeps (replanning)
	}
	if plan, err = plan.WithEndings(e.cfg.Catalog, nil, nil, ""); err != nil {
		return plan, fmt.Errorf("engine: %w", err)
	}
	return plan, nil
}

// planningCallFor is the planning call over the given capabilities.
func (e *Engine) planningCallFor(_ context.Context, st *runState, allowed []taskplanner.CapabilityDef) (planCall, error) {
	digest, err := taskplanner.CatalogDigest(allowed)
	if err != nil {
		return planCall{}, fmt.Errorf("engine: %w", err)
	}
	return planCall{
		Kind: "plan", PromptVersion: prompts.Planner().Ref(), CatalogDigest: digest,
		Input: taskplanner.PlanningInput{Catalog: allowed, Now: e.now().UTC(), Zone: e.zone(), Request: taskplanner.RequestWithAnswers(st.Request.Text, st.Request.Answers), Answers: st.Request.Answers},
	}, nil
}

func (e *Engine) createPlanningOp(ctx context.Context, st *runState, n int, in json.RawMessage) error {
	return e.createOp(ctx, st, op{Key: planningKeyPrefix + strconv.Itoa(n), Kind: "model", Capability: "planner", Input: in})
}

// planningCalls returns the planning Operations in numeric order (m2 before m10).
func planningCalls(st *runState) []op {
	var out []op
	for n := 1; ; n++ {
		o, ok := st.Ops[planningKeyPrefix+strconv.Itoa(n)]
		if !ok {
			return out
		}
		out = append(out, o)
	}
}

// frozenCatalog is the catalog a planning call was made with, as recorded.
type frozenCatalog []taskplanner.CapabilityDef

// Lookup implements taskplanner.Catalog.
func (c frozenCatalog) Lookup(id string) (taskplanner.CapabilityDef, bool) {
	for _, d := range c {
		if d.ID == id {
			return d, true
		}
	}
	return taskplanner.CapabilityDef{}, false
}

// List implements taskplanner.Catalog.
func (c frozenCatalog) List() []taskplanner.CapabilityDef { return []taskplanner.CapabilityDef(c) }

// adopt turns an admitted plan into the Goal and records both, in one decision.
func (e *Engine) adopt(ctx context.Context, st *runState, plan taskplanner.Plan) (bool, error) {
	return e.adoptWith(ctx, st, plan, nil)
}

// adoptWith is adopt that also makes what else belongs to the same decision, such as the input obligations of steps that
// lack a value: the Goal, the plan and those obligations exist together or not at all.
func (e *Engine) adoptWith(ctx context.Context, st *runState, plan taskplanner.Plan, also func(tx *sql.Tx) error) (bool, error) {
	now := time.Now().UTC()
	goalID := "goal_" + strings.TrimPrefix(st.ID, "run_")
	g, evs, err := goals.Propose(goals.ProposeInput{
		ID: goalID, AccountID: st.Account, ConversationID: st.Conversation,
		Objective: plan.Goal.Statement, Criteria: criteriaOf(st, plan), Follows: st.Request.Follows, Owner: OwnerOf(st.Request), Now: now,
	})
	if err != nil {
		return e.stop(ctx, st, "goal_refused", "the goal was refused: "+err.Error(), stopInternal)
	}
	proposed := g
	g, evs2, err := g.Activate(now)
	if err != nil {
		return false, fmt.Errorf("engine: activate the goal: %w", err)
	}
	planJSON, err := json.Marshal(plan)
	if err != nil {
		return false, fmt.Errorf("engine: encode plan: %w", err)
	}
	err = e.decide(ctx, st, func(tx *sql.Tx) error {
		if err := goals.Insert(ctx, tx, proposed, evs); err != nil {
			return fmt.Errorf("engine: insert the goal: %w", err)
		}
		if err := goals.Save(ctx, tx, g, proposed.Revision, evs2); err != nil {
			return fmt.Errorf("engine: save the goal: %w", err)
		}
		_, err := tx.ExecContext(ctx, `UPDATE robotelos_engine_runs SET goal_id = $2, plan = $3, wake_at = now() WHERE run_id = $1`,
			st.ID, g.ID, string(planJSON))
		if err != nil {
			return fmt.Errorf("engine: record the goal and plan: %w", err)
		}
		if also != nil {
			return also(tx)
		}
		return nil
	})
	if err == nil {
		edges := 0
		for _, s := range plan.Steps {
			edges += len(s.DependsOn)
		}
		event(ctx, "robotelos.plan.adopted", obs.KeyPlanSteps.Int(len(plan.Steps)), obs.KeyPlanEdges.Int(edges))
	}
	return true, err
}

// ---- no plan -----------------------------------------------------------------

func narratorFact(kind string, data map[string]any) map[string]any {
	return map[string]any{"id": "f2", "kind": kind, "data": data}
}

// reportPlanless tells the person why there is no plan: the question about a missing
// value, or that nothing available can do it. It is an Operation like the report of an
// achieved Goal; no text is written here, the message is written from the fact when it is
// posted.
func (e *Engine) reportPlanless(ctx context.Context, st *runState, key string, fact map[string]any) error {
	in, err := planlessReportInput(st, key, fact)
	if err != nil {
		return err
	}
	return e.createOp(ctx, st, op{Key: key, Kind: "capability", Capability: ReportCapability, Input: in})
}

// reportAlone is reportPlanless without the request as a message of the person: nobody said anything now, so the message is written from
// the fact alone and cannot pass for a reply to words of long ago.
func (e *Engine) reportAlone(ctx context.Context, st *runState, key string, fact map[string]any) error {
	sum := sha256.Sum256([]byte(st.ID + "/" + key))
	in, err := json.Marshal(map[string]any{
		"conversation_id": st.Conversation, "agent_id": st.Request.AgentID,
		"event_id": "evt_" + hex.EncodeToString(sum[:12]), "facts": []map[string]any{fact},
	})
	if err != nil {
		return fmt.Errorf("engine: encode the report: %w", err)
	}
	return e.createOp(ctx, st, op{Key: key, Kind: "capability", Capability: ReportCapability, Input: in})
}

// planlessReportInput is the input of the report Operation of key: the request and the fact that says why the person is told.
func planlessReportInput(st *runState, key string, fact map[string]any) (json.RawMessage, error) {
	sum := sha256.Sum256([]byte(st.ID + "/" + key))
	if data, ok := fact["data"].(map[string]any); ok {
		fact = maps.Clone(fact)
		fact["data"] = st.Affected.addTo(data)
	}
	in, err := json.Marshal(map[string]any{
		"conversation_id": st.Conversation, "agent_id": st.Request.AgentID,
		"event_id": "evt_" + hex.EncodeToString(sum[:12]),
		"facts": []map[string]any{
			{"id": "f1", "kind": "user.message", "data": map[string]any{"text": st.Request.Text}}, fact,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("engine: encode the report: %w", err)
	}
	return in, nil
}

// finishPlanless completes a run whose report of "no plan" has been posted: the run did what
// it could, and the person's next message is a new request.
func (e *Engine) finishPlanless(ctx context.Context, st *runState) (bool, error) {
	for key, o := range st.Ops {
		if !strings.HasPrefix(key, planningReportRoot) || o.State != steps.StateSucceeded {
			continue
		}
		var usual time.Duration
		if key == reportNeedsInput {
			var err error
			if usual, err = e.inputTTL(ctx, st); err != nil {
				return false, err
			}
		}
		var offers []Request
		if key == reportUnsupported { // what was undone cannot be done again (redo)
			var err error
			if offers, err = e.wentWith(ctx, st); err != nil {
				return false, err
			}
		}
		err := e.decide(ctx, st, func(tx *sql.Tx) error {
			// A question stays open: the run is done, and the answer is a new run.
			if key == reportNeedsInput {
				if err := e.openInputWait(ctx, tx, st, askedPayload(o.Input), usual); err != nil {
					return err
				}
			}
			_, err := tx.ExecContext(ctx, `UPDATE robotelos_engine_runs SET status = 'COMPLETED', wake_at = NULL WHERE run_id = $1`, st.ID)
			if err != nil {
				return fmt.Errorf("engine: complete run %s: %w", st.ID, err)
			}
			return askLater(ctx, tx, offers)
		})
		if err == nil {
			e.runEnded(ctx, st, "completed")
			if key == reportNeedsInput {
				e.tel.wait(ctx, "input", "opened")
			}
		}
		return true, err
	}
	return false, nil
}

// askedPayload is the data of the plan.needs_input fact of a report, as it was recorded: what
// was asked.
func askedPayload(reportInput json.RawMessage) json.RawMessage {
	var in struct {
		Facts []struct {
			Kind string          `json:"kind"`
			Data json.RawMessage `json:"data"`
		} `json:"facts"`
	}
	if json.Unmarshal(reportInput, &in) == nil {
		for _, f := range in.Facts {
			if f.Kind == "plan.needs_input" && len(f.Data) > 0 {
				return f.Data
			}
		}
	}
	return json.RawMessage(`{}`)
}

func (e *Engine) maxAsks() int {
	if e.cfg.MaxAsks > 0 {
		return e.cfg.MaxAsks
	}
	return taskplanner.DefaultMaxAsks
}

// withoutInternal removes the facts that come from outputs the catalog marks as internal. They
// stay recorded for the system; they are not given to the narrator, which cannot speak of what
// it was not shown. This is the first line of the rule "never read an identifier to a person";
// the narrator's own check of its text is the second.
func (e *Engine) withoutInternal(plan *taskplanner.Plan, recorded map[string]json.RawMessage) map[string]json.RawMessage {
	if plan == nil {
		return recorded
	}
	out := make(map[string]json.RawMessage, len(recorded))
	maps.Copy(out, recorded)
	for _, s := range plan.Steps {
		def, ok := e.cfg.Catalog.Lookup(s.Capability)
		if !ok {
			continue
		}
		for fact, field := range s.Produces {
			for _, internal := range def.Internal {
				if field == internal {
					delete(out, fact)
				}
			}
		}
	}
	return out
}

// withoutReplaced removes the facts of steps that a revision took out of the plan: the person is told what the plan they have now found,
// and a search that was replaced is not part of that.
func (st *runState) withoutReplaced(recorded map[string]json.RawMessage) map[string]json.RawMessage {
	if st.Plan == nil || st.PlanRevision < 2 {
		return recorded
	}
	out := make(map[string]json.RawMessage, len(recorded))
	for _, s := range st.Plan.Steps {
		for fact := range s.Produces {
			if v, ok := recorded[fact]; ok {
				out[fact] = v
			}
		}
		if fact := s.Satisfies + ".satisfied"; s.Satisfies != "" && recorded[fact] != nil {
			out[fact] = recorded[fact]
		}
	}
	return out
}

// ownWords names the facts of the outputs that hold what the person wrote themselves, for narrator.Shield.
func (e *Engine) ownWords(plan *taskplanner.Plan, outputs map[string]any) []string {
	if plan == nil {
		return nil
	}
	var out []string
	for _, s := range plan.Steps {
		def, _ := e.cfg.Catalog.Lookup(s.Capability)
		for fact, field := range s.Produces {
			if _, told := outputs[fact]; told && slices.Contains(def.OwnWords, field) {
				out = append(out, fact)
			}
		}
	}
	slices.Sort(out)
	return out
}

// telling is what the capabilities whose outputs are told say of how to tell them (taskplanner.Result.Telling), each once, in the order of
// the plan. Nil when none says anything.
func (e *Engine) telling(plan *taskplanner.Plan, outputs map[string]any) map[string]any {
	if plan == nil {
		return nil
	}
	var texts []string
	for _, s := range plan.Steps {
		def, _ := e.cfg.Catalog.Lookup(s.Capability)
		if def.Telling == "" || slices.Contains(texts, def.Telling) {
			continue
		}
		for fact := range s.Produces {
			if _, told := outputs[fact]; told {
				texts = append(texts, def.Telling)
				break
			}
		}
	}
	if len(texts) == 0 {
		return nil
	}
	return map[string]any{"note": strings.Join(texts, " ")}
}

// needsInput is the data of the fact that tells the narrator what to ask. It lists the values the
// person is to be asked for, as data: which capability and field, why, what the field means, and
// the guess when there is one to confirm. The words are the narrator's, in the person's
// language. A question the model wrote itself is carried along only when there is no ask.
func needsInput(d taskplanner.Decision, cat taskplanner.Catalog) map[string]any {
	asks := make([]map[string]any, 0, len(d.Asks))
	for _, a := range d.Asks {
		entry := map[string]any{"capability": a.Capability, "field": a.Field, "reason": a.Reason, "description": cmp.Or(a.Description, a.Field)}
		if def, ok := cat.Lookup(a.Capability); ok {
			props, _ := def.InputSchema["properties"].(map[string]any)
			if spec, ok := props[a.Field].(map[string]any); ok {
				if text, ok := spec["description"].(string); ok && text != "" {
					entry["description"] = text
				}
			}
			if a.Reason == taskplanner.AskInvalid {
				if constraint := constraintOf(def.InputSchema, a.Field); constraint != "" {
					entry["constraint"] = constraint
				}
			}
		}
		if len(a.Assumed) > 0 {
			var v any
			if json.Unmarshal(a.Assumed, &v) == nil {
				entry["assumed"] = v
			}
		}
		asks = append(asks, entry)
	}
	data := map[string]any{"ask": asks}
	// The model's words are in whatever language its prompt examples taught it, so they are
	// shown only when there is nothing else to ask from.
	if len(d.Questions) > 0 && len(asks) == 0 {
		data["questions"] = d.Questions
	}
	return data
}

// selectionKey is the Operation of the choice from the index, before the planning calls m1, m2, ...
const selectionKey = "s1"

// selectCall is what the model is asked when it chooses, as it is frozen into the Operation.
type selectCall struct {
	Kind          string                     `json:"kind"`
	PromptVersion string                     `json:"promptVersion"`
	CatalogDigest string                     `json:"catalogDigest"`
	Input         taskplanner.SelectionInput `json:"input"`
}

// selection asks the model which capabilities the request needs, once, and returns the narrowed catalog when the choice is made. held is true
// when the engine has something else to wait for or has stopped the run; again is then what planning returns.
func (e *Engine) selection(ctx context.Context, st *runState, allowed []taskplanner.CapabilityDef) (held, again bool, narrowed []taskplanner.CapabilityDef, err error) {
	o, asked := st.Ops[selectionKey]
	if !asked {
		digest, derr := taskplanner.CatalogDigest(allowed)
		if derr != nil {
			return false, false, nil, fmt.Errorf("engine: %w", derr)
		}
		in, merr := json.Marshal(selectCall{
			Kind: "select", PromptVersion: prompts.Selector().Ref(), CatalogDigest: digest,
			Input: taskplanner.SelectionInput{Catalog: allowed, Request: taskplanner.RequestWithAnswers(st.Request.Text, st.Request.Answers)},
		})
		if merr != nil {
			return false, false, nil, fmt.Errorf("engine: encode the selection call: %w", merr)
		}
		return true, true, nil, e.createOp(ctx, st, op{Key: selectionKey, Kind: "model", Capability: "planner", Input: in})
	}
	if o.State != steps.StateSucceeded {
		return true, true, nil, nil // an Operation that is not finished is handled before planning is reached
	}
	// Decide on the catalog the model was shown, not on today's.
	var call selectCall
	if uerr := json.Unmarshal(o.Input, &call); uerr != nil {
		stopped, serr := e.stop(ctx, st, "selection_unreadable", "the recorded selection call cannot be read: "+uerr.Error(), stopInternal)
		return true, stopped, nil, serr
	}
	seen := frozenCatalog(call.Input.Catalog)
	ids, derr := taskplanner.DecodeSelection(o.Result, seen)
	if derr != nil {
		stopped, serr := e.stop(ctx, st, "selection_unusable", derr.Error(), stopInternal)
		return true, stopped, nil, serr
	}
	return false, false, taskplanner.NarrowCatalog(ids, call.Input.Catalog), nil
}

// rhythmKey is the Operation of the question for the rhythm, after the planning calls of a schedule.
const rhythmKey = "rhythm"

// rhythmCall is what the model is asked about the rhythm of a schedule, as it is frozen into the Operation.
type rhythmCall struct {
	Kind          string                  `json:"kind"`
	PromptVersion string                  `json:"promptVersion"`
	Input         taskplanner.RhythmInput `json:"input"`
}

// otherRhythm asks once, before a schedule of every day or every week is set up, whether the request names such a rhythm at all
// (taskplanner.NeedsRhythm). held is false only when it does: else the engine has something to wait for, has told the person that the
// rhythm cannot be had, or has stopped the run, and again is what planning returns. Nothing is set up without an answer.
func (e *Engine) otherRhythm(ctx context.Context, st *runState, request string) (held, again bool, err error) {
	o, asked := st.Ops[rhythmKey]
	if !asked {
		in, merr := json.Marshal(rhythmCall{Kind: "rhythm", PromptVersion: prompts.Rhythm().Ref(), Input: taskplanner.RhythmInput{Request: request}})
		if merr != nil {
			return false, false, fmt.Errorf("engine: encode the rhythm call: %w", merr)
		}
		return true, true, e.createOp(ctx, st, op{Key: rhythmKey, Kind: "model", Capability: "planner", Input: in})
	}
	if o.State != steps.StateSucceeded {
		return true, true, nil // an Operation that is not finished is handled before planning is reached
	}
	rhythm, derr := taskplanner.DecodeRhythm(o.Result)
	if derr != nil {
		again, err = e.stop(ctx, st, "rhythm_unusable", derr.Error(), stopInternal)
		return true, again, err
	}
	if rhythm == taskplanner.RhythmOther {
		return true, true, e.reportPlanless(ctx, st, reportUnsupported, narratorFact("plan.unsupported", map[string]any{"reason": taskplanner.UnsupportedRhythm}))
	}
	return false, false, nil
}
