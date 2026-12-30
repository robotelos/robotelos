// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goals

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Status is the lifecycle state of a Goal. Only the transitions the engine uses
// exist so far (PROPOSED, ACTIVE, ACHIEVED); the other states are in the schema so
// that adding their transitions is a code change, not a migration.
type Status string

const (
	Proposed    Status = "PROPOSED"
	Active      Status = "ACTIVE"
	Blocked     Status = "BLOCKED"
	Suspended   Status = "SUSPENDED"
	Achieved    Status = "ACHIEVED"
	Abandoned   Status = "ABANDONED"
	maxCriteria        = 32
)

// Event types appended to a Goal's journal.
const (
	EventProposed  = "goal.proposed"
	EventActivated = "goal.activated"
	EventAchieved  = "goal.achieved"
	EventAbandoned = "goal.abandoned"
	// EventSuspended and EventResumed: the person (or the manager) pauses the pursuit of a goal and takes it up again.
	EventSuspended = "goal.suspended"
	EventResumed   = "goal.resumed"
	// EventCriteriaRevised says that the plan changed and with it the way the goal is shown to be reached.
	EventCriteriaRevised = "goal.criteria_revised"
	// EventRestated says that the person changed what they want: the goal has new words, and new criteria with them.
	EventRestated = "goal.restated"
	// EventUndone says that the world undid an effect that an achieved goal reached, before the time it mattered until (ADR 0052
	// decision 4). The goal stays ACHIEVED: it was reached, and a successor goal names it.
	EventUndone = "goal.undone"
)

// Errors a command can return. They are the caller's to handle; none is a database error.
var (
	ErrInvalid         = errors.New("goals: invalid goal")
	ErrWrongStatus     = errors.New("goals: the goal is not in a state that allows this")
	ErrNotSatisfied    = errors.New("goals: the criteria are not all satisfied")
	ErrRevisionChanged = errors.New("goals: the goal was changed by someone else")
)

// Goal is the aggregate. It is a value: commands return a new Goal and the events
// that describe the change; nothing here touches a database or a clock.
type Goal struct {
	ID                 string
	AccountID          string
	ConversationID     string
	Objective          string
	Criteria           []Criterion
	Status             Status
	Revision           int64 // counts every event
	DefinitionRevision int64 // counts changes of objective, criteria or constraints
	// Follows is the achieved goal whose effect was undone and that this goal does again; empty for a goal a person asked for.
	Follows string
	// Owner is who the goal belongs to (ADR 0065); the zero Owner when it was asked without a verified principal.
	Owner     Owner
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Event is a fact about a Goal. Data is the JSON of the event's details.
type Event struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
}

// ProposeInput is what creating a Goal needs.
type ProposeInput struct {
	ID             string
	AccountID      string
	ConversationID string
	Objective      string
	Criteria       []Criterion
	// Follows names the achieved goal that this one follows (ADR 0052 decision 4).
	Follows string
	// Owner is who the goal belongs to: the owner of the run that proposes it.
	Owner Owner
	Now   time.Time
}

// Owner is who a piece of work belongs to (ADR 0065 decision 1): the instance of ADR 0063 without the account, which every row holds
// already. The zero Owner is work that was asked without a verified principal; it finishes under the rules of its conversation.
type Owner struct {
	Environment string // the environment the agent serves; may be empty where none is configured
	Agent       string
	Principal   string // the verified principal that asked
}

// Columns are the owner as the three nullable owner columns: all null for the zero Owner.
func (o Owner) Columns() (environment, agent, principal sql.NullString) {
	if o.Principal == "" || o.Agent == "" {
		return sql.NullString{}, sql.NullString{}, sql.NullString{}
	}
	return sql.NullString{String: o.Environment, Valid: true}, sql.NullString{String: o.Agent, Valid: true}, sql.NullString{String: o.Principal, Valid: true}
}

// Propose creates a Goal in state PROPOSED.
func Propose(in ProposeInput) (Goal, []Event, error) {
	switch {
	case in.ID == "" || in.AccountID == "" || in.ConversationID == "":
		return Goal{}, nil, fmt.Errorf("%w: id, account and conversation are required", ErrInvalid)
	case strings.TrimSpace(in.Objective) == "" || len(in.Objective) > 4000:
		return Goal{}, nil, fmt.Errorf("%w: the objective must be 1 to 4000 characters", ErrInvalid)
	case len(in.Criteria) == 0 || len(in.Criteria) > maxCriteria:
		return Goal{}, nil, fmt.Errorf("%w: a goal needs 1 to %d criteria", ErrInvalid, maxCriteria)
	}
	seen := map[string]struct{}{}
	for _, c := range in.Criteria {
		if err := c.validate(); err != nil {
			return Goal{}, nil, fmt.Errorf("%w: %w", ErrInvalid, err)
		}
		if _, dup := seen[c.Key]; dup {
			return Goal{}, nil, fmt.Errorf("%w: criterion key %q is used twice", ErrInvalid, c.Key)
		}
		seen[c.Key] = struct{}{}
	}
	g := Goal{
		ID: in.ID, AccountID: in.AccountID, ConversationID: in.ConversationID, Objective: in.Objective,
		Criteria: append([]Criterion(nil), in.Criteria...), Status: Proposed, Follows: in.Follows, Owner: in.Owner,
		Revision: 1, DefinitionRevision: 1, CreatedAt: in.Now, UpdatedAt: in.Now,
	}
	proposed := map[string]any{"objective": g.Objective, "criteria": g.Criteria}
	if g.Follows != "" {
		proposed["follows"] = g.Follows
	}
	data, err := json.Marshal(proposed)
	if err != nil {
		return Goal{}, nil, fmt.Errorf("goals: encode event: %w", err)
	}
	return g, []Event{{Type: EventProposed, Data: data}}, nil
}

// Activate makes a proposed Goal pursuable. The caller has admitted it: checking
// authority and policy is not the aggregate's job.
func (g Goal) Activate(now time.Time) (Goal, []Event, error) {
	if g.Status != Proposed {
		return Goal{}, nil, fmt.Errorf("%w: %s cannot be activated", ErrWrongStatus, g.Status)
	}
	g.Status, g.Revision, g.UpdatedAt = Active, g.Revision+1, now
	return g, []Event{{Type: EventActivated, Data: json.RawMessage(`{}`)}}, nil
}

// Achieve marks an active Goal achieved. It needs an evaluation that says every
// criterion is TRUE: achievement is evidence, not a claim.
func (g Goal) Achieve(ev Evaluation, now time.Time) (Goal, []Event, error) {
	if g.Status != Active {
		return Goal{}, nil, fmt.Errorf("%w: %s cannot be achieved", ErrWrongStatus, g.Status)
	}
	if !ev.Satisfied() {
		return Goal{}, nil, ErrNotSatisfied
	}
	data, err := json.Marshal(map[string]any{"criteria": ev.Results})
	if err != nil {
		return Goal{}, nil, fmt.Errorf("goals: encode event: %w", err)
	}
	g.Status, g.Revision, g.UpdatedAt = Achieved, g.Revision+1, now
	return g, []Event{{Type: EventAchieved, Data: data}}, nil
}

// Undo records that the world undid an effect of an achieved Goal, named by its observation key. The Goal stays ACHIEVED: it was
// reached, and what is done again is a successor that follows it (ADR 0052 decision 4), so every reader of ACHIEVED keeps its meaning.
func (g Goal) Undo(effect string, now time.Time) (Goal, []Event, error) {
	if g.Status != Achieved {
		return Goal{}, nil, fmt.Errorf("%w: an effect of a %s goal cannot be undone", ErrWrongStatus, g.Status)
	}
	if strings.TrimSpace(effect) == "" {
		return Goal{}, nil, fmt.Errorf("%w: the undone effect needs its key", ErrInvalid)
	}
	data, err := json.Marshal(map[string]string{"effect": effect})
	if err != nil {
		return Goal{}, nil, fmt.Errorf("goals: encode event: %w", err)
	}
	g.Revision, g.UpdatedAt = g.Revision+1, now
	return g, []Event{{Type: EventUndone, Data: data}}, nil
}

// Lose records that the world undid an effect that a Goal reached before the Goal was achieved, named by its observation key. The status
// stays: the engine stops the work. The new revision keeps a run that was about to achieve the Goal from doing so on what is gone
// (robotelos/robotelos#1006). A Goal that is over holds nothing to lose: an achieved one is Undone.
func (g Goal) Lose(effect string, now time.Time) (Goal, []Event, error) {
	if g.Status != Proposed && g.Status != Active && g.Status != Blocked && g.Status != Suspended {
		return Goal{}, nil, fmt.Errorf("%w: a %s goal loses nothing", ErrWrongStatus, g.Status)
	}
	if strings.TrimSpace(effect) == "" {
		return Goal{}, nil, fmt.Errorf("%w: the undone effect needs its key", ErrInvalid)
	}
	data, err := json.Marshal(map[string]string{"effect": effect})
	if err != nil {
		return Goal{}, nil, fmt.Errorf("goals: encode event: %w", err)
	}
	g.Revision, g.UpdatedAt = g.Revision+1, now
	return g, []Event{{Type: EventUndone, Data: data}}, nil
}

// ReviseCriteria replaces the criteria of an active Goal after its plan was revised. What the person
// wants does not change: the objective and the definition revision stay, only the evidence that the
// goal is reached is another. The journal records it.
func (g Goal) ReviseCriteria(criteria []Criterion, now time.Time) (Goal, []Event, error) {
	if g.Status != Active {
		return Goal{}, nil, fmt.Errorf("%w: %s cannot have its criteria revised", ErrWrongStatus, g.Status)
	}
	if len(criteria) == 0 || len(criteria) > maxCriteria {
		return Goal{}, nil, fmt.Errorf("%w: a goal needs 1 to %d criteria", ErrInvalid, maxCriteria)
	}
	seen := map[string]struct{}{}
	for _, c := range criteria {
		if err := c.validate(); err != nil {
			return Goal{}, nil, fmt.Errorf("%w: %w", ErrInvalid, err)
		}
		if _, dup := seen[c.Key]; dup {
			return Goal{}, nil, fmt.Errorf("%w: criterion key %q is used twice", ErrInvalid, c.Key)
		}
		seen[c.Key] = struct{}{}
	}
	data, err := json.Marshal(map[string]any{"criteria": criteria})
	if err != nil {
		return Goal{}, nil, fmt.Errorf("goals: encode event: %w", err)
	}
	g.Criteria = append([]Criterion(nil), criteria...)
	g.Revision, g.UpdatedAt = g.Revision+1, now
	return g, []Event{{Type: EventCriteriaRevised, Data: data}}, nil
}

// maxReason bounds the reason of an abandonment, as in the TypeScript command.
const maxReason = 500

// Abandon ends the pursuit of a Goal the person no longer wants. It changes the Goal and
// nothing else: what has been done stays done, and no Task or Effect is touched here (the
// engine decides what happens to the work in flight). A finished Goal is not reopened or
// abandoned afterwards; the caller tells the person it is already done or already stopped.
// The reason is normalized: surrounding space is trimmed and inner runs of space become one.
func (g Goal) Abandon(reason string, now time.Time) (Goal, []Event, error) {
	if g.Status != Proposed && g.Status != Active && g.Status != Blocked && g.Status != Suspended {
		return Goal{}, nil, fmt.Errorf("%w: %s cannot be abandoned", ErrWrongStatus, g.Status)
	}
	reason = strings.Join(strings.Fields(reason), " ")
	if len([]rune(reason)) > maxReason {
		return Goal{}, nil, fmt.Errorf("%w: the reason may have at most %d characters", ErrInvalid, maxReason)
	}
	data, err := json.Marshal(map[string]any{"reason": reason, "from": g.Status})
	if err != nil {
		return Goal{}, nil, fmt.Errorf("goals: encode event: %w", err)
	}
	g.Status, g.Revision, g.UpdatedAt = Abandoned, g.Revision+1, now
	return g, []Event{{Type: EventAbandoned, Data: data}}, nil
}

// Suspend pauses the pursuit of an active Goal: the person wants to wait, not to stop. It changes the Goal and nothing else
// (the rules are those of suspendGoal in the predecessor): the definition stays, the engine decides what the pause means for the work
// in flight. Only an active goal is paused; the reason is normalized like the one of an abandonment and kept in the event only.
func (g Goal) Suspend(reason string, now time.Time) (Goal, []Event, error) {
	if g.Status != Active {
		return Goal{}, nil, fmt.Errorf("%w: %s cannot be suspended", ErrWrongStatus, g.Status)
	}
	return g.moveTo(Suspended, EventSuspended, reason, now)
}

// Resume takes up a suspended Goal again. A goal that is blocked is not resumed by this: its block has its own way out.
func (g Goal) Resume(reason string, now time.Time) (Goal, []Event, error) {
	if g.Status != Suspended {
		return Goal{}, nil, fmt.Errorf("%w: %s cannot be resumed", ErrWrongStatus, g.Status)
	}
	return g.moveTo(Active, EventResumed, reason, now)
}

// moveTo is the change of status of Suspend and Resume: the reason is checked, the revision counts the event.
func (g Goal) moveTo(to Status, event, reason string, now time.Time) (Goal, []Event, error) {
	reason = strings.Join(strings.Fields(reason), " ")
	if len([]rune(reason)) > maxReason {
		return Goal{}, nil, fmt.Errorf("%w: the reason may have at most %d characters", ErrInvalid, maxReason)
	}
	data, err := json.Marshal(map[string]any{"reason": reason, "from": g.Status})
	if err != nil {
		return Goal{}, nil, fmt.Errorf("goals: encode event: %w", err)
	}
	g.Status, g.Revision, g.UpdatedAt = to, g.Revision+1, now
	return g, []Event{{Type: event, Data: data}}, nil
}

// Restate gives an active Goal the words of what the person wants now, after they changed it, with the criteria of the revised plan
// (robotelos/robotelos#1013). It is the same Goal with another definition: who asks how the work goes is told what was last asked for. The
// journal records the words and the criteria in one entry.
func (g Goal) Restate(objective string, criteria []Criterion, now time.Time) (Goal, []Event, error) {
	if strings.TrimSpace(objective) == "" || len(objective) > 4000 {
		return Goal{}, nil, fmt.Errorf("%w: the objective must be 1 to 4000 characters", ErrInvalid)
	}
	revised, _, err := g.ReviseCriteria(criteria, now)
	if err != nil {
		return Goal{}, nil, err
	}
	data, err := json.Marshal(map[string]any{"objective": objective, "criteria": criteria})
	if err != nil {
		return Goal{}, nil, fmt.Errorf("goals: encode event: %w", err)
	}
	revised.Objective, revised.DefinitionRevision = objective, g.DefinitionRevision+1
	return revised, []Event{{Type: EventRestated, Data: data}}, nil
}
