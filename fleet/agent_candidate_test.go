// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleet_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/fleet"
)

// candidateRuntime records the item of every Load, so a test sees whether a candidate was passed on.
type candidateRuntime struct {
	mu       sync.Mutex
	loads    []fleet.Item
	rejectID map[string]bool
}

func (r *candidateRuntime) ServesCandidates()                    {}
func (r *candidateRuntime) Probe(context.Context, string) error  { return nil }
func (r *candidateRuntime) Unload(context.Context, string) error { return nil }
func (r *candidateRuntime) Load(_ context.Context, it fleet.Item) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.loads = append(r.loads, it)
	if it.Candidate != nil && r.rejectID[it.Candidate.Digest] {
		return errors.New("the data plane refused the candidate")
	}
	return nil
}

func (r *candidateRuntime) last() fleet.Item {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.loads[len(r.loads)-1]
}

func withCandidate(it fleet.Item, artifact string, percent int) fleet.Item {
	it.Candidate = &fleet.Candidate{
		ReleaseID: "rel-2", Digest: fleet.ReleaseDigest([]byte(artifact)), SchemaVersion: 1, Artifact: artifact, Percent: percent, Match: "robotelos.io/channel=preview",
	}
	return it
}

func TestAgentActivatesACandidateAndReportsTheSplitItApplied(t *testing.T) {
	stable := release(1, `{"v":1}`)
	canary := withCandidate(release(2, `{"v":1}`), `{"v":2}`, 20)
	c := &scriptedControl{snapshots: []fleet.Snapshot{snap(1, stable), snap(2, canary)}}
	rt := &candidateRuntime{}
	a := newAgent(t, c, rt, nil, nil)
	for range 2 {
		if err := a.Reconcile(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if got := rt.last(); got.Candidate == nil || got.Candidate.Percent != 20 || got.Candidate.Match != "robotelos.io/channel=preview" {
		t.Fatalf("the runtime must receive the candidate at its share and match, got %+v", got.Candidate)
	}
	st := c.lastStatus(t)
	if st.Phase != "Ready" || st.Digest != canary.Digest || st.CandidateDigest != canary.Candidate.Digest || st.CandidatePercent != 20 {
		t.Fatalf("status = %+v, want Ready at the stable digest with the candidate at 20 percent", st)
	}
}

func TestAgentReportsNoSplitOnceTheCandidateIsGone(t *testing.T) {
	canary := withCandidate(release(2, `{"v":1}`), `{"v":2}`, 20)
	ended := release(3, `{"v":1}`)
	c := &scriptedControl{snapshots: []fleet.Snapshot{snap(1, canary), snap(2, ended)}}
	rt := &candidateRuntime{}
	a := newAgent(t, c, rt, nil, nil)
	for range 2 {
		if err := a.Reconcile(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if rt.last().Candidate != nil {
		t.Fatal("an ended canary must reach the runtime without a candidate")
	}
	if st := c.lastStatus(t); st.CandidateDigest != "" || st.CandidatePercent != 0 || st.Phase != "Ready" {
		t.Fatalf("status = %+v, want Ready without a split", st)
	}
}

func TestAgentKeepsTheStableReleaseServingWhenTheCandidateCannotBeActivated(t *testing.T) {
	bad := withCandidate(release(2, `{"v":1}`), `{"v":2}`, 20)
	bad.Candidate.Artifact = `{"v":"tampered"}` // does not match its digest
	future := withCandidate(release(2, `{"v":1}`), `{"v":2}`, 20)
	future.Candidate.SchemaVersion = fleet.SupportedSchemaVersion + 1
	refused := withCandidate(release(2, `{"v":1}`), `{"v":2}`, 20)
	for name, tc := range map[string]struct {
		item   fleet.Item
		runtim fleet.Runtime
		reject string
	}{
		"a candidate that does not match its digest": {item: bad, runtim: &candidateRuntime{}},
		"a candidate with a newer schema":            {item: future, runtim: &candidateRuntime{}},
		"a candidate the data plane refuses":         {item: refused, runtim: &candidateRuntime{rejectID: map[string]bool{refused.Candidate.Digest: true}}},
		"a runtime that cannot serve a candidate":    {item: refused, runtim: &noCandidateRuntime{}},
	} {
		c := &scriptedControl{snapshots: []fleet.Snapshot{snap(2, tc.item)}}
		a := newAgent(t, c, tc.runtim, nil, nil)
		if err := a.Reconcile(context.Background()); err != nil {
			t.Fatal(err)
		}
		st := c.lastStatus(t)
		if st.Phase != "Degraded" || st.Message == "" || st.CandidateDigest != "" || st.CandidatePercent != 0 || st.Digest != tc.item.Digest {
			t.Errorf("%s: status = %+v, want Degraded with a reason, the stable digest and no applied split", name, st)
		}
		switch rt := tc.runtim.(type) {
		case *candidateRuntime:
			if rt.last().Candidate != nil {
				t.Errorf("%s: the stable release must be activated alone", name)
			}
		case *noCandidateRuntime:
			if rt.loaded == 0 {
				t.Errorf("%s: the stable release must still be activated", name)
			}
		}
	}
}

// noCandidateRuntime does not implement fleet.CandidateRuntime.
type noCandidateRuntime struct{ loaded int }

func (r *noCandidateRuntime) Load(_ context.Context, it fleet.Item) error {
	if it.Candidate != nil {
		return errors.New("a runtime that cannot serve a candidate was handed one")
	}
	r.loaded++
	return nil
}
func (*noCandidateRuntime) Probe(context.Context, string) error  { return nil }
func (*noCandidateRuntime) Unload(context.Context, string) error { return nil }

// A release the data plane refuses is never reported under its own digest: the observed state names the
// release that serves, so Ready can never be claimed for something that does not.
func TestAgentReportsTheDigestThatServesWhenALoadIsRefused(t *testing.T) {
	good := release(1, `{"v":1}`)
	refused := release(2, `{"v":2}`)
	c := &scriptedControl{snapshots: []fleet.Snapshot{snap(1, good), snap(2, refused)}}
	rt := newRecordingRuntime()
	rt.failFor[refused.Digest] = true
	a := newAgent(t, c, rt, nil, nil)
	for range 2 {
		if err := a.Reconcile(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	st := c.lastStatus(t)
	if st.Phase != "Degraded" || st.Generation != 2 || st.Digest != good.Digest {
		t.Fatalf("status = %+v, want Degraded at generation 2 naming the serving digest %s", st, good.Digest)
	}
}

// With the control plane unreachable the agent still converges on what it accepted: a release whose probe
// starts failing is activated again, and one that was refused is tried again.
func TestAgentReappliesItsAcceptedSnapshotLocally(t *testing.T) {
	good := release(1, `{"v":1}`)
	c := &scriptedControl{snapshots: []fleet.Snapshot{snap(1, good)}}
	rt := &flakyRuntime{}
	a := newAgent(t, c, rt, nil, nil)
	if err := a.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if rt.loads != 1 {
		t.Fatalf("loads = %d, want 1", rt.loads)
	}
	a.ReapplyLocal(context.Background())
	if rt.loads != 1 || a.State()[good.Key()].Phase != "Ready" {
		t.Fatalf("a healthy release must be left alone: loads = %d, state = %+v", rt.loads, a.State())
	}
	rt.probeFails = true // the pointer drifted, say
	a.ReapplyLocal(context.Background())
	if rt.loads != 2 {
		t.Fatalf("loads = %d, want the release activated again after its probe failed", rt.loads)
	}
}

type flakyRuntime struct {
	loads      int
	probeFails bool
}

func (r *flakyRuntime) Load(context.Context, fleet.Item) error {
	r.loads++
	r.probeFails = false
	return nil
}

func (r *flakyRuntime) Probe(context.Context, string) error {
	if r.probeFails {
		return errors.New("drifted")
	}
	return nil
}
func (r *flakyRuntime) Unload(context.Context, string) error { return nil }

// A restored control database has lower revisions. Within an epoch the agent refuses them, so a delayed answer
// cannot move it back; a new epoch is taken whatever its revision, so a restore cannot freeze it.
func TestAgentTakesALowerRevisionOnlyFromANewEpoch(t *testing.T) {
	old := snap(10, release(5, `{"v":5}`))
	old.ControlEpoch = "epoch-a"
	delayed := snap(7, release(4, `{"v":4}`))
	delayed.ControlEpoch = "epoch-a"
	restored := snap(2, release(2, `{"v":"restored"}`))
	restored.ControlEpoch = "epoch-b"
	c := &scriptedControl{snapshots: []fleet.Snapshot{old, delayed, restored}}
	rt := newRecordingRuntime()
	a := newAgent(t, c, rt, nil, nil)
	for i, want := range []int64{10, 10, 2} {
		if err := a.Reconcile(context.Background()); err != nil {
			t.Fatal(err)
		}
		if got := a.Accepted(); got != want {
			t.Fatalf("after snapshot %d the agent accepted revision %d, want %d", i+1, got, want)
		}
	}
	if rt.loaded[release(2, `{"v":"restored"}`).Key()] != release(2, `{"v":"restored"}`).Digest {
		t.Fatalf("the restored release was not activated: %v", rt.loaded)
	}
}
