// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi

import (
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/fleetstatus"
)

func TestStatusToProtoCarriesTheConnectionAndLeavesTimesUnsetForAFleetThatNeverConnected(t *testing.T) {
	never := statusToProto(fleetstatus.Status{})
	if never.GetConnected() || never.GetFirstSeenTime() != nil || never.GetLastSeenTime() != nil || len(never.GetReleasesByPhase()) != 0 {
		t.Fatalf("a fleet that never connected = %+v", never)
	}
	seen := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	got := statusToProto(fleetstatus.Status{
		Connected: true, FirstSeen: seen.Add(-time.Hour), LastSeen: seen, AgentVersion: "v1",
		ReleasesByPhase: map[string]int{"Ready": 3, "Degraded": 1}, Pools: 2, PoolsReady: 1, ReadyReplicas: 4,
	})
	if !got.GetConnected() || got.GetAgentVersion() != "v1" || !got.GetLastSeenTime().AsTime().Equal(seen) || !got.GetFirstSeenTime().AsTime().Equal(seen.Add(-time.Hour)) {
		t.Fatalf("status = %+v", got)
	}
	if got.GetReleasesByPhase()["Ready"] != 3 || got.GetReleasesByPhase()["Degraded"] != 1 || got.GetPools() != 2 || got.GetPoolsReady() != 1 || got.GetReadyReplicas() != 4 {
		t.Fatalf("counts = %+v", got)
	}
}
