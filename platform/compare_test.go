// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platform_test

import (
	"testing"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/platform"
)

const digestA, digestB = "sha256:aaaa", "sha256:bbbb"

func desired(generation int64, phase string, obs ...*controlplanev1.FleetObservation) *controlplanev1.DeploymentStatus {
	return &controlplanev1.DeploymentStatus{Version: 3, Digest: digestA, DesiredGeneration: generation, DesiredState: "ACTIVE", Phase: phase, Observations: obs}
}

func obs(fleet string, generation int64, phase, digest string) *controlplanev1.FleetObservation {
	return &controlplanev1.FleetObservation{FleetId: fleet, Generation: generation, Phase: phase, Digest: digest}
}

func TestCompareSeparatesWhetherAFleetHasTheReleaseFromWhetherItIsHealthy(t *testing.T) {
	for name, tc := range map[string]struct {
		in     *controlplanev1.DeploymentStatus
		sync   platform.Sync
		health platform.Health
		behind []string
	}{
		"nothing deployed":                    {nil, platform.NotDeployed, platform.Missing, nil},
		"deployed and no fleet has reported":  {desired(2, "Accepted"), platform.Unknown, platform.Progressing, nil},
		"every fleet has it and is ready":     {desired(2, "Ready", obs("f1", 2, "Ready", digestA), obs("f2", 2, "Ready", digestA)), platform.Synced, platform.Healthy, nil},
		"a fleet still has the old release":   {desired(3, "Progressing", obs("f1", 3, "Ready", digestA), obs("f2", 2, "Ready", digestB)), platform.OutOfSync, platform.Progressing, []string{"f2"}},
		"it has it but is not ready yet":      {desired(2, "Applied", obs("f1", 2, "Applied", digestA)), platform.Synced, platform.Progressing, nil},
		"synced and degraded are different":   {desired(2, "Degraded", obs("f1", 2, "Degraded", digestA)), platform.Synced, platform.Degraded, nil},
		"the same generation, another digest": {desired(2, "Degraded", obs("f1", 2, "Ready", digestB)), platform.OutOfSync, platform.Degraded, []string{"f1"}},
		"a fleet ahead of the desired state":  {desired(2, "Ready", obs("f1", 5, "Ready", digestA)), platform.OutOfSync, platform.Healthy, []string{"f1"}},
		"an unknown phase":                    {desired(2, "Mystery", obs("f1", 2, "Ready", digestA)), platform.Synced, platform.UnknownHealth, nil},
	} {
		got := platform.Compare(tc.in)
		if got.Sync != tc.sync || got.Health != tc.health {
			t.Errorf("%s: sync %s health %s, want %s %s", name, got.Sync, got.Health, tc.sync, tc.health)
		}
		var behind []string
		for _, f := range got.Fleets {
			if !f.InSync {
				behind = append(behind, f.FleetID)
			}
		}
		if len(behind) != len(tc.behind) || (len(behind) > 0 && behind[0] != tc.behind[0]) {
			t.Errorf("%s: fleets out of sync = %v, want %v", name, behind, tc.behind)
		}
	}
}

func TestCompareReportsARevokedDeploymentAsNotServingAndKeepsTheSyncAnswer(t *testing.T) {
	in := desired(4, "Ready", obs("f1", 4, "Ready", digestA))
	in.DesiredState = "REVOKED"
	got := platform.Compare(in)
	if got.Health != platform.Missing || got.Sync != platform.Synced || !got.Revoked {
		t.Fatalf("revoked = %+v, want Missing, Synced and Revoked", got)
	}
}

func TestCompareOrdersFleetsByIDSoTheViewDoesNotFlicker(t *testing.T) {
	got := platform.Compare(desired(2, "Ready", obs("f3", 2, "Ready", digestA), obs("f1", 2, "Ready", digestA), obs("f2", 2, "Ready", digestA)))
	if len(got.Fleets) != 3 || got.Fleets[0].FleetID != "f1" || got.Fleets[2].FleetID != "f3" {
		t.Fatalf("fleets = %+v", got.Fleets)
	}
}

func TestCompareDoesNotChangeItsInput(t *testing.T) {
	in := desired(2, "Ready", obs("f2", 2, "Ready", digestA), obs("f1", 2, "Ready", digestA))
	platform.Compare(in)
	if in.GetObservations()[0].GetFleetId() != "f2" {
		t.Fatal("Compare sorted the caller's observations in place")
	}
}

func FuzzCompareAnswersConsistently(f *testing.F) {
	f.Add(int64(2), "Ready", int64(2), "Ready", digestA, digestA)
	f.Add(int64(0), "", int64(-1), "", "", "x")
	f.Fuzz(func(t *testing.T, desired int64, phase string, gen int64, fleetPhase, desiredDigest, digest string) {
		in := &controlplanev1.DeploymentStatus{
			DesiredGeneration: desired, Digest: desiredDigest, DesiredState: "ACTIVE", Phase: phase,
			Observations: []*controlplanev1.FleetObservation{{FleetId: "f", Generation: gen, Phase: fleetPhase, Digest: digest}},
		}
		got := platform.Compare(in)
		inSync := gen == desired && digest == desiredDigest
		if got.Fleets[0].InSync != inSync {
			t.Fatalf("fleet in sync = %v, want %v (desired %d/%q, observed %d/%q)", got.Fleets[0].InSync, inSync, desired, desiredDigest, gen, digest)
		}
		if inSync != (got.Sync == platform.Synced) {
			t.Fatalf("a single fleet that is in sync = %v gives sync %s", inSync, got.Sync)
		}
		switch got.Sync {
		case platform.Synced, platform.OutOfSync:
		default:
			t.Fatalf("with one observation the sync answer is %s", got.Sync)
		}
	})
}
