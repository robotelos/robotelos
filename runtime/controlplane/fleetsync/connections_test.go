// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsync

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/fleet"
)

// connectionsSnapshot is a snapshot with one item that calls one MCP server through a pinned connection.
func connectionsSnapshot(t *testing.T, withConnections bool) fleet.Snapshot {
	t.Helper()
	it := fleet.Item{
		AccountID: "acc-1", AgentID: "agent-1", Environment: "dev", Generation: 3, State: "ACTIVE",
		ReleaseID: "rel-1", Digest: "sha256:0000", SchemaVersion: 3, Artifact: "{}",
	}
	if withConnections {
		it.Connections = []fleet.Connection{{
			ServerID: "srv-1", ServerName: "docs", ServerVersionID: "sv-1", BindingVersionID: "bv-1",
			TransportType: "streamable_http", AuthType: "api_key", URL: "https://docs.example.test/mcp",
			SecretRef: "secret://mcp-bindings/b-1", Slot: "stable",
		}}
	}
	snap := fleet.Snapshot{FleetID: "fleet-1", Revision: 7, ControlEpoch: "epoch-1", Items: []fleet.Item{it}, Pools: []fleet.Pool{}}
	snap.Digest = snap.ComputeDigest()
	return snap
}

// A snapshot without connections has no "connections" key, so a snapshot of today keeps its digest.
func TestAnItemWithoutConnectionsCarriesNoKeyAndKeepsItsDigest(t *testing.T) {
	snap := connectionsSnapshot(t, false)
	body, err := json.Marshal(snap.Items[0])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "connections") {
		t.Fatalf("an item without connections serializes a connections key: %s", body)
	}
}

// Connections go through the wire and come back with the same content, and the digest still verifies.
func TestConnectionsSurviveTheWireAndTheDigestStillVerifies(t *testing.T) {
	snap := connectionsSnapshot(t, true)
	got := fleet.SnapshotFromProto(SnapshotToProto(snap))
	if err := got.Verify(); err != nil {
		t.Fatalf("the snapshot after the wire does not verify: %v", err)
	}
	if len(got.Items) != 1 || len(got.Items[0].Connections) != 1 {
		t.Fatalf("connections lost on the wire: %+v", got.Items)
	}
	if got.Items[0].Connections[0] != snap.Items[0].Connections[0] {
		t.Fatalf("connection changed on the wire: got %+v, want %+v", got.Items[0].Connections[0], snap.Items[0].Connections[0])
	}
}

// A change of one connection changes the digest: the address is covered by what the fleet verifies.
func TestAChangedAddressChangesTheDigest(t *testing.T) {
	a := connectionsSnapshot(t, true)
	b := connectionsSnapshot(t, true)
	b.Items[0].Connections[0].URL = "https://other.example.test/mcp"
	if a.ComputeDigest() == b.ComputeDigest() {
		t.Fatal("a changed address does not change the digest of the snapshot")
	}
}

// The subject a deployment allows survives the wire, and the digest covers it: a fleet that receives a different subject
// refuses the snapshot.
func TestTheAllowedSubjectSurvivesTheWireAndIsCoveredByTheDigest(t *testing.T) {
	snap := connectionsSnapshot(t, false)
	snap.Items[0].AllowedPrincipal = "par_owner"
	snap.Digest = snap.ComputeDigest()
	got := fleet.SnapshotFromProto(SnapshotToProto(snap))
	if got.Items[0].AllowedPrincipal != "par_owner" {
		t.Fatalf("allowed subject = %q after the wire, want par_owner", got.Items[0].AllowedPrincipal)
	}
	if err := got.Verify(); err != nil {
		t.Fatalf("the snapshot with an allowed subject does not verify: %v", err)
	}
	changed := snap
	changed.Items = append([]fleet.Item{}, snap.Items...)
	changed.Items[0].AllowedPrincipal = "par_someone_else"
	if changed.ComputeDigest() == snap.Digest {
		t.Fatal("a different allowed subject leaves the digest unchanged")
	}
}
