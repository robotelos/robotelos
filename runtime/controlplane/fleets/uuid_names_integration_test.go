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

// A fleet named like an id is refused as invalid, naming the rule (issue #230), and no fleet is written. Pools are not
// part of #230 and keep their rule.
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
