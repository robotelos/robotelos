// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package capabilities

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/robotelos/robotelos/protocol/server/store"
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

// scheduleRef is the input that names a schedule by its identifier.
const scheduleRef = "schedule_ref"

func scheduleList() taskplanner.CapabilityDef {
	return taskplanner.CapabilityDef{
		ID: ScheduleList, Version: "1",
		Description: "Lists the things that repeat on a schedule for the person, in this conversation and in any other of theirs (marked elsewhere; only counted when others read along): what each does, when, until when, whether it is paused, when it runs next and how the last time went.",
		Kind:        taskplanner.KindQuery,
		Input:       taskplanner.Input{InputSchema: map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{}}},
		Result: taskplanner.Result{
			Outputs: []string{"schedules", "count", "elsewhere_count", "refs"}, OptionalOutputs: []string{"elsewhere_count"}, Internal: []string{"refs"}, OwnWords: []string{"schedules"},
			Outcome: &taskplanner.Outcome{Field: "count", Op: "exists"},
			// The answer is said where the person asked. What they set up in their other conversations is theirs: where others read along, or in a
			// round that runs unattended, it is counted, not told (robotelos/robotelos#597).
			Private: &taskplanner.Private{
				Member: "elsewhere", Hidden: "elsewhere_count",
				Lists: []taskplanner.PrivateList{{Output: "schedules", Refs: "refs", Count: "count"}},
			},
		},
		Rules: taskplanner.Rules{RetrySafe: true},
		// Each schedule as a row: what it does, when it runs next and until when, an icon for whether it runs, and buttons that pause,
		// resume or end that schedule and no other: the task is what the person is told, the identifier is what is changed (ADR 0054).
		Presents: &taskplanner.Presentation{
			Widget: taskplanner.WidgetList, From: "schedules", Refs: "refs", Title: "task", Details: []string{"next", "until"},
			Status: "status", Icons: map[string]string{"ACTIVE": "play", "PAUSED": "pause"},
			Actions: []taskplanner.WidgetAction{
				{ID: "pause", Icon: "pause", Capability: SchedulePause, Ref: scheduleRef, When: []string{"ACTIVE"}},
				{ID: "resume", Icon: "play", Capability: ScheduleResume, Ref: scheduleRef, When: []string{"PAUSED"}},
				{ID: "end", Icon: "stop", Capability: ScheduleEnd, Ref: scheduleRef, When: []string{"ACTIVE", "PAUSED"}},
			},
		},
	}
}

func scheduleChange(id, description, done string, approval taskplanner.ApprovalRule, more bool) taskplanner.CapabilityDef {
	props := map[string]any{
		"task":      scheduleWords,
		scheduleRef: map[string]any{"type": "string", "maxLength": 200.0, "description": "The schedule itself, filled by a button of the list."},
	}
	outputs := []string{"status"}
	var optional []string
	if done != "active" { // a pause or an end stops the rounds to come; it says how one that was begun stands now
		outputs, optional = append(outputs, "current_round"), []string{"current_round"}
	}
	if more {
		props["more_rounds"] = map[string]any{
			"type": "integer", "minimum": 1.0, "maximum": 1000.0,
			"description": "How many more times it may run, when the person says so. Needed only when it stopped because its rounds were used up.",
		}
	}
	return taskplanner.CapabilityDef{
		ID: id, Version: "1", Description: description,
		Kind:  taskplanner.KindAction,
		Input: taskplanner.Input{InputSchema: map[string]any{"type": "object", "additionalProperties": false, "properties": props}, InternalInputs: []string{scheduleRef}},
		Result: taskplanner.Result{
			Outputs: outputs, OptionalOutputs: optional,
			Outcome: &taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"` + done + `"`)},
		},
		Rules: taskplanner.Rules{
			RetrySafe: true,
			Approval:  approval,
		},
	}
}

// roundWords says what current_round means, shared by the changes that stop the rounds to come.
const roundWords = "A round under way goes on and can be cancelled on its own: current_round running, or waiting for the person's answer. current_round stopped is a round that did not work: nobody was asked anything."

func schedulePause() taskplanner.CapabilityDef {
	return scheduleChange(SchedulePause, "Pauses something that repeats on a schedule, until the person resumes it. "+roundWords, "paused", taskplanner.AskUnattended, false)
}

func scheduleResume() taskplanner.CapabilityDef {
	return scheduleChange(ScheduleResume, "Resumes something that repeats on a schedule and was paused: by the person, after a round that did not work, because its rounds were used up, or because the person had left its conversation. It goes on at its next time; missed rounds are not made.", "active", taskplanner.AskUnattended, true)
}

// scheduleEnd always asks: a pause and a resume can be taken back, an end cannot (the owner's decision, robotelos/robotelos#874).
func scheduleEnd() taskplanner.CapabilityDef {
	return scheduleChange(ScheduleEnd, "Ends something that repeats on a schedule, for good. "+roundWords, "ended", taskplanner.AskAlways, false)
}

// Schedules is the provider of the schedule capabilities. It acts only on the schedules of the call's account: those of its conversation,
// and those that the person the run acts for set up in any other conversation (robotelos/robotelos#597).
type Schedules struct {
	db *sql.DB // the engine's database role
	// people are the people who have joined a conversation; without them nobody can tell whether a person has left one.
	people People
}

// People reads the people who have joined a conversation.
type People func(ctx context.Context, account, conversation string) ([]string, error)

// WithPeople lets the provider ask who has joined a conversation, so that nothing is resumed in one that the person has left.
func (s *Schedules) WithPeople(people People) *Schedules {
	s.people = people
	return s
}

// ConversationPeople reads the people who have joined a conversation from its store.
func ConversationPeople(st store.Store) People {
	return func(ctx context.Context, account, conversation string) ([]string, error) {
		var people []string
		err := st.View(store.WithAccount(ctx, account), conversation, func(rd store.Reader) error {
			for id, m := range rd.Members() {
				if m.Kind == "member" && m.Membership == "join" {
					people = append(people, id)
				}
			}
			return nil
		})
		return people, err
	}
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
		list, err := engine.ListStandingFor(ctx, s.db, c.AccountID, c.ConversationID, c.Principal)
		if err != nil {
			return nil, err
		}
		refs := make([]string, len(list))
		for i, v := range list {
			refs[i] = v.Ref()
		}
		out, err := json.Marshal(map[string]any{"schedules": list, "refs": refs}) // the engine counts what is told (taskplanner.Private)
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
		Ref  string `json:"schedule_ref"`
		More int    `json:"more_rounds"`
	}
	if err := json.Unmarshal(c.Input, &in); err != nil {
		return nil, fmt.Errorf("capabilities: read the input: %w", err)
	}
	status, err := engine.ChangeStanding(ctx, s.db, engine.StandingChange{
		Account: c.AccountID, Conversation: c.ConversationID, Principal: c.Principal, Words: in.Task, Ref: in.Ref, Action: action, More: in.More, Key: c.IdempotencyKey, Joined: s.joined(),
	})
	switch {
	case errors.Is(err, engine.ErrStandingNotFound), errors.Is(err, engine.ErrStandingAmbiguous),
		errors.Is(err, engine.ErrStandingEnded), errors.Is(err, engine.ErrStandingNeedsMore), errors.Is(err, engine.ErrStandingLeft):
		return nil, fmt.Errorf("%w: %w", engine.ErrRefused, err)
	case err != nil:
		return nil, err
	}
	return s.result(ctx, c, status)
}

// joined says whether a person is among the people of a conversation; nil when the provider cannot ask.
func (s *Schedules) joined() func(ctx context.Context, account, conversation, principal string) (bool, error) {
	if s.people == nil {
		return nil
	}
	return func(ctx context.Context, account, conversation, principal string) (bool, error) {
		people, err := s.people(ctx, account, conversation)
		if errors.Is(err, store.ErrNotFound) { // the conversation is gone, and so is everybody in it
			return false, nil
		}
		return slices.Contains(people, principal), err
	}
}

// result is the status of a changed schedule. After a pause or an end it says how the round that was begun last stands ("running",
// "waiting" for an answer, or "stopped"), when it has not ended: the change stops the rounds to come, and the one under way goes on unless
// the person cancels it.
func (s *Schedules) result(ctx context.Context, c engine.Call, status string) (json.RawMessage, error) {
	out := map[string]string{"status": map[string]string{"PAUSED": "paused", "ACTIVE": "active", "ENDED": "ended"}[status]}
	if c.Capability == SchedulePause || c.Capability == ScheduleEnd {
		round, err := engine.StandingRoundOfChange(ctx, s.db, c.AccountID, c.IdempotencyKey)
		if err != nil {
			return nil, err
		}
		if round != "" {
			out["current_round"] = round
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
