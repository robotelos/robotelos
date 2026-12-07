// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/encoding/protojson"

	fleetv1 "github.com/robotelos/robotelos/api/robotelos/fleet/v1"
	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/fleetlink"
)

// revokingSnapshot is what the snapshot builder gives for a fleet with two revoked secret versions: the digest covers
// the items, the pools and the revocations.
func revokingSnapshot(t *testing.T) fleet.Snapshot {
	t.Helper()
	snap := connectionsSnapshot(t, true)
	snap.SecretRevocations = []fleet.SecretRevocation{
		{AccountID: "acc-1", Environment: "dev", SecretRef: "secret://mcp-bindings/b-1", VersionID: "sv_01"},
		{AccountID: "acc-1", Environment: "dev", SecretRef: "secret://models/m-1", VersionID: "sv_02"},
	}
	snap.Digest = snap.ComputeDigest()
	return snap
}

// oldAgentDigest is the computation of an agent built before revocations existed: items and pools, nothing else.
func oldAgentDigest(s fleet.Snapshot) string {
	body, _ := json.Marshal(struct {
		Items []fleet.Item `json:"items"`
		Pools []fleet.Pool `json:"pools"`
	}{s.Items, s.Pools})
	sum := sha256.Sum256(body)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// syncRig serves the FleetSync handlers of this package for one fixed snapshot, over gRPC in memory and over the
// gateway mapping on HTTP/1.1, without authentication (the coordinator's authentication is in the end-to-end tests).
type syncRig struct {
	grpc fleetv1.FleetSyncClient
	url  string
}

func startSyncRig(t *testing.T, snap fleet.Snapshot) syncRig {
	t.Helper()
	listener := bufconn.Listen(1 << 20)
	server := grpc.NewServer()
	fleetv1.RegisterFleetSyncServer(server, &grpcService{
		log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		snapshot: func(context.Context, string) (fleet.Snapshot, error) { return snap, nil },
	})
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)
	conn, err := grpc.NewClient("passthrough:///fleet-test",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	mux, err := gatewayMux(context.Background(), conn)
	if err != nil {
		t.Fatal(err)
	}
	web := httptest.NewServer(mux)
	t.Cleanup(web.Close)
	return syncRig{grpc: fleetv1.NewFleetSyncClient(conn), url: web.URL}
}

// fetch gets the snapshot on one transport, as the given agent asks for it, and decodes it as an agent does.
func (r syncRig) fetch(t *testing.T, transport string, capable bool) fleet.Snapshot {
	t.Helper()
	ctx := context.Background()
	req := &fleetv1.GetSnapshotRequest{SupportsSecretRevocations: capable}
	var got *fleetv1.Snapshot
	var err error
	switch transport {
	case "grpc":
		got, err = r.grpc.GetSnapshot(ctx, req)
	case "http":
		var c *fleetlink.GatewayClient
		if c, err = fleetlink.NewGatewayClient(fleetlink.ClientOptions{URL: r.url, Credential: "fleet-test"}); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = c.Close() }()
		got, err = c.GetSnapshot(ctx, req)
	case "http-raw":
		// What a gateway client of before the capability sends: a plain GET without any parameter.
		got, err = rawGatewaySnapshot(ctx, r.url)
	default:
		t.Fatalf("unknown transport %q", transport)
	}
	if err != nil {
		t.Fatalf("GetSnapshot on %s: %v", transport, err)
	}
	return fleet.SnapshotFromProto(got)
}

func rawGatewaySnapshot(ctx context.Context, base string) (*fleetv1.Snapshot, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/fleet/snapshot", http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("build the snapshot request: %w", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("get the snapshot: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read the snapshot: %w", err)
	}
	out := &fleetv1.Snapshot{}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(raw, out); err != nil {
		return nil, fmt.Errorf("decode the snapshot: %w", err)
	}
	return out, nil
}

// An agent that does not say it handles revocations gets a snapshot without them whose digest is over what it got: its
// Verify, which knows only items and pools, passes on every transport although the fleet has revocations.
func TestAnOldAgentVerifiesTheSnapshotOfAFleetWithRevocationsOnEveryTransport(t *testing.T) {
	snap := revokingSnapshot(t)
	rig := startSyncRig(t, snap)
	for _, transport := range []string{"grpc", "http", "http-raw"} {
		t.Run(transport, func(t *testing.T) {
			got := rig.fetch(t, transport, false)
			if len(got.SecretRevocations) != 0 {
				t.Fatalf("an agent without the capability got revocations: %+v", got.SecretRevocations)
			}
			if got.Digest != oldAgentDigest(got) {
				t.Fatalf("digest = %s, want what an old agent computes over items and pools, %s", got.Digest, oldAgentDigest(got))
			}
			if err := got.Verify(); err != nil {
				t.Fatalf("the old agent's Verify fails: %v", err)
			}
			if got.FleetID != snap.FleetID || got.Revision != snap.Revision || got.ControlEpoch != snap.ControlEpoch || len(got.Items) != 1 || len(got.Items[0].Connections) != 1 {
				t.Fatalf("the snapshot lost more than its revocations: %+v", got)
			}
		})
	}
}

// An agent that says it handles revocations gets the whole list, and the digest, which covers it, verifies.
func TestACapableAgentReceivesTheRevocationsAndVerifiesOnEveryTransport(t *testing.T) {
	snap := revokingSnapshot(t)
	rig := startSyncRig(t, snap)
	for _, transport := range []string{"grpc", "http"} {
		t.Run(transport, func(t *testing.T) {
			got := rig.fetch(t, transport, true)
			if len(got.SecretRevocations) != 2 || got.SecretRevocations[0] != snap.SecretRevocations[0] || got.SecretRevocations[1] != snap.SecretRevocations[1] {
				t.Fatalf("revocations = %+v, want %+v", got.SecretRevocations, snap.SecretRevocations)
			}
			if got.Digest != snap.Digest {
				t.Fatalf("digest = %s, want the builder's %s", got.Digest, snap.Digest)
			}
			if err := got.Verify(); err != nil {
				t.Fatalf("the capable agent's Verify fails: %v", err)
			}
		})
	}
}

// A fleet without revocations gets the same snapshot whether the agent says it handles them or not.
func TestWithoutRevocationsBothAgentsGetTheSameDigest(t *testing.T) {
	snap := connectionsSnapshot(t, true)
	rig := startSyncRig(t, snap)
	for _, transport := range []string{"grpc", "http"} {
		for _, capable := range []bool{false, true} {
			got := rig.fetch(t, transport, capable)
			if got.Digest != snap.Digest || got.Digest != oldAgentDigest(got) || got.Verify() != nil {
				t.Fatalf("%s capable=%v: digest = %s, want %s", transport, capable, got.Digest, snap.Digest)
			}
		}
	}
}

// Revocations go through the wire form and come back unchanged.
func TestRevocationsSurviveTheWireForm(t *testing.T) {
	snap := revokingSnapshot(t)
	got := fleet.SnapshotFromProto(SnapshotToProto(snap))
	if err := got.Verify(); err != nil {
		t.Fatalf("the snapshot after the wire does not verify: %v", err)
	}
	if len(got.SecretRevocations) != 2 || got.SecretRevocations[1] != snap.SecretRevocations[1] {
		t.Fatalf("revocations after the wire = %+v", got.SecretRevocations)
	}
	if empty := fleet.SnapshotFromProto(SnapshotToProto(connectionsSnapshot(t, false))); empty.SecretRevocations != nil {
		t.Fatalf("a snapshot without revocations decodes a list: %+v", empty.SecretRevocations)
	}
}

// ReportSecrets is served (step 0d of slice 3b) and is always sequenced: a report without an epoch or with a sequence
// below 1 is refused before anything is read or written. What it writes is tested against PostgreSQL.
func TestReportSecretsNeedsAnEpochAndASequence(t *testing.T) {
	rig := startSyncRig(t, connectionsSnapshot(t, false))
	for name, req := range map[string]*fleetv1.ReportSecretsRequest{
		"empty":          {},
		"no epoch":       {Seq: 1},
		"no sequence":    {Epoch: "e"},
		"a sequence < 1": {Epoch: "e", Seq: -1},
	} {
		if _, err := rig.grpc.ReportSecrets(context.Background(), req); status.Code(err) != codes.InvalidArgument {
			t.Errorf("%s: ReportSecrets = %v, want InvalidArgument", name, err)
		}
	}
}
