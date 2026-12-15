// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleet_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"

	"github.com/robotelos/robotelos/fleet"
)

const goldenReleaseDigest = "sha256:1111111111111111111111111111111111111111111111111111111111111111"

func goldenRevisionInput() fleet.RevisionInput {
	return fleet.RevisionInput{
		AccountID: "acc-1", AgentID: "agent-1", Environment: "prod", ReleaseDigest: goldenReleaseDigest,
		Connections: []fleet.Connection{
			{
				ServerID: "srv-b", ServerName: "b", ServerVersionID: "sv-b", BindingVersionID: "bv-b", TransportType: "streamable_http",
				AuthType: "none", URL: "https://b.example/mcp?x=1&y=<2>", SecretRef: "", Slot: "stable",
			},
			{
				ServerID: "srv-a", ServerName: "a", ServerVersionID: "sv-a", BindingVersionID: "bv-a", TransportType: "sse",
				AuthType: "bearer", URL: "https://a.example/sse", SecretRef: "secret://mcp/s1", Slot: "stable",
			},
		},
	}
}

// The golden document is written by hand: field order, sort by server id, no HTML escaping and no trailing newline.
// The server name and the slot are not part of it: a rename or a slot move does not change what is served.
const goldenRevisionDocument = `{"schema":1,"account":"acc-1","agent":"agent-1","environment":"prod","releaseDigest":"` + goldenReleaseDigest + `",` +
	`"connections":[` +
	`{"server":"srv-a","serverVersion":"sv-a","bindingVersion":"bv-a","transport":"sse","authType":"bearer","url":"https://a.example/sse","secretRef":"secret://mcp/s1"},` +
	`{"server":"srv-b","serverVersion":"sv-b","bindingVersion":"bv-b","transport":"streamable_http","authType":"none","url":"https://b.example/mcp?x=1&y=<2>","secretRef":""}]}`

// goldenRevision is sha256 of goldenRevisionDocument, computed outside Go (sha256sum) and stored, so a change of the
// encoder that changes the hash fails here even if it also changed the document.
const goldenRevision = "sha256:6ffb5d1fbe9a330037a524dc4afade383ecd0c8e05ab66d6620a52e61d70878c"

func TestTheRevisionDocumentIsTheGoldenBytes(t *testing.T) {
	doc, err := fleet.RevisionDocument(goldenRevisionInput())
	if err != nil {
		t.Fatal(err)
	}
	if string(doc) != goldenRevisionDocument {
		t.Fatalf("document =\n%s\nwant\n%s", doc, goldenRevisionDocument)
	}
	sum := sha256.Sum256([]byte(goldenRevisionDocument))
	rev, err := fleet.EffectiveRevision(goldenRevisionInput())
	if err != nil {
		t.Fatal(err)
	}
	if want := "sha256:" + hex.EncodeToString(sum[:]); rev != want {
		t.Fatalf("revision = %s, want the hash of the document %s", rev, want)
	}
	if rev != goldenRevision {
		t.Fatalf("revision = %s, want the stored golden revision %s", rev, goldenRevision)
	}
}

func TestAnEmptyConnectionListIsAnEmptyArray(t *testing.T) {
	in := goldenRevisionInput()
	in.Connections = nil
	doc, err := fleet.RevisionDocument(in)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"schema":1,"account":"acc-1","agent":"agent-1","environment":"prod","releaseDigest":"` + goldenReleaseDigest + `","connections":[]}`
	if string(doc) != want {
		t.Fatalf("document = %s, want %s", doc, want)
	}
}

func TestTheRevisionDoesNotDependOnConnectionOrder(t *testing.T) {
	a := goldenRevisionInput()
	b := goldenRevisionInput()
	b.Connections[0], b.Connections[1] = b.Connections[1], b.Connections[0]
	ra, _ := fleet.EffectiveRevision(a)
	rb, _ := fleet.EffectiveRevision(b)
	if ra != rb || ra == "" {
		t.Fatalf("order changed the revision: %s vs %s", ra, rb)
	}
	if a.Connections[0].ServerID != "srv-b" {
		t.Fatal("the encoder reordered the caller's slice")
	}
}

func TestEveryHashedFieldChangesTheRevision(t *testing.T) {
	base, err := fleet.EffectiveRevision(goldenRevisionInput())
	if err != nil {
		t.Fatal(err)
	}
	changes := map[string]func(*fleet.RevisionInput){
		"account":        func(in *fleet.RevisionInput) { in.AccountID = "acc-2" },
		"agent":          func(in *fleet.RevisionInput) { in.AgentID = "agent-2" },
		"environment":    func(in *fleet.RevisionInput) { in.Environment = "dev" },
		"releaseDigest":  func(in *fleet.RevisionInput) { in.ReleaseDigest = "sha256:" + hex.EncodeToString(make([]byte, 32)) },
		"server":         func(in *fleet.RevisionInput) { in.Connections[0].ServerID = "srv-c" },
		"serverVersion":  func(in *fleet.RevisionInput) { in.Connections[0].ServerVersionID = "sv-x" },
		"bindingVersion": func(in *fleet.RevisionInput) { in.Connections[0].BindingVersionID = "bv-x" },
		"transport":      func(in *fleet.RevisionInput) { in.Connections[0].TransportType = "sse" },
		"authType":       func(in *fleet.RevisionInput) { in.Connections[0].AuthType = "bearer" },
		"url":            func(in *fleet.RevisionInput) { in.Connections[0].URL = "https://c.example/mcp" },
		"secretRef":      func(in *fleet.RevisionInput) { in.Connections[0].SecretRef = "secret://mcp/s2" },
		"removed":        func(in *fleet.RevisionInput) { in.Connections = in.Connections[:1] },
	}
	for name, change := range changes {
		in := goldenRevisionInput()
		change(&in)
		got, err := fleet.EffectiveRevision(in)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got == base {
			t.Errorf("changing %s left the revision unchanged", name)
		}
	}
	for name, change := range map[string]func(*fleet.RevisionInput){
		"server name": func(in *fleet.RevisionInput) { in.Connections[0].ServerName = "renamed" },
		"slot":        func(in *fleet.RevisionInput) { in.Connections[0].Slot = "candidate" },
	} {
		in := goldenRevisionInput()
		change(&in)
		if got, _ := fleet.EffectiveRevision(in); got != base {
			t.Errorf("changing the %s changed the revision", name)
		}
	}
}

func TestTheEncoderRefusesWhatItCannotEncodeCanonically(t *testing.T) {
	cases := map[string]func(*fleet.RevisionInput){
		"duplicate server": func(in *fleet.RevisionInput) { in.Connections[1].ServerID = in.Connections[0].ServerID },
		"invalid utf-8":    func(in *fleet.RevisionInput) { in.Connections[0].URL = "https://b.example/\xff" },
		"invalid account":  func(in *fleet.RevisionInput) { in.AccountID = "\xc3" },
		"empty server":     func(in *fleet.RevisionInput) { in.Connections[0].ServerID = "" },
		"empty account":    func(in *fleet.RevisionInput) { in.AccountID = "" },
		"empty digest":     func(in *fleet.RevisionInput) { in.ReleaseDigest = "" },
	}
	for name, change := range cases {
		in := goldenRevisionInput()
		change(&in)
		if _, err := fleet.EffectiveRevision(in); !errors.Is(err, fleet.ErrRevisionInput) {
			t.Errorf("%s: err = %v, want ErrRevisionInput", name, err)
		}
	}
}

// The revision of a slot is the revision of that slot's release and connections: the stable slot uses the item's
// digest and connections, the candidate slot the candidate's.
func TestSlotRevisionsUseTheirOwnReleaseAndConnections(t *testing.T) {
	in := goldenRevisionInput()
	it := fleet.Item{AccountID: in.AccountID, AgentID: in.AgentID, Environment: in.Environment, Digest: in.ReleaseDigest, Connections: in.Connections}
	got, err := it.StableRevision()
	if err != nil || got != goldenRevision {
		t.Fatalf("stable revision = %s, %v; want %s", got, err, goldenRevision)
	}
	if _, err := it.CandidateRevision(); err == nil {
		t.Fatal("an item without a candidate has a candidate revision")
	}
	it.Candidate = &fleet.Candidate{Digest: in.ReleaseDigest, Connections: in.Connections}
	it.Connections = nil
	cand, err := it.CandidateRevision()
	if err != nil || cand != goldenRevision {
		t.Fatalf("candidate revision = %s, %v; want %s", cand, err, goldenRevision)
	}
	if stable, _ := it.StableRevision(); stable == goldenRevision {
		t.Fatal("the stable slot took the candidate's connections")
	}
}

// The control plane sets the revisions of both slots, or of none: an item whose revision cannot be computed is sent
// without one, and the error is returned for the log, never for the whole snapshot.
func TestSetEffectiveRevisionsSetsBothSlotsOrNone(t *testing.T) {
	in := goldenRevisionInput()
	it := fleet.Item{
		AccountID: in.AccountID, AgentID: in.AgentID, Environment: in.Environment, Digest: in.ReleaseDigest,
		Connections: in.Connections, Candidate: &fleet.Candidate{Digest: in.ReleaseDigest},
	}
	if err := it.SetEffectiveRevisions(); err != nil || it.EffectiveRevision != goldenRevision || it.Candidate.EffectiveRevision == "" {
		t.Fatalf("revisions = %q, %q, %v", it.EffectiveRevision, it.Candidate.EffectiveRevision, err)
	}
	it.Candidate.Connections = []fleet.Connection{in.Connections[0], in.Connections[0]}
	if err := it.SetEffectiveRevisions(); !errors.Is(err, fleet.ErrRevisionInput) || it.EffectiveRevision != "" || it.Candidate.EffectiveRevision != "" {
		t.Fatalf("a candidate that cannot be encoded left revisions %q, %q (err %v)", it.EffectiveRevision, it.Candidate.EffectiveRevision, err)
	}
	// A stable slot that cannot be encoded clears both slots too, the sound candidate included.
	it.Candidate.Connections = nil
	it.Connections = []fleet.Connection{in.Connections[0], in.Connections[0]}
	it.EffectiveRevision, it.Candidate.EffectiveRevision = "stale", "stale"
	if err := it.SetEffectiveRevisions(); !errors.Is(err, fleet.ErrRevisionInput) || it.EffectiveRevision != "" || it.Candidate.EffectiveRevision != "" {
		t.Fatalf("a stable slot that cannot be encoded left revisions %q, %q (err %v)", it.EffectiveRevision, it.Candidate.EffectiveRevision, err)
	}
	revoked := fleet.Item{State: "REVOKED", EffectiveRevision: "x"}
	if err := revoked.SetEffectiveRevisions(); err != nil || revoked.EffectiveRevision != "" {
		t.Fatalf("a revoke got revision %q, %v", revoked.EffectiveRevision, err)
	}
}
