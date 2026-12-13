// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package core_test

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/controlplane/core"
)

// uuidShapedNames is the one case table of issue #230, shared with the CLI, the CEL rule and the database CHECK.
type uuidShapedNames struct {
	Refused  []string `json:"refused"`
	Accepted []string `json:"accepted"`
}

func loadUUIDShapedNames(t *testing.T) uuidShapedNames {
	t.Helper()
	raw, err := os.ReadFile("testdata/uuid-shaped-names.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases uuidShapedNames
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases.Refused) == 0 || len(cases.Accepted) == 0 {
		t.Fatal("the case table must hold refused and accepted names")
	}
	return cases
}

// A name shaped like an id (8-4-4-4-12 hex digits, any case) is refused as invalid, and the message names the rule.
func TestANameThatLooksLikeAnIdIsRefusedNamingTheRule(t *testing.T) {
	for _, name := range loadUUIDShapedNames(t).Refused {
		err := core.CheckNameIsNoID(name)
		if !errors.Is(err, core.ErrInvalid) {
			t.Errorf("%q: err = %v, want ErrInvalid", name, err)
			continue
		}
		if !strings.Contains(err.Error(), core.NameIsNoIDRule) {
			t.Errorf("%q: the error must name the rule %q: %v", name, core.NameIsNoIDRule, err)
		}
	}
}

// Names that only come near the shape of an id stay valid.
func TestANameThatOnlyComesNearAnIdIsAccepted(t *testing.T) {
	for _, name := range loadUUIDShapedNames(t).Accepted {
		if err := core.CheckNameIsNoID(name); err != nil {
			t.Errorf("%q: %v", name, err)
		}
	}
}

// The Go rule is IsUUID: the two cannot disagree on what an id looks like.
func TestTheNameRuleIsTheIdShape(t *testing.T) {
	cases := loadUUIDShapedNames(t)
	for _, name := range append(append([]string{}, cases.Refused...), cases.Accepted...) {
		if (core.CheckNameIsNoID(name) != nil) != core.IsUUID(name) {
			t.Errorf("%q: the name rule and IsUUID disagree", name)
		}
	}
}
