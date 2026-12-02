// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package promptpatch turns an update that names only some fields into the full spec the Control API takes.
// The REST body is a full spec; the MCP tool and the CLI read the prompt first and send the merged result,
// as the prototype's update-prompt did: what is not named keeps its stored value, and a mode switch that
// would leave a contract nobody stated is refused here, before the service checks the contract itself.
package promptpatch

import (
	"errors"
	"fmt"

	"google.golang.org/protobuf/types/known/structpb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// ErrPatch wraps a refusal that is about what the update leaves behind.
var ErrPatch = errors.New("invalid prompt update")

// Patch names what changes. A nil field keeps the stored value; an empty, non-nil list or object clears it.
type Patch struct {
	Name, Description, PromptType, Scope, Content *string
	Args                                          []map[string]any
	Features                                      map[string]any
	Messages                                      []any
	OutputMode                                    *string
	OutputSchema                                  map[string]any
	OutputEnumValues                              []string
	OutputExamples                                []any
	OutputStrict                                  *bool
}

func isShaped(mode string) bool { return mode == "object" || mode == "array" }

// Merge overlays the patch on the stored prompt.
func Merge(stored *controlplanev1.Prompt, p Patch) (*controlplanev1.PromptSpec, error) {
	spec := &controlplanev1.PromptSpec{
		Name: stored.GetName(), Description: stored.GetDescription(), PromptType: stored.GetPromptType(), Scope: stored.GetScope(),
		Content: stored.GetContent(), Args: stored.GetArgs(), Messages: stored.GetMessages(), Features: stored.GetFeatures(),
		OutputMode: stored.GetOutputMode(), OutputSchema: stored.GetOutputSchema(), OutputEnumValues: stored.GetOutputEnumValues(),
		OutputExamples: stored.GetOutputExamples(), OutputStrict: new(stored.GetOutputStrict()),
	}
	for _, f := range []struct {
		given *string
		into  *string
	}{{p.Name, &spec.Name}, {p.Description, &spec.Description}, {p.PromptType, &spec.PromptType}, {p.Scope, &spec.Scope}, {p.Content, &spec.Content}} {
		if f.given != nil {
			*f.into = *f.given
		}
	}
	if p.Args != nil {
		spec.Args = make([]*structpb.Struct, 0, len(p.Args))
		for _, a := range p.Args {
			s, err := structpb.NewStruct(a)
			if err != nil {
				return nil, fmt.Errorf("%w: an argument is not a JSON object: %w", ErrPatch, err)
			}
			spec.Args = append(spec.Args, s)
		}
	}
	if p.Features != nil {
		s, err := structpb.NewStruct(p.Features)
		if err != nil {
			return nil, fmt.Errorf("%w: features is not a JSON object: %w", ErrPatch, err)
		}
		spec.Features = s
	}
	if p.Messages != nil {
		l, err := structpb.NewList(p.Messages)
		if err != nil {
			return nil, fmt.Errorf("%w: messages is not a JSON list: %w", ErrPatch, err)
		}
		spec.Messages = l
	}
	if p.OutputExamples != nil {
		l, err := structpb.NewList(p.OutputExamples)
		if err != nil {
			return nil, fmt.Errorf("%w: output_examples is not a JSON list: %w", ErrPatch, err)
		}
		spec.OutputExamples = l
	}
	if p.OutputStrict != nil {
		spec.OutputStrict = p.OutputStrict
	}
	if err := mergeContract(spec, stored, p); err != nil {
		return nil, err
	}
	return spec, nil
}

// mergeContract settles the schema and the enum values, which depend on the mode.
func mergeContract(spec *controlplanev1.PromptSpec, stored *controlplanev1.Prompt, p Patch) error {
	storedMode := stored.GetOutputMode()
	if storedMode == "" {
		storedMode = "text"
	}
	mode := storedMode
	if p.OutputMode != nil {
		mode = *p.OutputMode
		if mode == "" {
			mode = "text"
		}
	}
	spec.OutputMode = mode
	switched := mode != storedMode

	if p.OutputSchema != nil {
		s, err := structpb.NewStruct(p.OutputSchema)
		if err != nil {
			return fmt.Errorf("%w: output_schema is not a JSON object: %w", ErrPatch, err)
		}
		spec.OutputSchema = s
	}
	if p.OutputEnumValues != nil {
		spec.OutputEnumValues = p.OutputEnumValues
	}

	switch {
	case isShaped(mode):
		// A schema from another mode, or from the other shaped mode, is not the contract the caller means.
		if switched && p.OutputSchema == nil {
			if isShaped(storedMode) {
				return fmt.Errorf("%w: switching output_mode from %q to %q needs a new output_schema", ErrPatch, storedMode, mode)
			}
			return fmt.Errorf("%w: output_mode %q needs an output_schema", ErrPatch, mode)
		}
		spec.OutputEnumValues = nil
	case mode == "enum":
		if switched && p.OutputEnumValues == nil {
			return fmt.Errorf("%w: output_mode \"enum\" needs output_enum_values", ErrPatch)
		}
		spec.OutputSchema = nil
	default:
		spec.OutputSchema, spec.OutputEnumValues = nil, nil
	}
	return nil
}
