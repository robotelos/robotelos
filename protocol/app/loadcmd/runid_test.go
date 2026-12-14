// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadcmd

import (
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/loadtest"
)

// The run id travels as baggage, and a server ignores an id that is not valid. Every id this
// tool makes must pass the check a server applies.
func TestEveryRunIDIsAValidBaggageValue(t *testing.T) {
	started := time.Date(2026, 12, 3, 10, 11, 12, 0, time.UTC)
	check := func(t *testing.T, id string) {
		t.Helper()
		if !protocol.ValidRunID(id) {
			t.Errorf("run id %q (%d bytes) is not a valid baggage value", id, len(id))
		}
	}

	for _, suite := range []string{"smoke", "baseline"} {
		cases, err := suiteCases(suite, 1, time.Second)
		if err != nil || len(cases) == 0 {
			t.Fatalf("suite %s: %v, %d cases", suite, err, len(cases))
		}
		for _, c := range cases {
			t.Run(suite+"/"+c.name, func(t *testing.T) {
				check(t, recordID(started, suite, c.name))
			})
		}
	}

	// The single scenario: --out set uses recordID, otherwise loadtest.NewRunID.
	for _, scenario := range []string{"fanout", "many", "idle", "reconnect"} {
		t.Run("scenario/"+scenario, func(t *testing.T) {
			if _, err := newScenario(scenario, params{followers: 1, conversations: 1, events: 1, during: 1, interval: time.Millisecond}); err != nil && strings.Contains(err.Error(), "unknown scenario") {
				t.Fatalf("%s is not a scenario: %v", scenario, err)
			}
			check(t, recordID(started, scenario, ""))
			check(t, loadtest.NewRunID(started, loadtest.CurrentEnv().Commit, scenario))
		})
	}
}
