//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package prompts_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/controlplane/core"

	"github.com/robotelos/robotelos/runtime/controlplane/internal/prompts"
)

// uuidName is a name shaped like an id; issue #230 refuses it for every named resource.
const uuidName = "3F2A9C1E-7b4d-4e8a-9f10-2c5d6e7f8a9b"

// A create with a name shaped like an id is refused as invalid, naming the rule, and writes no row; a rename to such a
// name is refused the same way and the stored name stays.
func TestANameThatLooksLikeAnIdIsRefusedOnCreateAndRename(t *testing.T) {
	f := newFixture(t)
	before := f.env.Count(`SELECT count(*) FROM prompts`)
	_, err := f.svc.Create(f.env.Ctx(), f.owner, spec(uuidName))
	if !errors.Is(err, core.ErrInvalid) || !strings.Contains(err.Error(), core.NameIsNoIDRule) {
		t.Fatalf("create named like an id = %v, want an invalid argument naming the rule", err)
	}
	if n := f.env.Count(`SELECT count(*) FROM prompts`); n != before {
		t.Fatalf("a refused create wrote %d rows", n-before)
	}
	kept := f.create(t, f.owner, spec("kept"))
	_, err = f.svc.Update(f.env.Ctx(), f.owner, kept.ID, spec(uuidName), prompts.Force())
	if !errors.Is(err, core.ErrInvalid) || !strings.Contains(err.Error(), core.NameIsNoIDRule) {
		t.Fatalf("rename to a name like an id = %v, want an invalid argument naming the rule", err)
	}
	if n := f.env.Count(`SELECT count(*) FROM prompts WHERE name = 'kept'`); n != 1 {
		t.Fatalf("the refused rename changed the stored name (%d rows named kept)", n)
	}
	if n := f.env.Count(`SELECT count(*) FROM prompts WHERE lower(name) = lower('` + uuidName + `')`); n != 0 {
		t.Fatalf("%d rows carry the name like an id", n)
	}
}
