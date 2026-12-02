// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetstatus_test

import (
	"context"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/fleetstatus"
)

func TestNewNeedsAPool(t *testing.T) {
	if _, err := fleetstatus.New(nil); err == nil {
		t.Fatal("New(nil) = nil error, want one")
	}
}

func TestReadOfNoFleetsReadsNothing(t *testing.T) {
	out, err := fleetstatus.Read(context.Background(), nil, nil)
	if err != nil || len(out) != 0 {
		t.Fatalf("Read = %v, %v, want an empty map without touching the database", out, err)
	}
}

// The window is three of the agent's heartbeats (10 s), so that two lost ones do not flip a healthy fleet.
func TestConnectedWithinIsThreeHeartbeats(t *testing.T) {
	if fleetstatus.ConnectedWithin != 3*10*time.Second {
		t.Fatalf("ConnectedWithin = %v, want 30s", fleetstatus.ConnectedWithin)
	}
}
