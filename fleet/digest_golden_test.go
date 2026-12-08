// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleet_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/robotelos/robotelos/fleet"
)

type goldenSnapshot struct {
	Digest   string         `json:"digest"`
	Snapshot fleet.Snapshot `json:"snapshot"`
}

func loadGolden(t *testing.T) goldenSnapshot {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "digest", "snapshot-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var g goldenSnapshot
	if err := json.Unmarshal(raw, &g); err != nil {
		t.Fatal(err)
	}
	return g
}

// The digest of a snapshot without secret revocations is byte for byte the digest an agent computed before revocations
// existed: the stored fixture was written by that code, and an old agent verifies with exactly that computation.
func TestTheDigestOfASnapshotWithoutRevocationsIsTheStoredGoldenDigest(t *testing.T) {
	g := loadGolden(t)
	if got := g.Snapshot.ComputeDigest(); got != g.Digest {
		t.Fatalf("digest = %s, want the stored golden digest %s", got, g.Digest)
	}
	g.Snapshot.Digest = g.Digest
	if err := g.Snapshot.Verify(); err != nil {
		t.Fatalf("the golden snapshot does not verify: %v", err)
	}
}
