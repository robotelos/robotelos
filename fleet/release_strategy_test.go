// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleet_test

import (
	"errors"
	"testing"

	"github.com/robotelos/robotelos/fleet"
)

// A release written before the strategy existed pinned none. It keeps running, as the Goal strategy it always was,
// and what it was compiled from is never reinterpreted.
func TestAReleaseOfAnEarlierSchemaKeepsRunningAsGoalTask(t *testing.T) {
	for name, tc := range map[string]struct {
		schema   int
		artifact string
	}{
		"schema 1 with an artifact that declares no schema": {1, `{"v":1}`},
		"schema 2 that declares its schema":                 {2, `{"schemaVersion":2,"settings":{}}`},
		"schema 3 that declares its schema":                 {3, `{"schemaVersion":3,"settings":{"executionType":"standard"}}`},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := fleet.ReleaseStrategy(tc.schema, []byte(tc.artifact))
			if err != nil || got != "goal_task" {
				t.Fatalf("ReleaseStrategy = %q, %v; want goal_task", got, err)
			}
		})
	}
}

func TestAReleaseThatCannotBeReadAsItClaimsIsRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		schema   int
		artifact string
		want     error
	}{
		"a newer schema than this fleet supports":      {fleet.SupportedSchemaVersion + 1, `{"schemaVersion":99,"settings":{"strategy":"goal_task"}}`, fleet.ErrUnsupportedSchema},
		"no schema at all":                             {0, `{}`, fleet.ErrUnsupportedSchema},
		"metadata older than the artifact declares":    {3, `{"schemaVersion":4,"settings":{"strategy":"goal_task"}}`, fleet.ErrUnsupportedSchema},
		"current schema without a pinned strategy":     {4, `{"schemaVersion":4,"settings":{}}`, fleet.ErrUnsupportedStrategy},
		"current schema with an unknown strategy":      {4, `{"schemaVersion":4,"settings":{"strategy":"swarm"}}`, fleet.ErrUnsupportedStrategy},
		"current schema with unreadable artifact":      {4, `not json`, fleet.ErrUnsupportedSchema},
		"metadata newer than the artifact declares":    {4, `{"schemaVersion":3,"settings":{"strategy":"goal_task"}}`, fleet.ErrUnsupportedSchema},
		"current schema whose artifact declares no it": {4, `{"settings":{"strategy":"goal_task"}}`, fleet.ErrUnsupportedSchema},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := fleet.ReleaseStrategy(tc.schema, []byte(tc.artifact)); !errors.Is(err, tc.want) {
				t.Fatalf("ReleaseStrategy = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestACurrentReleasePinsItsStrategy(t *testing.T) {
	for _, strategy := range []string{"goal_task", "react"} {
		got, err := fleet.ReleaseStrategy(fleet.SupportedSchemaVersion, []byte(`{"schemaVersion":4,"settings":{"strategy":"`+strategy+`"}}`))
		if err != nil || got != strategy {
			t.Fatalf("ReleaseStrategy = %q, %v; want %q", got, err, strategy)
		}
	}
}

// A release that carries capabilities is served where something executes them, which is development only (ADR 0058): every
// other environment refuses it, and so does a caller that names none.
func TestAReleaseWithCapabilitiesIsServedInDevelopmentOnly(t *testing.T) {
	artifact := []byte(`{"schemaVersion":5,"settings":{"strategy":"goal_task"},"capabilities":[{"capability":"calendar.busy"}]}`)
	if got, err := fleet.ReleaseStrategyIn(fleet.CapabilityEnvironment, fleet.CapabilitySchemaVersion, artifact); err != nil || got != "goal_task" {
		t.Fatalf("in development: %q, %v; want goal_task", got, err)
	}
	for _, environment := range []string{"", "local", "stg", "prod", "DEV", "development"} {
		if _, err := fleet.ReleaseStrategyIn(environment, fleet.CapabilitySchemaVersion, artifact); !errors.Is(err, fleet.ErrUnsupportedSchema) {
			t.Errorf("in %q: err = %v, want ErrUnsupportedSchema", environment, err)
		}
	}
	if _, err := fleet.ReleaseStrategy(fleet.CapabilitySchemaVersion, artifact); !errors.Is(err, fleet.ErrUnsupportedSchema) {
		t.Errorf("without an environment: err = %v, want ErrUnsupportedSchema", err)
	}
	// Development knows no schema after this one either.
	if _, err := fleet.ReleaseStrategyIn(fleet.CapabilityEnvironment, fleet.CapabilitySchemaVersion+1, []byte(`{"schemaVersion":6,"settings":{"strategy":"goal_task"}}`)); !errors.Is(err, fleet.ErrUnsupportedSchema) {
		t.Errorf("a newer schema in development: err = %v, want ErrUnsupportedSchema", err)
	}
}
