//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleets_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/controlplane/core"
)

// A fleet named like an id is refused as invalid, naming the rule (issue #230), and no fleet is written. Pools keep the
// same rule (issue #478), tested below.
func TestAFleetNameThatLooksLikeAnIdIsRefused(t *testing.T) {
	s, svc := newService(t)
	before := s.Env.Count(`SELECT count(*) FROM fleets`)
	_, err := svc.CreateFleet(s.Env.Ctx(), admin, "3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9b", "nonprod")
	if !errors.Is(err, core.ErrInvalid) || !strings.Contains(err.Error(), core.NameIsNoIDRule) {
		t.Fatalf("a fleet named like an id = %v, want an invalid argument naming the rule", err)
	}
	if n := s.Env.Count(`SELECT count(*) FROM fleets`); n != before {
		t.Fatalf("a refused create wrote %d fleets", n-before)
	}
	if _, err := svc.CreateFleet(s.Env.Ctx(), admin, "3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9", "nonprod"); err != nil {
		t.Fatalf("a name that only comes near an id = %v", err)
	}
}

// A pool named like an id is refused on put as invalid, naming the rule (issue #478), and no pool row is written. A
// name one hex digit short of an id and an ordinary name are still stored.
func TestAPoolNameThatLooksLikeAnIdIsRefused(t *testing.T) {
	s, svc := newService(t)
	f, err := svc.CreateFleet(s.Env.Ctx(), admin, "pool-names", "nonprod")
	if err != nil {
		t.Fatal(err)
	}
	pools := func() int64 {
		return s.Env.Count(`SELECT count(*) FROM runtime_pool_intents WHERE fleet_id = $1`, f.ID)
	}
	_, err = svc.PutRuntimePool(s.Env.Ctx(), admin, f.ID, spec("3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9b", 1, 1))
	if !errors.Is(err, core.ErrInvalid) || !strings.Contains(err.Error(), core.NameIsNoIDRule) {
		t.Fatalf("a pool named like an id = %v, want an invalid argument naming the rule", err)
	}
	if n := pools(); n != 0 {
		t.Fatalf("a refused put wrote %d pools", n)
	}
	for _, name := range []string{"3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9", "shared"} {
		if _, err := svc.PutRuntimePool(s.Env.Ctx(), admin, f.ID, spec(name, 1, 1)); err != nil {
			t.Fatalf("a pool named %q = %v, want it stored", name, err)
		}
	}
	if n := pools(); n != 2 {
		t.Fatalf("%d pools stored, want 2", n)
	}
}
