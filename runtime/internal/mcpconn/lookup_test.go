// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpconn

import (
	"errors"
	"testing"

	"github.com/robotelos/robotelos/fleet"
)

// The lookup decodes the document with a decoder of its own, because it may not import fleet. This test decodes what
// fleet writes, so a field fleet adds or renames fails here instead of refusing every connection in production.
func TestTheLookupDecodesWhatFleetWrites(t *testing.T) {
	in := fleet.RevisionInput{
		AccountID: "acct", AgentID: "agent", Environment: "prod", ReleaseDigest: "sha256:rel",
		Connections: []fleet.Connection{{
			ServerID: "srv-1", ServerName: "one", ServerVersionID: "sv", BindingVersionID: "bv",
			TransportType: "streamable_http", AuthType: "none", URL: "https://a.example/mcp", SecretRef: "ref", Slot: "stable",
		}},
	}
	raw, err := fleet.RevisionDocument(in)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := decodeDocument(raw)
	if err != nil {
		t.Fatalf("decode fleet's document: %v", err)
	}
	want := revisionDocument{
		Schema: fleet.RevisionSchema, Account: "acct", Agent: "agent", Environment: "prod", ReleaseDigest: "sha256:rel",
		Connections: []revisionConnection{{
			Server: "srv-1", ServerVersion: "sv", BindingVersion: "bv", Transport: "streamable_http", AuthType: "none",
			URL: "https://a.example/mcp", SecretRef: "ref",
		}},
	}
	if len(doc.Connections) != 1 || doc.Connections[0] != want.Connections[0] || doc.Schema != want.Schema ||
		doc.Account != want.Account || doc.Agent != want.Agent || doc.Environment != want.Environment || doc.ReleaseDigest != want.ReleaseDigest {
		t.Fatalf("decoded %+v, want %+v", doc, want)
	}
	if fleet.RevisionSchema != documentSchema {
		t.Fatalf("fleet writes schema %d, the lookup reads %d", fleet.RevisionSchema, documentSchema)
	}
}

func TestANilPoolIsRefused(t *testing.T) {
	if _, err := NewLookup(nil); err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("NewLookup(nil) = %v", err)
	}
}
