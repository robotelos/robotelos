// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"errors"
	"fmt"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// useVersionID is what the author does about a prompt, personality or skill name that exists in more than one scope:
// the file has no scope key for a reference.
const useVersionID = "use the version id for this reference"

// resolveAgentNames turns the names in spec.model, spec.prompt, spec.personality, spec.skills and spec.subAgents into
// the version ids the server takes, in place, before anything is written. A string that matches the id pattern is an
// id and stays; any other string is a name resolved to the current version (a sub-agent: the current release of the
// agent of that name). It returns one note per name, for the apply line.
func resolveAgentNames(ctx context.Context, c platformClients, acct string, spec *controlplanev1.AgentSpec) ([]string, error) {
	var notes []string
	resolved := func(label, name, id string) {
		notes = append(notes, fmt.Sprintf(" (%s %s -> %s)", label, name, id))
	}
	if name := spec.GetModelVersionId(); isName(name) {
		m, err := findModel(ctx, c, acct, name)
		switch {
		case err != nil:
			return nil, fmt.Errorf("spec.model: %w", err)
		case m == nil:
			return nil, fmt.Errorf("spec.model: no model named %q in this account; nothing was written", name)
		case !m.GetIsActive():
			return nil, fmt.Errorf("spec.model: model %q is archived; nothing was written (unarchive it or name another model)", name)
		case m.GetVersionId() == "":
			return nil, fmt.Errorf("spec.model: model %q has no current version id; nothing was written", name)
		}
		spec.ModelVersionId = m.GetVersionId()
		resolved("model", name, spec.ModelVersionId)
	}
	if name := spec.GetPromptVersionId(); isName(name) {
		id, err := promptVersionOf(ctx, c, acct, "spec.prompt", name, "")
		if err != nil {
			return nil, err
		}
		spec.PromptVersionId = id
		resolved("prompt", name, id)
	}
	if name := spec.GetPersonalityVersionId(); isName(name) {
		id, err := promptVersionOf(ctx, c, acct, "spec.personality", name, "personality")
		if err != nil {
			return nil, err
		}
		spec.PersonalityVersionId = id
		resolved("personality", name, id)
	}
	for i, name := range spec.GetSkillVersionIds() {
		if !isName(name) {
			continue
		}
		field := fmt.Sprintf("spec.skills[%d]", i)
		s, err := findSkillWithHint(ctx, c, acct, promptMeta{Name: name}, useVersionID)
		switch {
		case err != nil:
			return nil, fmt.Errorf("%s: %w; nothing was written", field, err)
		case s == nil:
			return nil, fmt.Errorf("%s: no skill named %q in this account; nothing was written", field, name)
		case s.GetVersionId() == "":
			return nil, fmt.Errorf("%s: skill %q has no current version id; nothing was written", field, name)
		}
		spec.SkillVersionIds[i] = s.GetVersionId()
		resolved("skill", name, s.GetVersionId())
	}
	for i, name := range spec.GetSubAgentReleaseIds() {
		if !isName(name) {
			continue
		}
		field := fmt.Sprintf("spec.subAgents[%d]", i)
		a, err := agentByName(ctx, c, acct, name)
		switch {
		case errors.Is(err, errAgentNotFound):
			return nil, fmt.Errorf("%s: %w; nothing was written", field, err)
		case err != nil:
			return nil, fmt.Errorf("%s: %w", field, err)
		case a.GetCurrentReleaseId() == "":
			return nil, fmt.Errorf("%s: agent %q has no release yet, so there is nothing to use as a sub-agent; nothing was written", field, name)
		}
		spec.SubAgentReleaseIds[i] = a.GetCurrentReleaseId()
		resolved("sub-agent", name, a.GetCurrentReleaseId())
	}
	return notes, nil
}

// isName reports whether a reference of an agent file is a name: anything but empty and shaped like an id.
func isName(ref string) bool { return ref != "" && !uuidPattern.MatchString(ref) }

// promptVersionOf resolves a prompt (or, with promptType, a personality) name to its current version id.
func promptVersionOf(ctx context.Context, c platformClients, acct, field, name, promptType string) (string, error) {
	p, err := findPromptTyped(ctx, c, acct, promptMeta{Name: name}, promptType, useVersionID)
	switch {
	case err != nil:
		return "", fmt.Errorf("%s: %w; nothing was written", field, err)
	case p == nil && promptType != "":
		return "", fmt.Errorf("%s: no %s prompt named %q in this account; nothing was written", field, promptType, name)
	case p == nil:
		return "", fmt.Errorf("%s: no prompt named %q in this account; nothing was written", field, name)
	case p.GetVersionId() == "":
		return "", fmt.Errorf("%s: prompt %q has no current version id; nothing was written", field, name)
	}
	return p.GetVersionId(), nil
}
