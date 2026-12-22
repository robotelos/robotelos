// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/goals"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// PressRef is a press of a widget's button (ADR 0054, decision 4): the widget, the button's action id and the report the widget was shown
// with at the revision that was pressed. It names what to do; what that is the engine reads from that report, which it made.
type PressRef struct {
	Surface string `json:"surface"`
	Action  string `json:"action"`
	Anchor  string `json:"anchor"`
}

// postedSurface is a widget as a report posted it (widgets.go, surfaceOf), and the person whose run posted it: the widget shows what its
// capability read for them.
type postedSurface struct {
	Reader string `json:"-"`
	ID     string `json:"id"`
	Bound  map[string]struct {
		Capability string          `json:"capability"`
		Input      json.RawMessage `json:"input"`
		Title      string          `json:"title"`
	} `json:"bound"`
	Source *struct {
		Capability string          `json:"capability"`
		Input      json.RawMessage `json:"input"`
	} `json:"source"`
}

// The keys of the steps and the prefixes of the facts of a press's plan, and of the step that reads a widget again.
const (
	pressStep   = "press"
	refreshStep = "show_again"
)

// pressed plans the goal of a press without a model (ADR 0054, decision 5): one step, the button's capability with the input made from
// its item, and a second that reads the widget's capability again, so that the report shows the widget as it is now. The plan is
// admitted like any other, so the policies, allowances and approvals hold, and the run acts for the person who pressed. The widget is read
// again only when it shows what was read for that person: in a group, another member's press does not turn it into the presser's. A button that
// the engine never made, or whose capability it no longer has, is told as something it cannot do.
func (e *Engine) pressed(ctx context.Context, st *runState) (bool, error) {
	p := st.Request.Press
	surfaces, err := e.postedSurfaces(ctx, st.Account, st.Conversation, p.Anchor)
	if err != nil {
		return false, err
	}
	var proposal *taskplanner.Proposal
	if s, ok := pressedSurface(surfaces, *p); ok {
		b, source := s.Bound[p.Action], ""
		if s.Reader == st.Request.Origin.Subject {
			source = s.Source.Capability
		}
		proposal = e.pressProposal(b.Capability, b.Input, b.Title, source, s.Source.Input)
	}
	if proposal == nil {
		return true, e.reportPlanless(ctx, st, reportUnsupported, narratorFact("plan.unsupported", map[string]any{"reason": "the button is no longer there"}))
	}
	plan, err := e.admitReadingAgain(ctx, st, *proposal)
	if err != nil {
		if errors.Is(err, taskplanner.ErrNotAuthorized) {
			return e.stop(ctx, st, "not_authorized", "the account may not use the capability of the button: "+err.Error(), stopNotAllowed)
		}
		return e.stop(ctx, st, "plan_refused", "the plan of the button was refused: "+err.Error(), stopInternal)
	}
	return e.adopt(ctx, st, plan)
}

// admitReadingAgain admits a plan. The step that reads a widget again was not asked for: when the plan is refused with it, the plan is
// admitted without it, so that the policy of a widget's capability never stops the change the person asked for.
func (e *Engine) admitReadingAgain(ctx context.Context, st *runState, p taskplanner.Proposal) (taskplanner.Plan, error) {
	plan, err := taskplanner.Admit(ctx, st.Account, p, e.cfg.Catalog, e.cfg.Policy)
	if n := len(p.Steps); err != nil && n > 1 && p.Steps[n-1].Key == refreshStep {
		p.Steps = p.Steps[:n-1]
		return taskplanner.Admit(ctx, st.Account, p, e.cfg.Catalog, e.cfg.Policy)
	}
	return plan, err
}

// pressedSurface is the widget of the press among those a report posted, when it has the button that was pressed.
func pressedSurface(surfaces []postedSurface, p PressRef) (postedSurface, bool) {
	for _, s := range surfaces {
		if _, ok := s.Bound[p.Action]; ok && s.ID == p.Surface && s.Source != nil {
			return s, true
		}
	}
	return postedSurface{}, false
}

// pressProposal is the plan of a press, or nil when the engine does not have the capabilities it names.
func (e *Engine) pressProposal(capability string, input json.RawMessage, title, source string, sourceInput json.RawMessage) *taskplanner.Proposal {
	def, ok := e.cfg.Catalog.Lookup(capability)
	if !ok || def.Outcome == nil {
		return nil
	}
	var pr taskplanner.Proposal
	pr.PlanFormat, pr.Intent = "semantic-v1", "GOAL"
	pr.Goal.Statement = title
	pr.Goal.SuccessCriteria = []goals.Criterion{{Key: "done", Fact: pressStep + "." + def.Outcome.Field, Op: def.Outcome.Op, Value: def.Outcome.Value}}
	// Only the field the outcome reads is recorded: it is in every result that reaches the outcome, and an output that a result may leave
	// out would make the step's result unreadable.
	produces := map[string]string{pressStep + "." + def.Outcome.Field: def.Outcome.Field}
	pr.Steps = []taskplanner.ProposedStep{{Key: pressStep, Capability: capability, Input: input, DependsOn: []string{}, Produces: produces}}
	if step, ok := e.refresh(source, sourceInput, []string{pressStep}); ok {
		pr.Steps = append(pr.Steps, step)
	}
	return &pr
}

// refresh is the step that reads the widget of capability source again after the steps after: its presented output, under a fact of its
// own. The step is left out when the engine no longer has the capability.
func (e *Engine) refresh(source string, input json.RawMessage, after []string) (taskplanner.ProposedStep, bool) {
	def, ok := e.cfg.Catalog.Lookup(source)
	if !ok || def.Presents == nil {
		return taskplanner.ProposedStep{}, false
	}
	return taskplanner.ProposedStep{
		Key: refreshStep, Capability: source, Input: input, DependsOn: after,
		Produces: map[string]string{refreshStep + "." + def.Presents.From: def.Presents.From},
	}, true
}

// withRefresh adds to a plan the step that reads a widget of the conversation again, when a step of the plan does what one of the
// widget's buttons does (ADR 0054, decision 6): a change made in words shows in the widget as a change made by its button does. A widget
// that cannot be looked up is not read again: the change itself goes on.
func (e *Engine) withRefresh(ctx context.Context, st *runState, p taskplanner.Proposal) taskplanner.Proposal {
	if len(p.Steps) >= taskplanner.MaxPlanSteps || !e.doesWhatAButtonDoes(p) {
		return p
	}
	surfaces, err := e.postedSurfaces(ctx, st.Account, st.Conversation, "")
	if err != nil {
		e.log.Warn("the widgets of the conversation could not be read", "run", st.ID, "error", err)
		return p
	}
	return e.refreshed(p, surfaces, st.Request.Origin.Subject)
}

// refreshed is the plan with the step that reads one widget again: the latest of surfaces (they come latest first) that shows what was
// read for subject, whose buttons do what a step of the plan does and whose capability the plan does not read already. The plan keeps its steps, and gets one only while it has
// room for it.
func (e *Engine) refreshed(p taskplanner.Proposal, surfaces []postedSurface, subject string) taskplanner.Proposal {
	if len(p.Steps) >= taskplanner.MaxPlanSteps {
		return p
	}
	uses := map[string][]string{}
	for _, s := range p.Steps {
		uses[s.Capability] = append(uses[s.Capability], s.Key)
		if s.Key == refreshStep {
			return p
		}
	}
	for _, s := range surfaces {
		if s.Source == nil || s.Reader != subject {
			continue
		}
		if _, shown := uses[s.Source.Capability]; shown {
			continue
		}
		var after []string
		for _, b := range s.Bound {
			after = append(after, uses[b.Capability]...)
		}
		if len(after) == 0 {
			continue
		}
		slices.Sort(after)
		if step, ok := e.refresh(s.Source.Capability, s.Source.Input, slices.Compact(after)); ok {
			p.Steps = append(p.Steps, step)
		}
		return p
	}
	return p
}

// postedSurfaces reads the widgets that the reports of the conversation posted, the latest first; with anchor, only those of the report
// with that event id. Without anchor only reports that were posted count; with it, the report was posted, since the anchor is the event the
// conversation holds, and a press that comes before the report's call is marked done still finds it.
func (e *Engine) postedSurfaces(ctx context.Context, account, conversation, anchor string) ([]postedSurface, error) {
	rows, err := e.cfg.DB.QueryContext(ctx, `
		SELECT o.input->'surfaces', coalesce(r.request->'origin'->>'Subject', '')
		  FROM robotelos_engine_operations o JOIN robotelos_engine_runs r ON r.run_id = o.run_id
		WHERE o.account_id = $1 AND r.conversation_id = $2 AND o.capability = $3 AND (o.state = 'SUCCEEDED' OR $4 <> '')
		  AND o.input->'surfaces' IS NOT NULL AND ($4 = '' OR o.input->>'event_id' = $4)
		ORDER BY o.created_at DESC, o.run_id DESC LIMIT 20`, account, conversation, ReportCapability, anchor)
	if err != nil {
		return nil, fmt.Errorf("engine: read the widgets of %s: %w", conversation, err)
	}
	defer func() { _ = rows.Close() }()
	var out []postedSurface
	for rows.Next() {
		var (
			raw    sql.NullString
			reader string
		)
		if err := rows.Scan(&raw, &reader); err != nil {
			return nil, fmt.Errorf("engine: read the widgets of %s: %w", conversation, err)
		}
		var some []postedSurface
		if err := json.Unmarshal([]byte(raw.String), &some); err != nil {
			e.log.Warn("a report's widgets could not be read", "conversation", conversation, "error", err)
			continue
		}
		for i := range some {
			some[i].Reader = reader
		}
		out = append(out, some...)
	}
	return out, rows.Err()
}

// doesWhatAButtonDoes says whether a step of the plan calls a capability that a button of some widget calls: only then can a widget of
// the conversation show something the plan changes, and only then are the widgets read.
func (e *Engine) doesWhatAButtonDoes(p taskplanner.Proposal) bool {
	for _, d := range e.cfg.Catalog.List() {
		if d.Presents == nil {
			continue
		}
		for _, a := range d.Presents.Actions {
			if slices.ContainsFunc(p.Steps, func(s taskplanner.ProposedStep) bool { return s.Capability == a.Capability }) {
				return true
			}
		}
	}
	return false
}
