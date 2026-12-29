// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package split_test

import (
	"context"
	"errors"
	"testing"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/split"
)

// A release with capabilities is of schema 5. Nothing outside development executes a capability yet, so no route there may take
// one (ADR 0058); in development it is routed like any release.
const capabilityRelease = `{"schemaVersion":5,"settings":{"strategy":"goal_task"},"capabilities":[{"capability":"calendar.busy"}]}`

func TestAReleaseWithCapabilitiesIsNotPinnedOutsideDevelopment(t *testing.T) {
	a := active(-1, "")
	a.Stable.SchemaVersion, a.Stable.Artifact, a.Stable.Digest = 5, capabilityRelease, fleet.ReleaseDigest([]byte(capabilityRelease))
	pins := &memPins{}
	for _, environment := range []string{"local", "stg", "prod"} {
		_, err := router(t, &fixedPointer{active: a}, pins, nil).Route(context.Background(), acct, agent, environment, conv("c1"))
		if !errors.Is(err, fleet.ErrUnsupportedSchema) || pins.puts != 0 {
			t.Fatalf("in %s: err = %v, puts %d; want ErrUnsupportedSchema and no pin", environment, err, pins.puts)
		}
	}
	got, err := router(t, &fixedPointer{active: a}, pins, nil).Route(context.Background(), acct, agent, fleet.CapabilityEnvironment, conv("c1"))
	if err != nil || got.Release.SchemaVersion != 5 || pins.puts != 1 {
		t.Fatalf("in development: %+v, %v, puts %d; want the release pinned", got, err, pins.puts)
	}
}

func TestACandidateWithCapabilitiesFallsBackToTheStableReleaseOutsideDevelopment(t *testing.T) {
	a := active(100, "")
	a.Candidate.SchemaVersion, a.Candidate.Artifact, a.Candidate.Digest = 5, capabilityRelease, fleet.ReleaseDigest([]byte(capabilityRelease))
	got, err := router(t, &fixedPointer{active: a}, &memPins{}, nil).Route(context.Background(), acct, agent, "prod", conv("c1"))
	if err != nil || got.Variant != split.Stable {
		t.Fatalf("got %+v, %v; want the stable release", got, err)
	}
	got, err = router(t, &fixedPointer{active: a}, &memPins{}, nil).Route(context.Background(), acct, agent, fleet.CapabilityEnvironment, conv("c2"))
	if err != nil || got.Variant != split.Candidate {
		t.Fatalf("in development: %+v, %v; want the candidate", got, err)
	}
}
