// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package capabilities

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/inputschema"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// The capabilities with which a person manages the schedules of a conversation (robotelos/robotelos#829): what repeats is set up by the
// planner's STANDING answer, and seen, paused, resumed or ended through these, planned and admitted like any other step.
const (
	ScheduleList   = "schedule.list"
	SchedulePause  = "schedule.pause"
	ScheduleResume = "schedule.resume"
	ScheduleEnd    = "schedule.end"
)

// The words that name a schedule, shared by the changes.
var scheduleWords = map[string]any{
	"type": "string", "maxLength": 200.0,
	"description": "Words of what the schedule does, as the person named it (\"the permit\", \"my briefing\"). Leave it out when the person has one schedule.",
}

func scheduleList() taskplanner.CapabilityDef {
	return taskplanner.CapabilityDef{
		ID: ScheduleList, Version: "1",
		Description: "Lists the things that repeat on a schedule for the person, in this conversation and in any other of theirs (marked elsewhere): what each does, when, until when, whether it is paused, when it runs next and how the last time went.",
		InputSchema: map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{}},
		Outputs:     []string{"schedules", "count"}, RetrySafe: true, Kind: taskplanner.KindQuery,
		Outcome: &taskplanner.Outcome{Field: "count", Op: "exists"},
	}
}

func scheduleChange(id, description, done string, more bool) taskplanner.CapabilityDef {
	props := map[string]any{"task": scheduleWords}
	outputs := []string{"status"}
	if done != "active" { // a pause or an end stops the rounds to come; it says whether one is running now
		outputs = append(outputs, "current_round")
	}
	if more {
		props["more_rounds"] = map[string]any{
			"type": "integer", "minimum": 1.0, "maximum": 1000.0,
			"description": "How many more times it may run, when the person says so. Needed only when it stopped because its rounds were used up.",
		}
	}
	return taskplanner.CapabilityDef{
		ID: id, Version: "1", Description: description,
		InputSchema: map[string]any{"type": "object", "additionalProperties": false, "properties": props},
		Outputs:     outputs, RetrySafe: true, Kind: taskplanner.KindAction,
		Outcome: &taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"` + done + `"`)},
	}
}

func schedulePause() taskplanner.CapabilityDef {
	return scheduleChange(SchedulePause, "Pauses something that repeats on a schedule, until the person resumes it. A round running now goes on; it can be cancelled on its own.", "paused", false)
}

func scheduleResume() taskplanner.CapabilityDef {
	return scheduleChange(ScheduleResume, "Resumes something that repeats on a schedule and was paused: by the person, after a round that did not work, or because its rounds were used up. It goes on at its next time; missed rounds are not made.", "active", true)
}

func scheduleEnd() taskplanner.CapabilityDef {
	return scheduleChange(ScheduleEnd, "Ends something that repeats on a schedule, for good. A round running now goes on; it can be cancelled on its own.", "ended", false)
}

// Schedules is the provider of the schedule capabilities. It acts only on the schedules of the call's account: those of its conversation,
// and those that the person the run acts for set up in any other conversation (robotelos/robotelos#597).
type Schedules struct {
	db *sql.DB // the engine's database role
}

var _ engine.Provider = (*Schedules)(nil)

// NewSchedules builds the provider.
func NewSchedules(db *sql.DB) (*Schedules, error) {
	if db == nil {
		return nil, errors.New("capabilities: the schedules need a database")
	}
	return &Schedules{db: db}, nil
}

var scheduleActions = map[string]string{SchedulePause: engine.StandingPause, ScheduleResume: engine.StandingResume, ScheduleEnd: engine.StandingEnd}

// Invoke implements engine.Provider. A change that names no schedule, or more than one, is refused: nothing was changed.
func (s *Schedules) Invoke(ctx context.Context, c engine.Call) (json.RawMessage, error) {
	def, ok := Registry().Lookup(c.Capability)
	if !ok {
		return nil, fmt.Errorf("capabilities: %s is not a schedule capability", c.Capability)
	}
	if issues := inputschema.Validate(def.InputSchema, c.Input); len(issues) > 0 {
		return nil, fmt.Errorf("capabilities: the input of %s breaks its contract: %v", c.Capability, issues)
	}
	if c.Capability == ScheduleList {
		list, err := engine.ListStandingFor(ctx, s.db, c.AccountID, c.ConversationID, c.Subject)
		if err != nil {
			return nil, err
		}
		out, err := json.Marshal(map[string]any{"schedules": list, "count": len(list)})
		if err != nil {
			return nil, fmt.Errorf("capabilities: write the list of schedules: %w", err)
		}
		return out, nil
	}
	action, ok := scheduleActions[c.Capability]
	if !ok {
		return nil, fmt.Errorf("capabilities: %s is not a schedule capability", c.Capability)
	}
	var in struct {
		Task string `json:"task"`
		More int    `json:"more_rounds"`
	}
	if err := json.Unmarshal(c.Input, &in); err != nil {
		return nil, fmt.Errorf("capabilities: read the input: %w", err)
	}
	status, err := engine.ChangeStanding(ctx, s.db, engine.StandingChange{
		Account: c.AccountID, Conversation: c.ConversationID, Subject: c.Subject, Words: in.Task, Action: action, More: in.More, Key: c.IdempotencyKey,
	})
	switch {
	case errors.Is(err, engine.ErrStandingNotFound), errors.Is(err, engine.ErrStandingAmbiguous),
		errors.Is(err, engine.ErrStandingEnded), errors.Is(err, engine.ErrStandingNeedsMore):
		return nil, fmt.Errorf("%w: %w", engine.ErrRefused, err)
	case err != nil:
		return nil, err
	}
	return s.result(ctx, c, status)
}

// result is the status of a changed schedule. After a pause or an end it says whether a round is running now: the change stops the
// rounds to come, and the running one goes on unless the person cancels it.
func (s *Schedules) result(ctx context.Context, c engine.Call, status string) (json.RawMessage, error) {
	out := map[string]string{"status": map[string]string{"PAUSED": "paused", "ACTIVE": "active", "ENDED": "ended"}[status]}
	if c.Capability == SchedulePause || c.Capability == ScheduleEnd {
		running, err := engine.StandingRoundRunning(ctx, s.db, c.AccountID, c.IdempotencyKey)
		if err != nil {
			return nil, err
		}
		if running {
			out["current_round"] = "still running: it ends on its own unless the person cancels it"
		}
	}
	b, err := json.Marshal(out)
	if err != nil {
		return nil, fmt.Errorf("capabilities: write the status of a schedule: %w", err)
	}
	return b, nil
}

// Lookup implements engine.Provider: a list has no effect to look for; a change is found by its key.
func (s *Schedules) Lookup(ctx context.Context, c engine.Call) (json.RawMessage, bool, error) {
	if c.Capability == ScheduleList {
		return nil, false, nil
	}
	status, found, err := engine.LastStandingChange(ctx, s.db, c.AccountID, c.IdempotencyKey)
	if err != nil || !found {
		return nil, false, err
	}
	out, err := s.result(ctx, c, status)
	return out, err == nil, err
}
