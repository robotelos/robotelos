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

// A release with capabilities is of schema 5. Nothing executes a capability yet, so no route may take one (ADR 0058).
const capabilityRelease = `{"schemaVersion":5,"settings":{"strategy":"goal_task"},"capabilities":[{"capability":"calendar.busy"}]}`

func TestAReleaseWithCapabilitiesIsNeverPinned(t *testing.T) {
	a := active(-1, "")
	a.Stable.SchemaVersion, a.Stable.Artifact, a.Stable.Digest = 5, capabilityRelease, fleet.ReleaseDigest([]byte(capabilityRelease))
	pins := &memPins{}
	_, err := router(t, &fixedPointer{active: a}, pins, nil).Route(context.Background(), acct, agent, "dev", conv("c1"))
	if !errors.Is(err, fleet.ErrUnsupportedSchema) || pins.puts != 0 {
		t.Fatalf("err = %v, puts %d; want ErrUnsupportedSchema and no pin", err, pins.puts)
	}
}

func TestACandidateWithCapabilitiesFallsBackToTheStableRelease(t *testing.T) {
	a := active(100, "")
	a.Candidate.SchemaVersion, a.Candidate.Artifact, a.Candidate.Digest = 5, capabilityRelease, fleet.ReleaseDigest([]byte(capabilityRelease))
	got, err := router(t, &fixedPointer{active: a}, &memPins{}, nil).Route(context.Background(), acct, agent, "dev", conv("c1"))
	if err != nil || got.Variant != split.Stable {
		t.Fatalf("got %+v, %v; want the stable release", got, err)
	}
}
