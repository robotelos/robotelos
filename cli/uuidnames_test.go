// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/robotelos/robotelos/internal/repo"
)

// The CLI's copy of the id shape reads the one case table of issue #230 as the server does: what it takes for an id the
// server refuses as a name, and what it takes for a name the server keeps a name.
func TestTheCLIIdShapeMatchesTheNameRuleOfTheServer(t *testing.T) {
	raw, err := os.ReadFile(repo.Path(t, "runtime", "controlplane", "core", "testdata", "uuid-shaped-names.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases struct{ Refused, Accepted []string }
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, s := range cases.Refused {
		if !uuidPattern.MatchString(s) {
			t.Errorf("%q: the server refuses it as a name, the CLI must read it as an id", s)
		}
	}
	for _, s := range cases.Accepted {
		if uuidPattern.MatchString(s) {
			t.Errorf("%q: the server keeps it as a name, the CLI must not read it as an id", s)
		}
	}
}
