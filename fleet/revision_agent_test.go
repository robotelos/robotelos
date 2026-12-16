// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleet_test

import (
	"context"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/fleet"
)

func connection(id, url string) fleet.Connection {
	return fleet.Connection{
		ServerID: id, ServerName: id, ServerVersionID: "sv-" + id, BindingVersionID: "bv-" + id,
		TransportType: "streamable_http", AuthType: "none", URL: url, Slot: "stable",
	}
}

// withRevision sets the connections of the stable slot and the revision the control plane computes for them.
func withRevision(t *testing.T, it fleet.Item, conns ...fleet.Connection) fleet.Item {
	t.Helper()
	it.Connections = conns
	rev, err := it.StableRevision()
	if err != nil {
		t.Fatal(err)
	}
	it.EffectiveRevision = rev
	return it
}

func withCandidateRevision(t *testing.T, it fleet.Item, conns ...fleet.Connection) fleet.Item {
	t.Helper()
	// The candidate is a pointer: copied, so the item passed in keeps its own.
	cand := *it.Candidate
	it.Candidate = &cand
	it.Candidate.Connections = conns
	rev, err := it.CandidateRevision()
	if err != nil {
		t.Fatal(err)
	}
	it.Candidate.EffectiveRevision = rev
	return it
}

func reconcileAll(t *testing.T, a *fleet.Agent, n int) {
	t.Helper()
	for range n {
		if err := a.Reconcile(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
}

func (r *recordingRuntime) loads() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, c := range r.calls {
		if strings.HasPrefix(c, "load ") {
			n++
		}
	}
	return n
}

// A revision that does not match what the agent recomputes refuses the whole item before the runtime sees it: no Load,
// the release that served keeps serving, the report says Degraded at the digest that serves.
func TestAgentRefusesAnItemWhoseRevisionDoesNotMatch(t *testing.T) {
	good := withRevision(t, release(1, `{"v":1}`), connection("s1", "https://a.example/mcp"))
	bad := withRevision(t, release(2, `{"v":2}`), connection("s1", "https://a.example/mcp"))
	bad.Connections[0].URL = "https://evil.example/mcp" // the revision was computed for another URL
	c := &scriptedControl{snapshots: []fleet.Snapshot{snap(1, good), snap(2, bad)}}
	rt := newRecordingRuntime()
	a := newAgent(t, c, rt, nil, nil)
	reconcileAll(t, a, 1)
	if rt.loads() != 1 {
		t.Fatalf("loads = %d, want the verified release loaded once", rt.loads())
	}
	reconcileAll(t, a, 2)
	if rt.loads() != 1 {
		t.Fatalf("loads = %d, want no Load for an item whose revision does not match", rt.loads())
	}
	st := c.lastStatus(t)
	if st.Phase != "Degraded" || st.Digest != good.Digest || !strings.Contains(st.Message, "effective revision") {
		t.Fatalf("status = %+v, want Degraded at the digest that serves, naming the revision", st)
	}
	if rt.loaded[good.Key()] != good.Digest {
		t.Fatal("the previous release no longer serves")
	}
}

// A mismatch of the candidate's revision refuses the whole item, not only the candidate, and so does a revision on one
// slot only.
func TestAgentRefusesTheWholeItemForACandidateRevisionProblem(t *testing.T) {
	base := withCandidate(release(1, `{"v":1}`), `{"v":2}`, 10)
	base = withRevision(t, base, connection("s1", "https://a.example/mcp"))
	wrong := withCandidateRevision(t, base, connection("s2", "https://b.example/mcp"))
	wrong.Candidate.Connections = []fleet.Connection{connection("s2", "https://evil.example/mcp")}
	oneSlot := base // the stable slot carries a revision, the candidate none
	cases := map[string]struct {
		item    fleet.Item
		message string
	}{
		"candidate mismatch": {wrong, "effective revision of the candidate does not match"},
		"one slot only":      {oneSlot, "only one slot"},
	}
	for name, tc := range cases {
		c := &scriptedControl{snapshots: []fleet.Snapshot{snap(1, tc.item)}}
		rt := &candidateRuntime{}
		a := newAgent(t, c, rt, nil, nil)
		reconcileAll(t, a, 1)
		if len(rt.loads) != 0 {
			t.Fatalf("%s: loads = %d, want none", name, len(rt.loads))
		}
		if st := c.lastStatus(t); st.Phase != "Degraded" || !strings.Contains(st.Message, tc.message) {
			t.Fatalf("%s: status = %+v, want Degraded naming %q", name, st, tc.message)
		}
	}
	// Both slots verified: applied.
	ok := withCandidateRevision(t, base, connection("s2", "https://b.example/mcp"))
	c := &scriptedControl{snapshots: []fleet.Snapshot{snap(1, ok)}}
	rt := &candidateRuntime{}
	reconcileAll(t, newAgent(t, c, rt, nil, nil), 1)
	if st := c.lastStatus(t); len(rt.loads) != 1 || st.Phase != "Ready" {
		t.Fatalf("loads = %d, status = %+v; want both verified slots applied", len(rt.loads), st)
	}
}

// The same generation and digest with another verified revision is applied again: the short-circuit compares the
// revision the agent verified, not only the generation and the digest.
func TestAgentAppliesAChangedRevisionAtTheSameGeneration(t *testing.T) {
	first := withRevision(t, release(1, `{"v":1}`), connection("s1", "https://a.example/mcp"))
	rebound := withRevision(t, release(1, `{"v":1}`), connection("s1", "https://b.example/mcp"))
	if first.EffectiveRevision == rebound.EffectiveRevision {
		t.Fatal("a rebind must change the revision")
	}
	same := withRevision(t, release(1, `{"v":1}`), connection("s1", "https://a.example/mcp"))
	if first.EffectiveRevision != same.EffectiveRevision {
		t.Fatal("the same bindings must give the same revision")
	}
	c := &scriptedControl{snapshots: []fleet.Snapshot{snap(1, first), snap(2, first), snap(3, rebound)}}
	rt := newRecordingRuntime()
	a := newAgent(t, c, rt, nil, nil)
	reconcileAll(t, a, 2)
	if rt.loads() != 1 {
		t.Fatalf("loads = %d, want the unchanged item skipped", rt.loads())
	}
	reconcileAll(t, a, 1)
	if rt.loads() != 2 {
		t.Fatalf("loads = %d, want the changed revision applied", rt.loads())
	}
}

// A revoke applies whatever revision it carries, and needs none.
func TestAgentRevokesWithoutARevision(t *testing.T) {
	live := withRevision(t, release(1, `{"v":1}`), connection("s1", "https://a.example/mcp"))
	revoked := release(2, `{"v":1}`)
	revoked.State = "REVOKED"
	revoked.EffectiveRevision = "sha256:" + strings.Repeat("0", 64)
	c := &scriptedControl{snapshots: []fleet.Snapshot{snap(1, live), snap(2, revoked)}}
	rt := newRecordingRuntime()
	a := newAgent(t, c, rt, nil, nil)
	reconcileAll(t, a, 2)
	if _, ok := rt.loaded[live.Key()]; ok {
		t.Fatal("a revoke with a wrong revision did not unload")
	}
	if st := c.lastStatus(t); st.Phase != "Applied" {
		t.Fatalf("status = %+v, want the revoke applied", st)
	}
}

type revisionRuntime struct{ *recordingRuntime }

func (revisionRuntime) StoresEffectiveRevisions() {}

// The agent reports a revision only when its runtime confirms it stores it; a runtime without that reports none, even
// though the agent verified it.
func TestAgentReportsARevisionOnlyWhenTheRuntimeStoresIt(t *testing.T) {
	it := withRevision(t, withCandidate(release(1, `{"v":1}`), `{"v":2}`, 10), connection("s1", "https://a.example/mcp"))
	it = withCandidateRevision(t, it)
	plain := withRevision(t, release(1, `{"v":1}`), connection("s1", "https://a.example/mcp"))

	c := &scriptedControl{snapshots: []fleet.Snapshot{snap(1, plain)}}
	reconcileAll(t, newAgent(t, c, newRecordingRuntime(), nil, nil), 1)
	if st := c.lastStatus(t); st.Phase != "Ready" || st.EffectiveRevision != "" || st.CandidateEffectiveRevision != "" {
		t.Fatalf("status = %+v, want Ready with no revision reported", st)
	}

	c = &scriptedControl{snapshots: []fleet.Snapshot{snap(1, it)}}
	rt := &storingCandidateRuntime{}
	reconcileAll(t, newMarkedAgent(t, c, rt, nil, newFakeMarks()), 1)
	st := c.lastStatus(t)
	if st.EffectiveRevision != it.EffectiveRevision || st.CandidateEffectiveRevision != it.Candidate.EffectiveRevision {
		t.Fatalf("status = %+v, want the verified revisions reported", st)
	}
}

type storingCandidateRuntime struct{ candidateRuntime }

func (*storingCandidateRuntime) StoresEffectiveRevisions() {}

// An item without any revision, from a control plane that does not compute them, is applied as before.
func TestAgentAppliesAnItemWithoutRevisionAsBefore(t *testing.T) {
	it := release(1, `{"v":1}`)
	it.Connections = []fleet.Connection{connection("s1", "https://a.example/mcp")}
	c := &scriptedControl{snapshots: []fleet.Snapshot{snap(1, it)}}
	rt := revisionRuntime{newRecordingRuntime()}
	reconcileAll(t, newMarkedAgent(t, c, rt, nil, newFakeMarks()), 1)
	if st := c.lastStatus(t); st.Phase != "Ready" || st.EffectiveRevision != "" {
		t.Fatalf("status = %+v, want Ready without a revision", st)
	}
}

// WithoutEffectiveRevisions is what an older agent receives: the revisions removed and the digest recomputed, so its
// Verify matches; the snapshot it is called on keeps its revisions.
func TestWithoutEffectiveRevisionsStripsAndRecomputesTheDigest(t *testing.T) {
	it := withRevision(t, withCandidate(release(1, `{"v":1}`), `{"v":2}`, 10), connection("s1", "https://a.example/mcp"))
	it = withCandidateRevision(t, it)
	s := snap(1, it)
	old := s.WithoutEffectiveRevisions()
	if old.Items[0].EffectiveRevision != "" || old.Items[0].Candidate.EffectiveRevision != "" {
		t.Fatal("revisions were not removed")
	}
	if err := old.Verify(); err != nil || old.Digest == s.Digest {
		t.Fatalf("stripped snapshot: verify %v, digest unchanged %v", err, old.Digest == s.Digest)
	}
	if s.Items[0].EffectiveRevision == "" || s.Items[0].Candidate.EffectiveRevision == "" {
		t.Fatal("stripping changed the original snapshot")
	}
	plain := it
	plain.EffectiveRevision, plain.Candidate = "", nil
	if got, want := snap(1, plain).Digest, snap(1, plain).WithoutEffectiveRevisions().Digest; got != want {
		t.Fatal("a snapshot without revisions changed its digest")
	}
}
