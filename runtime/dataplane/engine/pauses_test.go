// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/obs"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/obstest"
)

// A paused run is counted by who it waits for, revisable or operator, and the class is a bounded attribute (ADR 0028,
// robotelos/robotelos#293).
func TestAPauseIsCountedByItsClassWithABoundedAttribute(t *testing.T) {
	o := obstest.New(t)
	tel := newTelemetry(o.Providers)
	ctx := context.Background()
	tel.paused(ctx, true)
	tel.paused(ctx, false)
	tel.paused(ctx, false)
	key := string(obs.KeyClass)
	if got := o.Count("robotelos.engine.pauses", key, "revisable"); got != 1 {
		t.Errorf("revisable pauses = %d, want 1", got)
	}
	if got := o.Count("robotelos.engine.pauses", key, "operator"); got != 2 {
		t.Errorf("operator pauses = %d, want 2", got)
	}
	if bad := o.UnboundedMetricAttributes(); len(bad) != 0 {
		t.Errorf("unbounded metric attributes: %v", bad)
	}
}
