// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpconn_test

import (
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/mcpconn"
)

// The wire value must stay the same across deploys: a server that stores it recognises a call again only if
// the platform derives the same value. This vector was computed outside Go (printf | sha256sum) from the
// framing documented at WireKey.
func TestTheWireKeyMatchesAFixedVector(t *testing.T) {
	const want = "809c9c6a153a765e2e8ba7e11a02a55c64e82281784d76c2e9ea8d5449ff032e"
	if got := mcpconn.WireKey("acc", "run-1/m1/t0"); got != want {
		t.Fatalf("WireKey = %s, want %s", got, want)
	}
}

func TestTheWireKeyFramingIsUnambiguous(t *testing.T) {
	if mcpconn.WireKey("a", "bc") == mcpconn.WireKey("ab", "c") {
		t.Fatal("('a','bc') and ('ab','c') have the same wire key")
	}
	if mcpconn.WireKey("acc", "k") == mcpconn.WireKey("other", "k") {
		t.Fatal("two accounts have the same wire key")
	}
	if mcpconn.WireKey("acc", "") != "" {
		t.Fatal("an empty engine key has a wire key")
	}
}

func TestKeyValidateNamesThePartNotTheValue(t *testing.T) {
	k := mcpconn.Key{AccountID: "acc", AgentID: "a", Environment: "prod", ReleaseDigest: "d", ServerID: "s", EffectiveRevision: "r"}
	if err := k.Validate(); err != nil {
		t.Fatal(err)
	}
	k.ServerID = ""
	if err := k.Validate(); err == nil {
		t.Fatal("an incomplete key was valid")
	}
}
