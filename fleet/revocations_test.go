// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleet_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/fleet"
)

func revocations() []fleet.SecretRevocation {
	return []fleet.SecretRevocation{
		{AccountID: "acc-1", Environment: "dev", SecretRef: "secret://models/m-1", VersionID: "sv_01"},
		{AccountID: "acc-1", Environment: "prod", SecretRef: "secret://mcp-bindings/b-1", VersionID: "sv_02"},
	}
}

// legacyDigest is the computation of an agent built before revocations existed: items and pools, nothing else.
func legacyDigest(s fleet.Snapshot) string {
	body, _ := json.Marshal(struct {
		Items []fleet.Item `json:"items"`
		Pools []fleet.Pool `json:"pools"`
	}{s.Items, s.Pools})
	sum := sha256.Sum256(body)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// An empty list, nil or not, leaves the digest exactly as it is today.
func TestAnEmptyRevocationListKeepsTheGoldenDigest(t *testing.T) {
	for name, list := range map[string][]fleet.SecretRevocation{"nil": nil, "empty": {}} {
		t.Run(name, func(t *testing.T) {
			g := loadGolden(t)
			g.Snapshot.SecretRevocations = list
			if got := g.Snapshot.ComputeDigest(); got != g.Digest {
				t.Fatalf("digest with an %s revocation list = %s, want the golden %s", name, got, g.Digest)
			}
		})
	}
}

// Revocations are covered by the digest when there are any: a list removed or changed on the way is detected.
func TestRevocationsAreCoveredByTheDigest(t *testing.T) {
	g := loadGolden(t)
	snap := g.Snapshot
	snap.SecretRevocations = revocations()
	snap.Digest = snap.ComputeDigest()
	if snap.Digest == g.Digest {
		t.Fatal("a snapshot with revocations has the digest of one without")
	}
	if err := snap.Verify(); err != nil {
		t.Fatalf("a snapshot with revocations does not verify: %v", err)
	}

	dropped := snap
	dropped.SecretRevocations = nil
	if err := dropped.Verify(); err == nil {
		t.Fatal("a snapshot whose revocations were removed on the way still verifies")
	}

	changed := snap
	changed.SecretRevocations = revocations()
	changed.SecretRevocations[1].VersionID = "sv_03"
	if err := changed.Verify(); err == nil {
		t.Fatal("a snapshot whose revoked version was changed on the way still verifies")
	}
}

// A revocation names the version and nothing else: no time is part of it, so the digest of the same set never changes.
func TestARevocationCarriesExactlyItsFourKeys(t *testing.T) {
	typ := reflect.TypeFor[fleet.SecretRevocation]()
	var names []string
	for f := range typ.Fields() {
		names = append(names, f.Name)
	}
	if got := strings.Join(names, ","); got != "AccountID,Environment,SecretRef,VersionID" {
		t.Fatalf("SecretRevocation fields = %s, want exactly AccountID,Environment,SecretRef,VersionID", got)
	}
}

// A snapshot without revocations is stored (the agent's cache) without the key, as it was before.
func TestASnapshotWithoutRevocationsSerializesNoRevocationKey(t *testing.T) {
	body, err := json.Marshal(loadGolden(t).Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "secretRevocations") {
		t.Fatalf("a snapshot without revocations serializes the key: %s", body)
	}
}

// What a control plane sends to an agent that did not say it handles revocations: the list is removed first and the
// digest is computed over what is left, so the agent's own computation, which knows only items and pools, matches.
func TestWithoutSecretRevocationsGivesASnapshotAnOldAgentVerifies(t *testing.T) {
	g := loadGolden(t)
	snap := g.Snapshot
	snap.SecretRevocations = revocations()
	snap.Digest = snap.ComputeDigest()

	old := snap.WithoutSecretRevocations()
	if len(old.SecretRevocations) != 0 {
		t.Fatalf("revocations left: %+v", old.SecretRevocations)
	}
	if old.Digest != legacyDigest(old) || old.Digest != g.Digest {
		t.Fatalf("digest = %s, want what an old agent computes (%s) and the golden %s", old.Digest, legacyDigest(old), g.Digest)
	}
	if len(snap.SecretRevocations) != 2 {
		t.Fatal("stripping changed the snapshot it was called on")
	}
	if old.FleetID != snap.FleetID || old.Revision != snap.Revision || old.ControlEpoch != snap.ControlEpoch || len(old.Items) != len(snap.Items) {
		t.Fatalf("stripping changed more than the revocations: %+v", old)
	}
}
