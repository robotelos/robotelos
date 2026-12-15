// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsync_test

import (
	"reflect"
	"testing"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/runtime/controlplane/fleetsync"
)

// The wire form keeps the candidate with its connections and both revisions: the agent decodes what the coordinator
// built, so the revisions it recomputes and the snapshot digest still hold.
func TestSnapshotToProtoKeepsTheCandidateAndItsRevision(t *testing.T) {
	conn := func(id, slot string) fleet.Connection {
		return fleet.Connection{
			ServerID: id, ServerName: "name-" + id, ServerVersionID: "sv-" + id, BindingVersionID: "bv-" + id,
			TransportType: "streamable_http", AuthType: "bearer", URL: "https://" + id + ".example/mcp",
			SecretRef: "secret://mcp/" + id, Slot: slot,
		}
	}
	it := fleet.Item{
		AccountID: "a1", AgentID: "g1", Environment: "dev", Generation: 3, State: "ACTIVE", ReleaseID: "r1",
		Digest: fleet.ReleaseDigest([]byte(`{"v":1}`)), SchemaVersion: 1, Artifact: `{"v":1}`,
		Connections: []fleet.Connection{conn("s1", "stable")},
		Candidate: &fleet.Candidate{
			ReleaseID: "r2", Digest: fleet.ReleaseDigest([]byte(`{"v":2}`)), SchemaVersion: 1, Artifact: `{"v":2}`,
			Percent: 10, Match: "robotelos.io/channel=preview", Connections: []fleet.Connection{conn("s2", "candidate")},
		},
	}
	if err := it.SetEffectiveRevisions(); err != nil {
		t.Fatal(err)
	}
	sent := fleet.Snapshot{FleetID: "f1", Revision: 7, ControlEpoch: "e1", Items: []fleet.Item{it}, Pools: []fleet.Pool{}}
	sent.Digest = sent.ComputeDigest()

	got := fleet.SnapshotFromProto(fleetsync.SnapshotToProto(sent))

	if len(got.Items) != 1 || !reflect.DeepEqual(got.Items[0], it) {
		t.Fatalf("items = %+v, want %+v", got.Items, it)
	}
	if err := got.Verify(); err != nil {
		t.Fatalf("the decoded snapshot does not verify: %v", err)
	}
	want, err := got.Items[0].CandidateRevision()
	if err != nil || got.Items[0].Candidate.EffectiveRevision != want {
		t.Fatalf("candidate revision = %q, want the recomputed %q (%v)", got.Items[0].Candidate.EffectiveRevision, want, err)
	}
}
