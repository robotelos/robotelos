// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleet_test

import (
	"context"
	"net"
	"sync"
	"testing"

	"google.golang.org/grpc"

	fleetv1 "github.com/robotelos/robotelos/api/robotelos/fleet/v1"
	"github.com/robotelos/robotelos/fleet"
)

// revocationCoordinator answers a snapshot with revocations only to a request that says it handles them, as the
// control plane does (it strips them first and computes the digest over what is left otherwise).
type revocationCoordinator struct {
	fleetv1.UnimplementedFleetSyncServer
	mu      sync.Mutex
	capable []bool
	// revisions records supports_effective_revisions of each request.
	revisions []bool
}

func revocationSnapshot() fleet.Snapshot {
	s := snap(3, release(1, `{"v":1}`))
	s.SecretRevocations = revocations()
	s.Digest = s.ComputeDigest()
	return s
}

func snapshotToProto(s fleet.Snapshot) *fleetv1.Snapshot {
	out := &fleetv1.Snapshot{FleetId: s.FleetID, Revision: s.Revision, Digest: s.Digest, ControlEpoch: s.ControlEpoch}
	for _, it := range s.Items {
		out.Items = append(out.Items, &fleetv1.Item{
			AccountId: it.AccountID, AgentId: it.AgentID, Environment: it.Environment, Generation: it.Generation, State: it.State,
			ReleaseId: it.ReleaseID, Digest: it.Digest, SchemaVersion: int32(it.SchemaVersion), Artifact: it.Artifact,
		})
	}
	for _, r := range s.SecretRevocations {
		out.SecretRevocations = append(out.SecretRevocations, &fleetv1.SecretRevocation{
			AccountId: r.AccountID, Environment: r.Environment, SecretRef: r.SecretRef, VersionId: r.VersionID,
		})
	}
	return out
}

func (c *revocationCoordinator) GetSnapshot(_ context.Context, r *fleetv1.GetSnapshotRequest) (*fleetv1.Snapshot, error) {
	c.mu.Lock()
	c.capable = append(c.capable, r.GetSupportsSecretRevocations())
	c.revisions = append(c.revisions, r.GetSupportsEffectiveRevisions())
	c.mu.Unlock()
	s := revocationSnapshot()
	if !r.GetSupportsSecretRevocations() {
		s = s.WithoutSecretRevocations()
	}
	return snapshotToProto(s), nil
}

// The gRPC client says it handles revocations, so it receives the set, and the snapshot still verifies.
func TestTheGRPCClientAsksForRevocationsAndVerifiesTheSnapshot(t *testing.T) {
	stub := &revocationCoordinator{}
	server := grpc.NewServer()
	fleetv1.RegisterFleetSyncServer(server, stub)
	l, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = server.Serve(l) }()
	t.Cleanup(server.Stop)
	c, err := fleet.Dial(fleet.DialOptions{Address: l.Addr().String(), Credential: "mfl_secret"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()

	got, err := c.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	stub.mu.Lock()
	capable := append([]bool(nil), stub.capable...)
	revisions := append([]bool(nil), stub.revisions...)
	stub.mu.Unlock()
	if len(revisions) != 1 || !revisions[0] {
		t.Fatalf("supports_effective_revisions = %v, want true", revisions)
	}
	if len(capable) != 1 || !capable[0] {
		t.Fatalf("supports_secret_revocations = %v, want true", capable)
	}
	if len(got.SecretRevocations) != 2 || got.SecretRevocations[1].VersionID != "sv_02" {
		t.Fatalf("revocations = %+v, want the set the coordinator sent", got.SecretRevocations)
	}
	if err := got.Verify(); err != nil {
		t.Fatalf("a snapshot with revocations does not verify after crossing the wire: %v", err)
	}
}
