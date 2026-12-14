//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package agents_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/controlplane/agents"
	"github.com/robotelos/robotelos/runtime/controlplane/core"
)

// An agent named like an id is refused on create and rename, naming the rule (issue #230), and nothing is written.
func TestAnAgentNameThatLooksLikeAnIdIsRefusedOnCreateAndRename(t *testing.T) {
	f := newFixture(t)
	const uuidName = "3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9b"
	_, _, err := f.svc.CreateAgent(f.env.Ctx(), f.actor, agents.CreateAgent{Name: uuidName, Spec: f.spec()})
	if !errors.Is(err, core.ErrInvalid) || !strings.Contains(err.Error(), core.NameIsNoIDRule) {
		t.Fatalf("create named like an id = %v, want an invalid argument naming the rule", err)
	}
	if n := f.env.Count(`SELECT count(*) FROM agents`); n != 0 {
		t.Fatalf("a refused create wrote %d agents", n)
	}
	agent, _ := f.create(t, "kept")
	_, err = f.svc.UpdateAgent(f.env.Ctx(), f.actor, agent.ID, agents.Metadata{Name: uuidName}, agents.Force())
	if !errors.Is(err, core.ErrInvalid) || !strings.Contains(err.Error(), core.NameIsNoIDRule) {
		t.Fatalf("rename to a name like an id = %v, want an invalid argument naming the rule", err)
	}
	if n := f.env.Count(`SELECT count(*) FROM agents WHERE name = 'kept'`); n != 1 {
		t.Fatalf("the refused rename changed the stored name")
	}
}
