// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package prompts owns the prompts of an account and their versions (docs/architecture/prompts-slice.md).
// A save that changes something stores a new version; a save that changes nothing stores none. The rules of
// single fields (name format, allowed values) are declared on the messages in prompts.proto and enforced
// by protovalidate before a request reaches this package, and repeated by the database as constraints; this
// package keeps what reads several fields or stored state: the output contract, the version check, the type a
// personality keeps. The scope and the permission are enforced by the database (row level security); the service
// checks the permission first, for a clear error.
package prompts

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/promptcontract"
)

// ErrNameTaken means another prompt of the account has that name, team or personal (names are unique per account,
// issue #227). It is a conflict of the control plane.
var ErrNameTaken = fmt.Errorf("%w: a prompt with this name already exists", core.ErrConflict)

// ContractError is a refusal of the output contract, with the problems and where they are. It is an invalid argument
// of the control plane.
type ContractError struct {
	Problems []promptcontract.Problem
}

func (e *ContractError) Error() string {
	return "invalid: the output contract cannot be saved:\n" + promptcontract.Describe(e.Problems, "")
}

// Is makes a ContractError an ErrInvalid.
func (e *ContractError) Is(target error) bool { return target == core.ErrInvalid }

// Spec is what a caller states about a prompt.
type Spec struct {
	Name             string
	Description      string
	PromptType       string // chat, completion or personality; empty keeps the stored type on an update, completion on create
	Scope            string // team or personal; empty keeps the stored scope on an update, team on create
	Content          string
	Args             []map[string]any
	Messages         []any
	Features         map[string]any
	OutputMode       string // text, object, array or enum; empty is text
	OutputSchema     map[string]any
	OutputEnumValues []string
	OutputExamples   []any
	OutputStrict     *bool // nil is strict
}

// Prompt is a prompt with one of its versions, the current one unless another was asked for.
type Prompt struct {
	ID               string
	Name             string
	Description      string
	PromptType       string
	Scope            string
	OwnerUserID      string
	Features         map[string]any
	Version          int32
	VersionID        string
	VersionCount     int32
	Content          string
	Args             []map[string]any
	Messages         []any
	OutputMode       string
	OutputSchema     map[string]any
	OutputEnumValues []string
	OutputExamples   []any
	OutputStrict     bool
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// Spec is the spec that would store the prompt as it is.
func (p Prompt) Spec() Spec {
	strict := p.OutputStrict
	return Spec{
		Name: p.Name, Description: p.Description, PromptType: p.PromptType, Scope: p.Scope, Content: p.Content, Args: p.Args,
		Messages: p.Messages, Features: p.Features, OutputMode: p.OutputMode, OutputSchema: p.OutputSchema,
		OutputEnumValues: p.OutputEnumValues, OutputExamples: p.OutputExamples, OutputStrict: &strict,
	}
}

// Version is one stored version of a prompt.
type Version struct {
	ID        string
	PromptID  string
	Version   int32
	IsCurrent bool
	Content   string
	Args      []map[string]any
	Messages  []any
	Mode      string
	// The output contract of the version.
	OutputSchema     map[string]any
	OutputEnumValues []string
	OutputExamples   []any
	OutputStrict     bool
	CreatedAt        time.Time
	CreatedBy        string
}

// Saved is the result of a save: the prompt, and the warnings of its output contract.
type Saved struct {
	Prompt   Prompt
	Warnings []promptcontract.Problem
}

// normalize applies the defaults and drops what the output mode makes meaningless (a schema in text mode,
// enum values in object mode). Nothing here refuses; the contract check does.
func (s Spec) normalize() Spec {
	if s.PromptType == "" {
		s.PromptType = "completion"
	}
	if s.Scope == "" {
		s.Scope = "team"
	}
	if s.OutputMode == "" {
		s.OutputMode = "text"
	}
	if s.Args == nil {
		s.Args = []map[string]any{}
	}
	if s.Features == nil {
		s.Features = map[string]any{}
	}
	if s.OutputExamples == nil {
		s.OutputExamples = []any{}
	}
	if s.OutputStrict == nil {
		s.OutputStrict = new(true)
	}
	if s.OutputMode != "object" && s.OutputMode != "array" {
		s.OutputSchema = nil
	}
	if s.OutputMode != "enum" {
		s.OutputEnumValues = nil
	} else if s.OutputEnumValues == nil {
		s.OutputEnumValues = []string{}
	}
	return s
}

// versionFingerprint is what a version holds of the spec — the template, its arguments, the messages and the output
// contract — as canonical JSON, so two specs that state the same thing are equal whatever the order of the keys of a
// schema. A change of it is a new version.
func (s Spec) versionFingerprint() string {
	n := s.normalize()
	b, err := json.Marshal(struct {
		Content          string
		Args             []map[string]any
		Messages         []any
		OutputMode       string
		OutputSchema     map[string]any
		OutputEnumValues []string
		OutputExamples   []any
		OutputStrict     bool
	}{n.Content, n.Args, n.Messages, n.OutputMode, n.OutputSchema, n.OutputEnumValues, n.OutputExamples, *n.OutputStrict})
	if err != nil {
		return ""
	}
	return string(b)
}

// rowFingerprint is what the prompt row holds of the spec: the name, the description, the type, the feature flags and
// the scope. It is metadata, as the name, the type and the labels of a model are: a change of it alone is saved and
// is not a new version.
func (s Spec) rowFingerprint() string {
	n := s.normalize()
	b, err := json.Marshal(struct {
		Name, Description, PromptType, Scope string
		Features                             map[string]any
	}{n.Name, n.Description, n.PromptType, n.Scope, n.Features})
	if err != nil {
		return ""
	}
	return string(b)
}

// checkContract checks the output contract the spec writes. previous is the stored contract on an update.
func (s Spec) checkContract(previous *promptcontract.Previous) ([]promptcontract.Problem, error) {
	var schema any
	if s.OutputSchema != nil {
		schema = s.OutputSchema
	}
	result := promptcontract.Check(promptcontract.Input{
		Mode: s.OutputMode, Schema: schema, EnumValues: s.OutputEnumValues, Strict: s.OutputStrict, Previous: previous,
	})
	if len(result.Errors) > 0 {
		return nil, &ContractError{Problems: result.Errors}
	}
	return result.Warnings, nil
}
