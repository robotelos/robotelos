// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package skillpatch turns an update that names only some fields into the full spec the Control API takes.
// The REST body is a full spec; the MCP tool and the CLI read the skill first and send the merged result:
// what is not named keeps its stored value.
package skillpatch

import (
	"errors"
	"fmt"

	"google.golang.org/protobuf/types/known/structpb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// ErrPatch wraps a refusal that is about what the update leaves behind.
var ErrPatch = errors.New("invalid skill update")

// Patch names what changes. A nil field keeps the stored value; an empty, non-nil list or object clears it.
type Patch struct {
	Name, Description, Scope, Instructions, Modality *string
	Channels                                         []string
	Examples                                         []string
	Features                                         map[string]any
	// ToolIDs are the MCP tools a version allows: nil keeps the stored ones, an empty list allows none.
	ToolIDs []string
}

// Merge overlays the patch on the stored skill.
func Merge(stored *controlplanev1.Skill, p Patch) (*controlplanev1.SkillSpec, error) {
	spec := &controlplanev1.SkillSpec{
		Name: stored.GetName(), Description: stored.GetDescription(), Scope: stored.GetScope(), Instructions: stored.GetInstructions(),
		Modality: stored.GetModality(), Channels: stored.GetChannels(), Examples: stored.GetExamples(), Features: stored.GetFeatures(), ToolIds: stored.GetToolIds(),
	}
	for _, f := range []struct {
		given *string
		into  *string
	}{{p.Name, &spec.Name}, {p.Description, &spec.Description}, {p.Scope, &spec.Scope}, {p.Instructions, &spec.Instructions}, {p.Modality, &spec.Modality}} {
		if f.given != nil {
			*f.into = *f.given
		}
	}
	if p.Channels != nil {
		spec.Channels = p.Channels
	}
	if p.Examples != nil {
		spec.Examples = p.Examples
	}
	if p.ToolIDs != nil {
		spec.ToolIds = p.ToolIDs
	}
	if p.Features != nil {
		s, err := structpb.NewStruct(p.Features)
		if err != nil {
			return nil, fmt.Errorf("%w: features is not a JSON object: %w", ErrPatch, err)
		}
		spec.Features = s
	}
	return spec, nil
}
