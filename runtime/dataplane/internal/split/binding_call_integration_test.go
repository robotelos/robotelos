//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package split_test

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/releasestore"
	"github.com/robotelos/robotelos/runtime/controlplane/mcpclient"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/split"
	"github.com/robotelos/robotelos/runtime/internal/mcpconn"
	"github.com/robotelos/robotelos/runtime/internal/mcpmock"
)

// recorder is an MCP server that counts every HTTP request and, apart from that, every tools/call.
type recorder struct {
	name     string
	url      string
	requests atomic.Int64
	calls    func(tool string) int
}

func newRecorder(t *testing.T, name string) *recorder {
	t.Helper()
	handler, calls := mcpmock.CountingHandler()
	rec := &recorder{name: name, calls: calls}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		rec.requests.Add(1)
		handler.ServeHTTP(w, req)
	}))
	t.Cleanup(server.Close)
	rec.url = server.URL + "/mcp"
	return rec
}

// caller calls the echo tool the way an engine does: the key comes from the pinned choice alone, and the address from
// the lookup in the data database.
type caller struct {
	runner  *mcpconn.Runner
	servers []*recorder
}

func (r rig) caller(t *testing.T, servers ...*recorder) caller {
	t.Helper()
	lookup, err := mcpconn.NewLookup(r.db.Engine)
	if err != nil {
		t.Fatal(err)
	}
	policy, err := mcpclient.ParsePolicy(true, "localhost")
	if err != nil {
		t.Fatal(err)
	}
	limits := mcpclient.Limits{Connect: 5 * time.Second, Operation: 10 * time.Second, Call: 10 * time.Second, MaxBytes: 1 << 20, MaxTools: 100}
	return caller{runner: mcpconn.NewRunner(lookup, mcpclient.New(policy, limits)), servers: servers}
}

// reaches calls the tool for the choice and requires that want got exactly one tools/call and no other server got
// any request.
func (c caller) reaches(t *testing.T, step string, choice split.Choice, want *recorder) {
	t.Helper()
	calls := want.calls("echo")
	requests := make([]int64, len(c.servers))
	for i, s := range c.servers {
		requests[i] = s.requests.Load()
	}
	rel := choice.Release
	result, err := c.runner.CallTool(ctx, mcpconn.Key{
		AccountID: rel.AccountID, AgentID: rel.AgentID, Environment: rel.Environment, ReleaseDigest: rel.Digest,
		EffectiveRevision: rel.EffectiveRevision, ServerID: "srv-1",
	}, "echo", map[string]any{"message": step}, "")
	// The receivers are checked first: a call at the wrong address is the failure to report.
	for i, s := range c.servers {
		if got := s.requests.Load() - requests[i]; s != want && got != 0 {
			t.Errorf("%s: server %s got %d requests, want none (the call belongs to %s)", step, s.name, got, want.name)
		}
	}
	if got := want.calls("echo") - calls; got != 1 {
		t.Errorf("%s: server %s got %d tools/call, want 1", step, want.name, got)
	}
	if err != nil {
		t.Fatalf("%s: call: %v", step, err)
	}
	if result.IsError {
		t.Fatalf("%s: the tool answered with an error: %+v", step, result)
	}
	if t.Failed() {
		t.FailNow()
	}
}

// bound is a copy of the item at another generation whose stable slot connects srv-1 with the binding version to url.
// The release and its digest stay: a rebind or a rollback makes no new release.
func bound(t *testing.T, it fleet.Item, gen int64, bindingVersion, url string) fleet.Item {
	t.Helper()
	it.Generation = gen
	it.Connections = []fleet.Connection{connection(bindingVersion, url, "stable")}
	if err := it.SetEffectiveRevisions(); err != nil {
		t.Fatal(err)
	}
	return it
}

func connection(bindingVersion, url, slot string) fleet.Connection {
	return fleet.Connection{
		ServerID: "srv-1", ServerName: "srv-1", ServerVersionID: "sv-1", BindingVersionID: bindingVersion,
		TransportType: mcpclient.TransportStreamableHTTP, AuthType: "none", URL: url, Slot: slot,
	}
}

func TestACallGoesToTheAddressOfTheConversationsPinThroughARebindAndARollback(t *testing.T) {
	r := newRig(t)
	a, b := newRecorder(t, "A"), newRecorder(t, "B")
	c := newRecorder(t, "C")
	mcp := r.caller(t, a, b, c)
	activate := func(it fleet.Item) {
		t.Helper()
		if err := r.writer.Activate(ctx, it, nil); err != nil {
			t.Fatal(err)
		}
	}

	base := r.item("dev", 1, `{"v":1}`)
	base.ControlEpoch = uuid.NewString()
	first := bound(t, base, 1, "bv-1", a.url)
	activate(first)
	old := r.route(t, "dev", "conv-old")
	mcp.reaches(t, "conv-old before the rebind", old, a)

	rebound := bound(t, base, 2, "bv-2", b.url)
	if rebound.EffectiveRevision == first.EffectiveRevision {
		t.Fatal("the rebind did not change the revision")
	}
	activate(rebound)
	mcp.reaches(t, "conv-old after the rebind", r.route(t, "dev", "conv-old"), a)
	mcp.reaches(t, "conv-new after the rebind", r.route(t, "dev", "conv-new"), b)

	rolledBack := bound(t, base, 3, "bv-1", a.url)
	if rolledBack.EffectiveRevision != first.EffectiveRevision || rolledBack.EffectiveRevision == rebound.EffectiveRevision {
		t.Fatalf("the rollback has revision %q, want the first one %q", rolledBack.EffectiveRevision, first.EffectiveRevision)
	}
	activate(rolledBack)
	mcp.reaches(t, "conv-after after the rollback", r.route(t, "dev", "conv-after"), a)
	mcp.reaches(t, "conv-new after the rollback", r.route(t, "dev", "conv-new"), b)
}

func TestACandidateIsCalledAtItsOwnAddress(t *testing.T) {
	r := newRig(t)
	a, b := newRecorder(t, "A"), newRecorder(t, "B")
	c := newRecorder(t, "C")
	mcp := r.caller(t, a, b, c)

	base := r.item("dev", 1, `{"v":1}`)
	base.ControlEpoch = uuid.NewString()
	stable := bound(t, base, 1, "bv-1", a.url)
	if err := r.writer.Activate(ctx, stable, nil); err != nil {
		t.Fatal(err)
	}
	// Pinned before the candidate arrives: at 100 percent every later conversation gets the candidate.
	mcp.reaches(t, "conv-stable before the candidate", r.route(t, "dev", "conv-stable"), a)

	it := stable
	it.Generation = 2
	it.Candidate = &fleet.Candidate{
		ReleaseID: uuid.NewString(), Digest: fleet.ReleaseDigest([]byte(`{"v":2}`)), SchemaVersion: 1, Artifact: `{"v":2}`, Percent: 100,
		Connections: []fleet.Connection{connection("bv-3", c.url, "candidate")},
	}
	if err := it.SetEffectiveRevisions(); err != nil {
		t.Fatal(err)
	}
	if err := r.writer.Activate(ctx, it, &releasestore.Candidate{
		ReleaseID: it.Candidate.ReleaseID, Digest: it.Candidate.Digest, SchemaVersion: 1, Artifact: it.Candidate.Artifact, Percent: 100,
		Connections: it.Candidate.Connections, EffectiveRevision: it.Candidate.EffectiveRevision,
	}); err != nil {
		t.Fatal(err)
	}

	candidate := r.route(t, "dev", "conv-candidate")
	if candidate.Variant != split.Candidate {
		t.Fatalf("variant = %q, want the candidate", candidate.Variant)
	}
	mcp.reaches(t, "the candidate conversation", candidate, c)
	// The second route reads the stored pin, not the choice just made.
	mcp.reaches(t, "the candidate conversation again", r.route(t, "dev", "conv-candidate"), c)
	mcp.reaches(t, "conv-stable after the candidate arrived", r.route(t, "dev", "conv-stable"), a)
}
