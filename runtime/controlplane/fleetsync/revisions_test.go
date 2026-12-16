//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsync_test

import (
	"testing"

	"google.golang.org/grpc/metadata"

	fleetv1 "github.com/robotelos/robotelos/api/robotelos/fleet/v1"
	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/fleetlink"
)

// fetchRevisions gets the snapshot as an agent that does or does not verify effective revisions asks for it.
func (r *revocationRig) fetchRevisions(t *testing.T, transport string, capable bool) fleet.Snapshot {
	t.Helper()
	ctx := r.s.Env.Ctx()
	req := &fleetv1.GetSnapshotRequest{SupportsSecretRevocations: true, SupportsEffectiveRevisions: capable}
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
		got, err = rawGatewaySnapshot(ctx, r.url, r.fleet.Token)
	}
	if err != nil {
		t.Fatalf("GetSnapshot on %s: %v", transport, err)
	}
	return fleet.SnapshotFromProto(got)
}

// A capable agent gets the revision the control plane computed for the slot, and it is the one the agent recomputes; an
// older agent gets none and a digest it verifies, on every transport.
func TestTheSnapshotCarriesARevisionOnlyForACapableAgent(t *testing.T) {
	r := newRevocationRig(t)
	for _, transport := range []string{"grpc", "http"} {
		got := r.fetchRevisions(t, transport, true)
		if len(got.Items) != 1 {
			t.Fatalf("%s: items = %d, want 1", transport, len(got.Items))
		}
		want, err := got.Items[0].StableRevision()
		if err != nil || got.Items[0].EffectiveRevision != want {
			t.Fatalf("%s: revision = %q, want the recomputed %q (%v)", transport, got.Items[0].EffectiveRevision, want, err)
		}
		if err := got.Verify(); err != nil {
			t.Fatalf("%s: the capable agent's Verify fails: %v", transport, err)
		}
	}
	for _, transport := range []string{"grpc", "http", "http-raw"} {
		got := r.fetchRevisions(t, transport, false)
		if len(got.Items) != 1 || got.Items[0].EffectiveRevision != "" {
			t.Fatalf("%s: an older agent got a revision: %+v", transport, got.Items)
		}
		if err := got.Verify(); err != nil || got.Digest != oldAgentDigest(got) {
			t.Fatalf("%s: the older agent's Verify fails: %v", transport, err)
		}
	}
}

// What a fleet reports about the revisions its runtime stored is kept with its observation, on the unary report and on
// the sequenced one.
func TestReportedRevisionsAreStored(t *testing.T) {
	r := newRevocationRig(t)
	snap := r.fetchRevisions(t, "grpc", true)
	it := snap.Items[0]
	ctx := metadata.AppendToOutgoingContext(r.s.Env.Ctx(), "authorization", "Bearer "+r.fleet.Token)
	report := &fleetv1.StatusReport{
		AccountId: it.AccountID, AgentId: it.AgentID, Environment: it.Environment,
		Generation: it.Generation, Phase: "Ready", Digest: it.Digest, EffectiveRevision: it.EffectiveRevision,
	}
	if _, err := r.grpc.ReportStatus(ctx, &fleetv1.ReportStatusRequest{Reports: []*fleetv1.StatusReport{report}}); err != nil {
		t.Fatal(err)
	}
	if n := r.s.Env.Count(`SELECT count(*) FROM agent_rollout_observations WHERE fleet_id = $1 AND observed_effective_revision = $2
		AND observed_candidate_effective_revision = ''`, r.fleet.ID, it.EffectiveRevision); n != 1 {
		t.Fatalf("observations with the reported revision = %d, want 1", n)
	}
	if _, err := r.grpc.ReportStatus(ctx, &fleetv1.ReportStatusRequest{Epoch: "e1", Seq: 1, Reports: []*fleetv1.StatusReport{report}}); err != nil {
		t.Fatal(err)
	}
	if n := r.s.Env.Count(`SELECT count(*) FROM fleet_observed_objects WHERE fleet_id = $1 AND kind = 'release' AND effective_revision = $2`,
		r.fleet.ID, it.EffectiveRevision); n != 1 {
		t.Fatalf("observed objects with the reported revision = %d, want 1", n)
	}
}

// A report that changes only the revision a fleet stored is a transition: the event trail records it once.
func TestARevisionOnlyChangeIsAFleetEvent(t *testing.T) {
	r := newRevocationRig(t)
	it := r.fetchRevisions(t, "grpc", true).Items[0]
	ctx := metadata.AppendToOutgoingContext(r.s.Env.Ctx(), "authorization", "Bearer "+r.fleet.Token)
	events := func() int64 {
		return r.s.Env.Count(`SELECT count(*) FROM fleet_events WHERE fleet_id = $1 AND kind = 'release.phase'`, r.fleet.ID)
	}
	report := func(revision string) {
		t.Helper()
		if _, err := r.grpc.ReportStatus(ctx, &fleetv1.ReportStatusRequest{Reports: []*fleetv1.StatusReport{{
			AccountId: it.AccountID, AgentId: it.AgentID, Environment: it.Environment,
			Generation: it.Generation, Phase: "Ready", Digest: it.Digest, EffectiveRevision: revision,
		}}}); err != nil {
			t.Fatal(err)
		}
	}
	report("")
	before := events()
	report(it.EffectiveRevision)
	if got := events(); got != before+1 {
		t.Fatalf("events after a revision-only change = %d, want %d", got, before+1)
	}
	report(it.EffectiveRevision)
	if got := events(); got != before+1 {
		t.Fatalf("events after an unchanged report = %d, want %d", got, before+1)
	}
}

// What the control plane reads back about a fleet's releases carries the revisions the fleet reported.
func TestObservedReturnsTheReportedRevisions(t *testing.T) {
	r := newRevocationRig(t)
	it := r.fetchRevisions(t, "grpc", true).Items[0]
	ctx := metadata.AppendToOutgoingContext(r.s.Env.Ctx(), "authorization", "Bearer "+r.fleet.Token)
	if _, err := r.grpc.ReportStatus(ctx, &fleetv1.ReportStatusRequest{Epoch: "e1", Seq: 1, Reports: []*fleetv1.StatusReport{{
		AccountId: it.AccountID, AgentId: it.AgentID, Environment: it.Environment,
		Generation: it.Generation, Phase: "Ready", Digest: it.Digest, EffectiveRevision: it.EffectiveRevision, CandidateEffectiveRevision: "",
	}}}); err != nil {
		t.Fatal(err)
	}
	got, err := r.s.Coordinator.Observed(r.s.Env.Ctx(), r.fleet.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range got.Objects {
		if o.Kind == "release" {
			if o.EffectiveRevision != it.EffectiveRevision || o.CandidateEffectiveRevision != "" {
				t.Fatalf("observed release = %+v, want the reported revision %s", o, it.EffectiveRevision)
			}
			return
		}
	}
	t.Fatalf("no observed release in %+v", got.Objects)
}
