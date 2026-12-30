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
	Principal string `json:"-"`
	ID        string `json:"id"`
	Bound     map[string]struct {
		Capability string          `json:"capability"`
		Input      json.RawMessage `json:"input"`
		Title      string          `json:"title"`
	} `json:"bound"`
	Source *struct {
		Capability string          `json:"capability"`
		Input      json.RawMessage `json:"input"`
	} `json:"source"`
}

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
	var proposal taskplanner.Proposal
	s, found := pressedSurface(surfaces, *p)
	if found {
		b := s.Bound[p.Action]
		var shown *taskplanner.WidgetSource
		if s.Principal == st.Request.Origin.Principal {
			shown = &taskplanner.WidgetSource{Capability: s.Source.Capability, Input: s.Source.Input}
		}
		proposal, found = taskplanner.ProposePress(e.cfg.Catalog, taskplanner.Press{Capability: b.Capability, Input: b.Input, Title: b.Title}, shown)
	}
	if !found {
		return true, e.reportPlanless(ctx, st, reportUnsupported, narratorFact("plan.unsupported", map[string]any{"reason": "the button is no longer there"}))
	}
	plan, err := e.admitReadingAgain(ctx, st, proposal)
	if errors.Is(err, errNoRuling) {
		return false, err
	}
	if err != nil {
		if _, broken := errors.AsType[*taskplanner.ValidationError](err); broken {
			// What the button would send breaks the contract of its capability: nothing is sent, and the person is told.
			e.log.Warn("the plan of a button was refused", "run", st.ID, "error", err)
			return true, e.reportPlanless(ctx, st, reportUnsupported, narratorFact("plan.unsupported", map[string]any{"reason": "the button does not work for this item"}))
		}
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
	plan, err := e.admit(ctx, st, p)
	if err != nil && !errors.Is(err, errNoRuling) {
		if asked, had := p.WithoutReadingAgain(); had {
			return e.admit(ctx, st, asked)
		}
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

// withRefresh adds to a plan the step that reads a widget of the conversation again, when a step of the plan does what one of the
// widget's buttons does (ADR 0054, decision 6): a change made in words shows in the widget as a change made by its button does. A widget
// that cannot be looked up is not read again: the change itself goes on.
//
// The plan of a revision (the run has one already) gets the step as a first plan does, also when a widget was read before the change of mind.
func (e *Engine) withRefresh(ctx context.Context, st *runState, p taskplanner.Proposal) taskplanner.Proposal {
	if !e.doesWhatAButtonDoes(p) {
		return p
	}
	surfaces, err := e.postedSurfaces(ctx, st.Account, st.Conversation, "")
	if err != nil {
		e.log.Warn("the widgets of the conversation could not be read", "run", st.ID, "error", err)
		return p
	}
	shown := readableBy(surfaces, st.Request.Origin.Principal)
	if st.Plan != nil {
		return p.ReadingAgainRevised(e.cfg.Catalog, shown, st.PlanRevision+1)
	}
	return p.ReadingAgain(e.cfg.Catalog, shown)
}

// readableBy are the widgets that can be read again for principal, in their order: those that show what was read for that person.
func readableBy(surfaces []postedSurface, principal string) []taskplanner.WidgetSource {
	var out []taskplanner.WidgetSource
	for _, s := range surfaces {
		if s.Source == nil || s.Principal != principal {
			continue
		}
		w := taskplanner.WidgetSource{Capability: s.Source.Capability, Input: s.Source.Input}
		for _, b := range s.Bound {
			w.Buttons = append(w.Buttons, b.Capability)
		}
		out = append(out, w)
	}
	return out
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
			some[i].Principal = reader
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
