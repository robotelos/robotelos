//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsync_test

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
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	grpcstatus "google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/encoding/protojson"

	fleetv1 "github.com/robotelos/robotelos/api/robotelos/fleet/v1"
	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/fleetlink"
	"github.com/robotelos/robotelos/runtime/controlplane/fleetsync"
	"github.com/robotelos/robotelos/runtime/controlplane/models"
	"github.com/robotelos/robotelos/runtime/controlplane/platformtest/stack"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
)

// The secret revocations of a fleet's snapshot, built from the control database (plan-secrets-3b.md, step A5) and served
// on every transport by the real coordinator, with the fleet's credential.

// oldAgentDigest is the computation of an agent built before revocations existed: items and pools, nothing else.
func oldAgentDigest(s fleet.Snapshot) string {
	body, _ := json.Marshal(struct {
		Items []fleet.Item `json:"items"`
		Pools []fleet.Pool `json:"pools"`
	}{s.Items, s.Pools})
	sum := sha256.Sum256(body)
	return "sha256:" + hex.EncodeToString(sum[:])
}

type revocationRig struct {
	s     *stack.Stack
	tn    stack.Tenant
	fleet platformtest.Fleet
	grpc  fleetv1.FleetSyncClient
	url   string
}

// newRevocationRig is a tenant with a deployed agent on a nonprod fleet, served by the coordinator over gRPC (in memory)
// and over its HTTP gateway.
func newRevocationRig(t *testing.T) *revocationRig {
	t.Helper()
	s := stack.New(t)
	tn := s.NewTenant()
	fl := s.Env.NewFleet("nonprod", tn.Account)
	a, _ := s.Publish(t, tn, "support")
	deployDev(t, s, tn, a.ID, 1, 0)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	listener := bufconn.Listen(1 << 20)
	server := s.Coordinator.GRPCServer(logger)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)
	conn, err := grpc.NewClient("passthrough:///fleet-test",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	gw, err := s.Coordinator.NewGateway(logger)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(gw.Close)
	web := httptest.NewServer(gw.Handler)
	t.Cleanup(web.Close)
	return &revocationRig{s: s, tn: tn, fleet: fl, grpc: fleetv1.NewFleetSyncClient(conn), url: web.URL}
}

// grant records a version delivered to the fleets in the environment and returns its id.
func (r *revocationRig) grant(account, environment, ref string, fleets ...string) string {
	r.s.Env.T.Helper()
	v := uuid.NewString()
	for _, f := range fleets {
		r.s.Env.Exec(`INSERT INTO secret_versions (account_id, fleet_id, environment, secret_ref, version_id) VALUES ($1, $2, $3, $4, $5)`, account, f, environment, ref, v)
	}
	return v
}

// revoke records the revocation of a version, requested the given time ago.
func (r *revocationRig) revoke(account, environment, ref, version string, ago time.Duration) {
	r.s.Env.T.Helper()
	r.s.Env.Exec(`INSERT INTO secret_revocations (account_id, environment, secret_ref, version_id, requested_by, requested_at)
		VALUES ($1, $2, $3, $4, $5, now() - make_interval(secs => $6))`, account, environment, ref, version, uuid.NewString(), ago.Seconds())
}

func (r *revocationRig) state(account, fleetID, environment, ref, version, state string) {
	r.s.Env.T.Helper()
	r.s.Env.Exec(`INSERT INTO secret_version_states (account_id, fleet_id, environment, secret_ref, version_id, state) VALUES ($1, $2, $3, $4, $5, $6)`,
		account, fleetID, environment, ref, version, state)
}

// fetch gets the snapshot on one transport, as the given agent asks for it, and decodes it as an agent does.
func (r *revocationRig) fetch(t *testing.T, transport string, capable bool) fleet.Snapshot {
	t.Helper()
	ctx := r.s.Env.Ctx()
	req := &fleetv1.GetSnapshotRequest{SupportsSecretRevocations: capable}
	var got *fleetv1.Snapshot
	var err error
	switch transport {
	case "grpc":
		got, err = r.grpc.GetSnapshot(metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+r.fleet.Token), req)
	case "http":
		var c *fleetlink.GatewayClient
		if c, err = fleetlink.NewGatewayClient(fleetlink.ClientOptions{URL: r.url, Credential: r.fleet.Token}); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = c.Close() }()
		got, err = c.GetSnapshot(ctx, req)
	case "http-raw":
		// What a gateway client of before the capability sends: a plain GET without any parameter.
		got, err = rawGatewaySnapshot(ctx, r.url, r.fleet.Token)
	default:
		t.Fatalf("unknown transport %q", transport)
	}
	if err != nil {
		t.Fatalf("GetSnapshot on %s: %v", transport, err)
	}
	return fleet.SnapshotFromProto(got)
}

func rawGatewaySnapshot(ctx context.Context, base, token string) (*fleetv1.Snapshot, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/fleet/snapshot", http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("build the snapshot request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("get the snapshot: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read the snapshot: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("get the snapshot: %s: %s", resp.Status, raw)
	}
	out := &fleetv1.Snapshot{}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(raw, out); err != nil {
		return nil, fmt.Errorf("decode the snapshot: %w", err)
	}
	return out, nil
}

// twoRevocations revokes two versions held by the rig's fleet and returns them in snapshot order.
func (r *revocationRig) twoRevocations() []fleet.SecretRevocation {
	acct := r.tn.Account.ID
	refA, refB := models.SecretRefOf("00000000-0000-0000-0000-00000000000a"), models.SecretRefOf("00000000-0000-0000-0000-00000000000b")
	vA, vB := r.grant(acct, "dev", refA, r.fleet.ID), r.grant(acct, "dev", refB, r.fleet.ID)
	r.revoke(acct, "dev", refB, vB, 0)
	r.revoke(acct, "dev", refA, vA, 0)
	return []fleet.SecretRevocation{
		{AccountID: acct, Environment: "dev", SecretRef: refA, VersionID: vA},
		{AccountID: acct, Environment: "dev", SecretRef: refB, VersionID: vB},
	}
}

// An agent that does not say it handles revocations gets a snapshot without them whose digest is over what it got: its
// Verify, which knows only items and pools, passes on every transport although the fleet has revocations.
func TestAnOldAgentVerifiesTheSnapshotOfAFleetWithRevocationsOnEveryTransport(t *testing.T) {
	r := newRevocationRig(t)
	r.twoRevocations()
	full := r.fetch(t, "grpc", true)
	if len(full.SecretRevocations) != 2 {
		t.Fatalf("the fleet's snapshot holds %d revocations, want 2 (the old-agent case must be tested with a non-empty set)", len(full.SecretRevocations))
	}
	for _, transport := range []string{"grpc", "http", "http-raw"} {
		t.Run(transport, func(t *testing.T) {
			got := r.fetch(t, transport, false)
			if len(got.SecretRevocations) != 0 {
				t.Fatalf("an agent without the capability got revocations: %+v", got.SecretRevocations)
			}
			if got.Digest != oldAgentDigest(got) {
				t.Fatalf("digest = %s, want what an old agent computes over items and pools, %s", got.Digest, oldAgentDigest(got))
			}
			if err := got.Verify(); err != nil {
				t.Fatalf("the old agent's Verify fails: %v", err)
			}
			if got.FleetID != full.FleetID || got.Revision != full.Revision || got.ControlEpoch != full.ControlEpoch || len(got.Items) != 1 || len(got.Items) != len(full.Items) {
				t.Fatalf("the snapshot lost more than its revocations: %+v", got)
			}
		})
	}
}

// An agent that says it handles revocations gets the whole list, and the digest, which covers it, verifies.
func TestACapableAgentReceivesTheRevocationsAndVerifiesOnEveryTransport(t *testing.T) {
	r := newRevocationRig(t)
	want := r.twoRevocations()
	for _, transport := range []string{"grpc", "http"} {
		t.Run(transport, func(t *testing.T) {
			got := r.fetch(t, transport, true)
			if len(got.SecretRevocations) != 2 || got.SecretRevocations[0] != want[0] || got.SecretRevocations[1] != want[1] {
				t.Fatalf("revocations = %+v, want %+v", got.SecretRevocations, want)
			}
			if err := got.Verify(); err != nil {
				t.Fatalf("the capable agent's Verify fails: %v", err)
			}
			if got.Digest == oldAgentDigest(got) {
				t.Fatal("the digest does not cover the revocations")
			}
		})
	}
}

// A fleet without revocations gets the same snapshot whether the agent says it handles them or not, and its digest is the
// one of items and pools alone (the golden rule of step 0a).
func TestWithoutRevocationsBothAgentsGetTheSameDigest(t *testing.T) {
	r := newRevocationRig(t)
	for _, transport := range []string{"grpc", "http"} {
		for _, capable := range []bool{false, true} {
			got := r.fetch(t, transport, capable)
			if got.SecretRevocations != nil || got.Digest != oldAgentDigest(got) || got.Verify() != nil {
				t.Fatalf("%s capable=%v: digest = %s, want %s", transport, capable, got.Digest, oldAgentDigest(got))
			}
		}
	}
}

// The list is in a stable order (account, environment, reference, version) whatever the order of the rows.
func TestTheRevocationsAreInAStableOrder(t *testing.T) {
	r := newRevocationRig(t)
	acct := r.tn.Account.ID
	r.tn.Account.EnableEnvironment("stg")
	var want []fleet.SecretRevocation
	for _, env := range []string{"stg", "dev"} {
		for _, id := range []string{"00000000-0000-0000-0000-0000000000c2", "00000000-0000-0000-0000-0000000000c1"} {
			ref := models.SecretRefOf(id)
			v := r.grant(acct, env, ref, r.fleet.ID)
			r.revoke(acct, env, ref, v, 0)
			want = append(want, fleet.SecretRevocation{AccountID: acct, Environment: env, SecretRef: ref, VersionID: v})
		}
	}
	got, err := r.s.Coordinator.Snapshot(r.s.Env.Ctx(), r.fleet.ID)
	if err != nil {
		t.Fatal(err)
	}
	order := []int{3, 2, 1, 0} // dev before stg, c1 before c2
	if len(got.SecretRevocations) != 4 {
		t.Fatalf("revocations = %+v", got.SecretRevocations)
	}
	for i, j := range order {
		if got.SecretRevocations[i] != want[j] {
			t.Errorf("position %d = %+v, want %+v", i, got.SecretRevocations[i], want[j])
		}
	}
	again, err := r.s.Coordinator.Snapshot(r.s.Env.Ctx(), r.fleet.ID)
	if err != nil || again.Digest != got.Digest {
		t.Errorf("a second snapshot: digest %s -> %s (%v)", got.Digest, again.Digest, err)
	}
}

// A fleet gets only the revocations of versions it holds: not another fleet's of the same account, not another account's,
// even when that account is granted to it too.
func TestAnotherFleetsAndAnotherAccountsRevocationsAreAbsent(t *testing.T) {
	r := newRevocationRig(t)
	acct := r.tn.Account.ID
	other := r.s.NewTenant()
	r.s.Env.Grant(r.fleet, other.Account)
	sibling := r.s.Env.NewFleet("nonprod", r.tn.Account)
	foreignFleet := r.s.Env.NewFleet("nonprod", other.Account)
	own := r.twoRevocations()
	ref := models.SecretRefOf(uuid.NewString())
	vSibling := r.grant(acct, "dev", ref, sibling.ID)
	r.revoke(acct, "dev", ref, vSibling, 0)
	otherRef := models.SecretRefOf(uuid.NewString())
	vOther := r.grant(other.Account.ID, "dev", otherRef, foreignFleet.ID)
	r.revoke(other.Account.ID, "dev", otherRef, vOther, 0)

	got, err := r.s.Coordinator.Snapshot(r.s.Env.Ctx(), r.fleet.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.SecretRevocations) != 2 || got.SecretRevocations[0] != own[0] || got.SecretRevocations[1] != own[1] {
		t.Fatalf("revocations = %+v, want only the fleet's own %+v", got.SecretRevocations, own)
	}
	sib, err := r.s.Coordinator.Snapshot(r.s.Env.Ctx(), sibling.ID)
	if err != nil || len(sib.SecretRevocations) != 1 || sib.SecretRevocations[0].VersionID != vSibling {
		t.Fatalf("the sibling's revocations = %+v (%v)", sib.SecretRevocations, err)
	}
}

// Retention is per fleet: an entry leaves this fleet's snapshot only when this fleet applied it and it is older than
// RevocationSnapshotRetention; never otherwise.
func TestRetentionDropsOnlyOldEntriesThisFleetApplied(t *testing.T) {
	r := newRevocationRig(t)
	acct := r.tn.Account.ID
	sibling := r.s.Env.NewFleet("nonprod", r.tn.Account)
	old := fleetsync.RevocationSnapshotRetention + time.Hour
	if fleetsync.RevocationSnapshotRetention != 30*24*time.Hour {
		t.Errorf("RevocationSnapshotRetention = %s, want 30 days", fleetsync.RevocationSnapshotRetention)
	}
	versions := map[string]string{}
	add := func(name string, ago time.Duration, ownState, siblingState string) {
		ref := models.SecretRefOf(uuid.NewString())
		v := r.grant(acct, "dev", ref, r.fleet.ID, sibling.ID)
		r.revoke(acct, "dev", ref, v, ago)
		if ownState != "" {
			r.state(acct, r.fleet.ID, "dev", ref, v, ownState)
		}
		if siblingState != "" {
			r.state(acct, sibling.ID, "dev", ref, v, siblingState)
		}
		versions[name] = v
	}
	add("old, not reported", old, "", "")
	add("old, requested", old, "REQUESTED", "APPLIED")
	add("old, unresolved", old, "UNRESOLVED", "")
	add("old, applied by the sibling only", old, "", "APPLIED")
	add("recent, applied", time.Hour, "APPLIED", "APPLIED")
	add("old, applied", old, "APPLIED", "")

	got, err := r.s.Coordinator.Snapshot(r.s.Env.Ctx(), r.fleet.ID)
	if err != nil {
		t.Fatal(err)
	}
	present := map[string]bool{}
	for _, e := range got.SecretRevocations {
		present[e.VersionID] = true
	}
	for name, v := range versions {
		if want := name != "old, applied"; present[v] != want {
			t.Errorf("%s: in the snapshot = %v, want %v", name, present[v], want)
		}
	}
	// The sibling never applied "old, applied", so it keeps it.
	sib, err := r.s.Coordinator.Snapshot(r.s.Env.Ctx(), sibling.ID)
	if err != nil {
		t.Fatal(err)
	}
	kept := false
	for _, e := range sib.SecretRevocations {
		kept = kept || e.VersionID == versions["old, applied"]
		if e.VersionID == versions["old, requested"] || e.VersionID == versions["old, applied by the sibling only"] {
			t.Errorf("the sibling keeps %s, which it applied long ago", e.VersionID)
		}
	}
	if !kept {
		t.Error("the sibling lost a revocation it never applied")
	}
}

// Revocations go through the wire form and come back unchanged.
func TestRevocationsSurviveTheWireForm(t *testing.T) {
	r := newRevocationRig(t)
	r.twoRevocations()
	snap, err := r.s.Coordinator.Snapshot(r.s.Env.Ctx(), r.fleet.ID)
	if err != nil {
		t.Fatal(err)
	}
	got := fleet.SnapshotFromProto(fleetsync.SnapshotToProto(snap))
	if err := got.Verify(); err != nil {
		t.Fatalf("the snapshot after the wire does not verify: %v", err)
	}
	if len(got.SecretRevocations) != 2 || got.SecretRevocations[1] != snap.SecretRevocations[1] {
		t.Fatalf("revocations after the wire = %+v", got.SecretRevocations)
	}
}

// ReportSecrets is always sequenced: a report without an epoch or with a sequence below 1 is refused before anything is
// read or written.
func TestReportSecretsNeedsAnEpochAndASequence(t *testing.T) {
	r := newRevocationRig(t)
	ctx := metadata.AppendToOutgoingContext(r.s.Env.Ctx(), "authorization", "Bearer "+r.fleet.Token)
	for name, req := range map[string]*fleetv1.ReportSecretsRequest{
		"empty":          {},
		"no epoch":       {Seq: 1},
		"no sequence":    {Epoch: "e"},
		"a sequence < 1": {Epoch: "e", Seq: -1},
	} {
		if _, err := r.grpc.ReportSecrets(ctx, req); grpcstatus.Code(err) != codes.InvalidArgument {
			t.Errorf("%s: ReportSecrets = %v, want InvalidArgument", name, err)
		}
	}
}
