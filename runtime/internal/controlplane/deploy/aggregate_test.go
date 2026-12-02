// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package deploy_test

import (
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/deploy"
)

func TestStatusAggregatesFleetObservations(t *testing.T) {
	cases := []struct {
		name   string
		rows   []deploy.Observation
		want   deploy.Phase
		wantOK bool
	}{
		{"nothing observed", nil, deploy.PhaseAccepted, true},
		{"a fleet behind", []deploy.Observation{{Generation: 1, Phase: "Ready", Digest: "d"}}, deploy.PhaseProgressing, true},
		{"distributed only", []deploy.Observation{{Generation: 2, Phase: "Distributed", Digest: "d"}}, deploy.PhaseDistributed, true},
		{"applied", []deploy.Observation{{Generation: 2, Phase: "Applied", Digest: "d"}}, deploy.PhaseApplied, true},
		{"ready", []deploy.Observation{{Generation: 2, Phase: "Ready", Digest: "d"}}, deploy.PhaseReady, true},
		{"one ready one applied", []deploy.Observation{{Generation: 2, Phase: "Ready", Digest: "d"}, {Generation: 2, Phase: "Applied", Digest: "d"}}, deploy.PhaseApplied, true},
		{"one degraded", []deploy.Observation{{Generation: 2, Phase: "Ready", Digest: "d"}, {Generation: 2, Phase: "Degraded", Digest: "d"}}, deploy.PhaseDegraded, true},
		{"the wrong digest is never ready", []deploy.Observation{{Generation: 2, Phase: "Ready", Digest: "other"}}, deploy.PhaseDegraded, true},
		{"blocked", []deploy.Observation{{Generation: 2, Phase: "Blocked", Digest: "d"}}, deploy.PhaseDegraded, true},
		{"newer than desired is not ahead of the truth", []deploy.Observation{{Generation: 3, Phase: "Ready", Digest: "d"}}, deploy.PhaseReady, true},
	}
	for _, c := range cases {
		got, _ := deploy.Aggregate(2, "d", deploy.DesiredSplit{}, c.rows)
		if got != c.want {
			t.Errorf("%s: phase = %s, want %s", c.name, got, c.want)
		}
	}
}
