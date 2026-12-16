// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package skills owns the skills of an account and their versions (docs/architecture/skills-slice.md). A change of what a
// version holds (the instructions, the modality, the channels, the examples, the features) stores a new version; a
// change of the name, the description or the scope alone is saved without one, as a rename of a model is; a save that
// changes nothing stores nothing. The rules of single fields (name format, allowed values) are declared on the
// messages in skills.proto and enforced by protovalidate before a request reaches this package, and repeated by the
// database as constraints. The scope and the permission are enforced by the database (row level security); the service
// checks the permission first, for a clear error.
package skills

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/robotelos/robotelos/runtime/controlplane/core"
)

// ErrNameTaken means another skill of the account has that name, team or personal (names are unique per account,
// issue #227). It is a conflict of the control plane.
var ErrNameTaken = fmt.Errorf("%w: a skill with this name already exists", core.ErrConflict)

// Spec is what a caller states about a skill.
type Spec struct {
	Name         string
	Description  string
	Scope        string // team or personal; empty keeps the stored scope on an update, team on create
	Instructions string
	Modality     string   // text, voice or both; empty is text
	Channels     []string // empty is web
	Examples     []string
	Features     map[string]any
	// ToolIDs are the MCP tools a version allows (the skill part floats: a tool, not one of its versions). Order and
	// repeats do not matter: they are sorted and de-duplicated, and the same set stores no new version.
	ToolIDs []string
}

// Skill is a skill with one of its versions, the current one unless another was asked for.
type Skill struct {
	ID           string
	Name         string
	Description  string
	Scope        string
	OwnerUserID  string
	Version      int32
	VersionID    string
	VersionCount int32
	Instructions string
	Modality     string
	Channels     []string
	Examples     []string
	Features     map[string]any
	ToolIDs      []string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Spec is the spec that would store the skill as it is.
func (s Skill) Spec() Spec {
	return Spec{
		Name: s.Name, Description: s.Description, Scope: s.Scope, Instructions: s.Instructions, Modality: s.Modality,
		Channels: s.Channels, Examples: s.Examples, Features: s.Features, ToolIDs: s.ToolIDs,
	}
}

// Version is one stored version of a skill.
type Version struct {
	ID           string
	SkillID      string
	Version      int32
	IsCurrent    bool
	Instructions string
	Modality     string
	Channels     []string
	Examples     []string
	Features     map[string]any
	ToolIDs      []string
	CreatedAt    time.Time
	CreatedBy    string
}

// normalize applies the defaults. Nothing here refuses.
func (s Spec) normalize() Spec {
	if s.Scope == "" {
		s.Scope = "team"
	}
	if s.Modality == "" {
		s.Modality = "text"
	}
	if len(s.Channels) == 0 {
		s.Channels = []string{"web"}
	}
	if s.Examples == nil {
		s.Examples = []string{}
	}
	if s.Features == nil {
		s.Features = map[string]any{}
	}
	tools := slices.DeleteFunc(slices.Clone(s.ToolIDs), func(id string) bool { return id == "" })
	slices.Sort(tools)
	s.ToolIDs = slices.Compact(tools)
	if s.ToolIDs == nil {
		s.ToolIDs = []string{}
	}
	return s
}

// maxToolsPerSkill bounds the tools one version allows.
const maxToolsPerSkill = 100

// validateTools checks the allowed tools that need no database.
func (s Spec) validateTools() error {
	if len(s.ToolIDs) > maxToolsPerSkill {
		return core.Errorf(core.ErrInvalid, "a skill version may allow at most %d tools", maxToolsPerSkill)
	}
	for _, id := range s.ToolIDs {
		if _, err := uuid.Parse(id); err != nil {
			return core.Errorf(core.ErrInvalid, "%q is not a tool id", id)
		}
	}
	return nil
}

// versionFingerprint is what a version holds of the spec as canonical JSON, so two specs that state the same thing are
// equal whatever the order of the keys of the features. A change of it is a new version.
func (s Spec) versionFingerprint() string {
	n := s.normalize()
	b, err := json.Marshal(struct {
		Instructions string
		Modality     string
		Channels     []string
		Examples     []string
		Features     map[string]any
		ToolIDs      []string
	}{n.Instructions, n.Modality, n.Channels, n.Examples, n.Features, n.ToolIDs})
	if err != nil {
		return ""
	}
	return string(b)
}

// rowFingerprint is what the skill row holds of the spec: the name, the description and the scope. It is metadata, as the
// name of a model is: a change of it alone is saved and is not a new version.
func (s Spec) rowFingerprint() string {
	n := s.normalize()
	b, err := json.Marshal(struct{ Name, Description, Scope string }{n.Name, n.Description, n.Scope})
	if err != nil {
		return ""
	}
	return string(b)
}
