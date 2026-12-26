// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// Planner returns the model behind the engine's planning calls. It reads the frozen input of
// the Operation, renders the prompt and the catalog from it, limits the answer to the schema
// that the catalog allows, and returns the answer unwrapped.
func (m *Models) Planner() engine.Model { return plannerModel{m} }

type plannerModel struct{ m *Models }

// Complete implements engine.Model. The kind "plan" asks for a plan; the kind "select" asks which capabilities of a large catalog the plan
// needs, from an index of one line for each (progressive disclosure); the kind "rhythm" asks whether a schedule repeats in every week;
// the kind "refer" asks which earlier thing a new one is for, or which one is to be ended.
func (p plannerModel) Complete(ctx context.Context, req engine.ModelRequest) (json.RawMessage, error) {
	switch req.Kind {
	case "plan":
		return p.plan(ctx, req)
	case "select":
		return p.selectCapabilities(ctx, req)
	case "rhythm":
		return p.rhythm(ctx, req)
	case "refer":
		return p.refer(ctx, req)
	}
	return nil, fmt.Errorf("models: the planner does not know the kind %q", req.Kind)
}

func (p plannerModel) selectCapabilities(ctx context.Context, req engine.ModelRequest) (json.RawMessage, error) {
	var call struct {
		Input taskplanner.SelectionInput `json:"input"`
	}
	if err := json.Unmarshal(req.Input, &call); err != nil {
		return nil, fmt.Errorf("models: read the selection call: %w", err)
	}
	system, user, err := taskplanner.RenderSelection(call.Input)
	if err != nil {
		return nil, fmt.Errorf("models: render the selection call: %w", err)
	}
	schema, err := taskplanner.SelectionSchema(call.Input.Catalog)
	if err != nil {
		return nil, fmt.Errorf("models: build the selection schema: %w", err)
	}
	return p.m.Propose(ctx, ProposeRequest{System: system, User: user, Schema: schema, Unwrap: taskplanner.AnswerKey})
}

func (p plannerModel) rhythm(ctx context.Context, req engine.ModelRequest) (json.RawMessage, error) {
	var call struct {
		Input taskplanner.RhythmInput `json:"input"`
	}
	if err := json.Unmarshal(req.Input, &call); err != nil {
		return nil, fmt.Errorf("models: read the rhythm call: %w", err)
	}
	system, user, err := taskplanner.RenderRhythm(call.Input)
	if err != nil {
		return nil, fmt.Errorf("models: render the rhythm call: %w", err)
	}
	schema, err := taskplanner.RhythmSchema()
	if err != nil {
		return nil, fmt.Errorf("models: build the rhythm schema: %w", err)
	}
	return p.m.Propose(ctx, ProposeRequest{System: system, User: user, Schema: schema, Unwrap: taskplanner.AnswerKey})
}

func (p plannerModel) refer(ctx context.Context, req engine.ModelRequest) (json.RawMessage, error) {
	var call struct {
		Input taskplanner.ReferInput `json:"input"`
	}
	if err := json.Unmarshal(req.Input, &call); err != nil {
		return nil, fmt.Errorf("models: read the question for a thing: %w", err)
	}
	system, user, err := taskplanner.RenderRefer(call.Input)
	if err != nil {
		return nil, fmt.Errorf("models: render the question for a thing: %w", err)
	}
	schema, err := taskplanner.ReferSchema(len(call.Input.Things))
	if err != nil {
		return nil, fmt.Errorf("models: build the schema of the question for a thing: %w", err)
	}
	return p.m.Propose(ctx, ProposeRequest{System: system, User: user, Schema: schema, Unwrap: taskplanner.AnswerKey})
}

func (p plannerModel) plan(ctx context.Context, req engine.ModelRequest) (json.RawMessage, error) {
	var call struct {
		Input taskplanner.PlanningInput `json:"input"`
	}
	if err := json.Unmarshal(req.Input, &call); err != nil {
		return nil, fmt.Errorf("models: read the planning call: %w", err)
	}
	system, user, err := taskplanner.RenderPlanning(call.Input)
	if err != nil {
		return nil, fmt.Errorf("models: render the planning call: %w", err)
	}
	schema, err := taskplanner.AnswerSchema(call.Input.Catalog)
	if err != nil {
		return nil, fmt.Errorf("models: build the answer schema: %w", err)
	}
	return p.m.Propose(ctx, ProposeRequest{System: system, User: user, Schema: schema, Unwrap: taskplanner.AnswerKey})
}
