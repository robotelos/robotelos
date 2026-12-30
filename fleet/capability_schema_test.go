// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleet_test

import (
	"context"
	"errors"
	"testing"

	"github.com/robotelos/robotelos/fleet"
)

// A release with capabilities is of schema 5. Nothing executes a capability yet, so a fleet must refuse it, as the stable
// release and as a candidate (ADR 0058).
const capabilityRelease = `{"schemaVersion":5,"settings":{"strategy":"goal_task"},"capabilities":[{"capability":"calendar.busy"}]}`

func TestTheFleetRefusesAReleaseWithCapabilitiesOutsideDevelopment(t *testing.T) {
	if _, err := fleet.ReleaseStrategy(5, []byte(capabilityRelease)); !errors.Is(err, fleet.ErrUnsupportedSchema) {
		t.Fatalf("ReleaseStrategy = %v, want ErrUnsupportedSchema", err)
	}
	stable := release(2, capabilityRelease)
	stable.SchemaVersion = 5
	candidate := withCandidate(release(2, `{"v":1}`), capabilityRelease, 20)
	candidate.Candidate.SchemaVersion = 5
	for _, environment := range []string{"", "local", "stg", "prod"} {
		for name, tc := range map[string]struct {
			item  fleet.Item
			phase string
		}{"stable": {stable, "Blocked"}, "candidate": {candidate, "Degraded"}} {
			tc.item.Environment = environment
			c := &scriptedControl{snapshots: []fleet.Snapshot{snap(2, tc.item)}}
			a := newAgent(t, c, &candidateRuntime{}, nil, nil)
			if err := a.Reconcile(context.Background()); err != nil {
				t.Fatal(err)
			}
			st := c.lastStatus(t)
			if st.Phase != tc.phase || st.CandidateDigest != "" {
				t.Errorf("%s in %s: status = %+v, want %s without a candidate", name, environment, st, tc.phase)
			}
		}
	}
}

// Development is where the execution of capabilities is built, so the fleet serves such a release there and nowhere else.
func TestTheFleetServesAReleaseWithCapabilitiesInDevelopment(t *testing.T) {
	stable := release(2, capabilityRelease)
	stable.SchemaVersion, stable.Environment = 5, fleet.CapabilityEnvironment
	c := &scriptedControl{snapshots: []fleet.Snapshot{snap(2, stable)}}
	a := newAgent(t, c, &candidateRuntime{}, nil, nil)
	if err := a.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if st := c.lastStatus(t); st.Phase != "Ready" {
		t.Errorf("status = %+v, want Ready", st)
	}
}
