//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package releasestore_test

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/releasestore"
)

// candidateOf builds a candidate release for the agent of an item.
func candidateOf(artifact string, percent int, match string) releasestore.Candidate {
	return releasestore.Candidate{
		ReleaseID: uuid.NewString(), Digest: fleet.ReleaseDigest([]byte(artifact)), SchemaVersion: 1, Artifact: artifact, Percent: percent, Match: match,
	}
}

func TestAStableReleaseAndItsCandidateAreActivatedAndAdmittedTogether(t *testing.T) {
	r := newRig(t)
	acct, agent := uuid.NewString(), uuid.NewString()
	stable := item(acct, agent, "dev", 1, `{"v":1}`)
	cand := candidateOf(`{"v":2}`, 10, "channel=preview")
	if err := r.writer.Activate(ctx, stable, &cand); err != nil {
		t.Fatalf("Activate: %v", err)
	}
	got, err := r.reader.AdmitSplit(ctx, acct, agent, "dev")
	if err != nil {
		t.Fatalf("AdmitSplit: %v", err)
	}
	if got.Stable.ReleaseID != stable.ReleaseID || got.Stable.Artifact != stable.Artifact || got.Stable.Generation != 1 {
		t.Fatalf("stable = %+v", got.Stable)
	}
	c := got.Candidate
	if c == nil || c.ReleaseID != cand.ReleaseID || c.Artifact != cand.Artifact || c.Digest != cand.Digest || c.Percent != 10 || c.Match != "channel=preview" || c.Generation != 1 {
		t.Fatalf("candidate = %+v", c)
	}
	// What exists today keeps working: admission without a split gets the stable release only.
	plain, err := r.reader.Admit(ctx, acct, agent, "dev")
	if err != nil || plain.ReleaseID != stable.ReleaseID {
		t.Fatalf("Admit = %+v, %v; want the stable release", plain, err)
	}
}

func TestAReleaseWithoutACandidateHasNoSplit(t *testing.T) {
	r := newRig(t)
	acct, agent := uuid.NewString(), uuid.NewString()
	if err := r.writer.Load(ctx, item(acct, agent, "dev", 1, `{"v":1}`)); err != nil {
		t.Fatal(err)
	}
	got, err := r.reader.AdmitSplit(ctx, acct, agent, "dev")
	if err != nil || got.Candidate != nil {
		t.Fatalf("AdmitSplit = %+v, %v; want no candidate", got, err)
	}
}

func TestALaterGenerationReplacesOrClearsTheCandidateAndAnOlderOneChangesNothing(t *testing.T) {
	r := newRig(t)
	acct, agent := uuid.NewString(), uuid.NewString()
	stable := item(acct, agent, "dev", 1, `{"v":1}`)
	first := candidateOf(`{"v":2}`, 5, "")
	if err := r.writer.Activate(ctx, stable, &first); err != nil {
		t.Fatal(err)
	}
	// Generation 2 raises the share (the same candidate release, a new share).
	raised := stable
	raised.Generation = 2
	more := first
	more.Percent = 25
	if err := r.writer.Activate(ctx, raised, &more); err != nil {
		t.Fatalf("raise: %v", err)
	}
	got, _ := r.reader.AdmitSplit(ctx, acct, agent, "dev")
	if got.Candidate == nil || got.Candidate.Percent != 25 || got.Stable.Generation != 2 {
		t.Fatalf("after raising = %+v", got)
	}
	// A late, older message changes nothing, and says so: it is not reported as applied.
	if err := r.writer.Activate(ctx, stable, &first); !errors.Is(err, releasestore.ErrSuperseded) {
		t.Fatalf("an older generation: err = %v, want ErrSuperseded", err)
	}
	if got, _ := r.reader.AdmitSplit(ctx, acct, agent, "dev"); got.Candidate == nil || got.Candidate.Percent != 25 || got.Stable.Generation != 2 {
		t.Fatalf("an older generation moved the pointer: %+v", got)
	}
	// The flip: the candidate becomes the stable release; nothing is left as a candidate.
	flip := fleet.Item{AccountID: acct, AgentID: agent, Environment: "dev", Generation: 3, State: "ACTIVE", ReleaseID: more.ReleaseID, Digest: more.Digest, SchemaVersion: 1, Artifact: more.Artifact}
	if err := r.writer.Load(ctx, flip); err != nil {
		t.Fatalf("flip: %v", err)
	}
	got, _ = r.reader.AdmitSplit(ctx, acct, agent, "dev")
	if got.Candidate != nil || got.Stable.ReleaseID != more.ReleaseID || got.Stable.Generation != 3 {
		t.Fatalf("after the flip = %+v", got)
	}
}

func TestACandidateThatIsNotValidIsRefusedAndStoresNothing(t *testing.T) {
	r := newRig(t)
	acct, agent := uuid.NewString(), uuid.NewString()
	stable := item(acct, agent, "dev", 1, `{"v":1}`)
	bad := map[string]releasestore.Candidate{
		"the same release as the stable one": {ReleaseID: stable.ReleaseID, Digest: stable.Digest, SchemaVersion: 1, Artifact: stable.Artifact, Percent: 10},
		"a share over 100":                   candidateOf(`{"v":2}`, 101, ""),
		"a negative share":                   candidateOf(`{"v":2}`, -1, ""),
		"a match that is too long":           candidateOf(`{"v":2}`, 10, strings.Repeat("a", 2049)),
		"a match with a NUL":                 candidateOf(`{"v":2}`, 10, "a\x00b"),
		"a release id that is not a uuid":    {ReleaseID: "nope", Digest: fleet.ReleaseDigest([]byte(`{"v":2}`)), SchemaVersion: 1, Artifact: `{"v":2}`, Percent: 10},
	}
	wrong := candidateOf(`{"v":2}`, 10, "")
	wrong.Digest = fleet.ReleaseDigest([]byte(`{"v":3}`))
	bad["an artifact that does not match its digest"] = wrong
	for name, c := range bad {
		if err := r.writer.Activate(ctx, stable, &c); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if _, err := r.reader.AdmitSplit(ctx, acct, agent, "dev"); !errors.Is(err, releasestore.ErrNotActive) {
		t.Fatalf("a refused activation left a pointer: %v", err)
	}
	var n int
	if err := r.db.Admin.QueryRow(ctx, `SELECT count(*) FROM compiled_releases`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("a refused activation stored %d releases (%v): it must be all or nothing", n, err)
	}
}

func TestRevokingClearsTheCandidateAndAdmissionRefuses(t *testing.T) {
	r := newRig(t)
	acct, agent := uuid.NewString(), uuid.NewString()
	stable := item(acct, agent, "dev", 1, `{"v":1}`)
	cand := candidateOf(`{"v":2}`, 10, "")
	if err := r.writer.Activate(ctx, stable, &cand); err != nil {
		t.Fatal(err)
	}
	if err := r.writer.Unload(ctx, stable.Key()); err != nil {
		t.Fatalf("Unload: %v", err)
	}
	if _, err := r.reader.AdmitSplit(ctx, acct, agent, "dev"); !errors.Is(err, releasestore.ErrNotActive) {
		t.Fatalf("AdmitSplit after a revocation = %v, want ErrNotActive", err)
	}
	var n int
	if err := r.db.Admin.QueryRow(ctx, `SELECT count(*) FROM serving_releases WHERE candidate_release_id IS NOT NULL`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d revoked pointers still name a candidate (%v)", n, err)
	}
}

func TestACandidateOfAnotherAccountIsNeverAdmitted(t *testing.T) {
	r := newRig(t)
	a, b := uuid.NewString(), uuid.NewString()
	agentA, agentB := uuid.NewString(), uuid.NewString()
	candA := candidateOf(`{"a":2}`, 50, "")
	if err := r.writer.Activate(ctx, item(a, agentA, "dev", 1, `{"a":1}`), &candA); err != nil {
		t.Fatal(err)
	}
	if err := r.writer.Load(ctx, item(b, agentB, "dev", 1, `{"b":1}`)); err != nil {
		t.Fatal(err)
	}
	if got, err := r.reader.AdmitSplit(ctx, b, agentB, "dev"); err != nil || got.Candidate != nil {
		t.Fatalf("account B sees %+v, %v", got, err)
	}
	if _, err := r.reader.AdmitSplit(ctx, b, agentA, "dev"); !errors.Is(err, releasestore.ErrNotActive) {
		t.Fatalf("account B admitted account A's agent: %v", err)
	}
}

// Whatever order and mix of activations, flips, stale messages and revocations arrive, the pointer
// follows a plain model: it only moves forward, the pair changes together, and a candidate is never
// the stable release.
func TestAnySequenceOfActivationsFollowsTheForwardOnlyModel(t *testing.T) {
	r := newRig(t)
	acct, agent := uuid.NewString(), uuid.NewString()
	rng := rand.New(rand.NewPCG(3, 5))
	artifact := func(n int) string { return fmt.Sprintf(`{"release":%d}`, n) }
	releases := map[int]fleet.Item{}
	release := func(n int, generation int64) fleet.Item {
		it, ok := releases[n]
		if !ok {
			it = item(acct, agent, "dev", 1, artifact(n))
			releases[n] = it
		}
		it.Generation = generation
		return it
	}
	type model struct {
		stable, cand, percent int // cand is -1 for none
		active                bool
		generation            int64
	}
	var m *model
	var next int64
	for step := range 150 {
		switch rng.IntN(5) {
		case 0, 1: // a new generation, with or without a candidate
			next++
			s := rng.IntN(4)
			var cand *releasestore.Candidate
			mm := model{stable: s, cand: -1, active: true, generation: next}
			if rng.IntN(2) == 0 {
				c := (s + 1 + rng.IntN(3)) % 4
				ci := release(c, next)
				cand = &releasestore.Candidate{ReleaseID: ci.ReleaseID, Digest: ci.Digest, SchemaVersion: 1, Artifact: ci.Artifact, Percent: rng.IntN(101)}
				mm.cand, mm.percent = c, cand.Percent
			}
			if err := r.writer.Activate(ctx, release(s, next), cand); err != nil {
				t.Fatalf("step %d: %v", step, err)
			}
			m = &mm
		case 2: // a stale or duplicate message: never newer than what the pointer holds
			if m != nil {
				old := 1 + rng.Int64N(m.generation)
				// Refused as superseded, or harmless when it is the very release the pointer holds.
				if err := r.writer.Activate(ctx, release(rng.IntN(4), old), nil); err != nil && !errors.Is(err, releasestore.ErrSuperseded) {
					t.Fatalf("step %d, a stale message: %v", step, err)
				}
			}
		case 3: // a revocation
			if err := r.writer.Unload(ctx, release(0, 1).Key()); err != nil {
				t.Fatalf("step %d, unload: %v", step, err)
			}
			if m != nil {
				m.active, m.cand = false, -1
			}
		default: // only read
		}
		got, err := r.reader.AdmitSplit(ctx, acct, agent, "dev")
		if m == nil || !m.active {
			if !errors.Is(err, releasestore.ErrNotActive) {
				t.Fatalf("step %d: AdmitSplit = %+v, %v; want nothing active", step, got, err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("step %d: %v", step, err)
		}
		if got.Stable.Artifact != artifact(m.stable) || got.Stable.Generation != m.generation {
			t.Fatalf("step %d: stable %q at generation %d, the model has release %d at %d", step, got.Stable.Artifact, got.Stable.Generation, m.stable, m.generation)
		}
		if (got.Candidate == nil) != (m.cand < 0) {
			t.Fatalf("step %d: candidate %+v, the model has %d", step, got.Candidate, m.cand)
		}
		if c := got.Candidate; c != nil && (c.Artifact != artifact(m.cand) || c.Percent != m.percent || c.ReleaseID == got.Stable.ReleaseID) {
			t.Fatalf("step %d: candidate %+v, the model has release %d at %d%%", step, c, m.cand, m.percent)
		}
	}
}

// A reader never sees a stable release of one activation with the candidate of another.
func TestAReaderNeverSeesHalfOfAnActivation(t *testing.T) {
	r := newRig(t)
	acct, agent := uuid.NewString(), uuid.NewString()
	// Two activations that differ in both releases.
	s1, c1 := item(acct, agent, "dev", 1, `{"s":1}`), candidateOf(`{"c":1}`, 10, "")
	s2, c2 := item(acct, agent, "dev", 2, `{"s":2}`), candidateOf(`{"c":2}`, 20, "")
	if err := r.writer.Activate(ctx, s1, &c1); err != nil {
		t.Fatal(err)
	}
	valid := map[string]string{s1.Artifact: c1.Artifact, s2.Artifact: c2.Artifact}
	done := make(chan struct{})
	var wg sync.WaitGroup
	var bad string
	var once sync.Once
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-done:
					return
				default:
				}
				got, err := r.reader.AdmitSplit(ctx, acct, agent, "dev")
				if err != nil {
					once.Do(func() { bad = err.Error() })
					return
				}
				if got.Candidate == nil || valid[got.Stable.Artifact] != got.Candidate.Artifact {
					once.Do(func() { bad = fmt.Sprintf("stable %s with candidate %+v", got.Stable.Artifact, got.Candidate) })
					return
				}
			}
		}()
	}
	if err := r.writer.Activate(ctx, s2, &c2); err != nil {
		t.Fatal(err)
	}
	close(done)
	wg.Wait()
	if bad != "" {
		t.Fatalf("a reader saw a pair that was never activated: %s", bad)
	}
}

// The fleet agent hands the Writer a fleet.Item; a candidate on the item is activated with the stable
// release, probed with it, and the writer says it can serve one.
func TestTheWriterLoadsAnItemWithACandidateAndProbesBoth(t *testing.T) {
	r := newRig(t)
	acct, agent := uuid.NewString(), uuid.NewString()
	it := item(acct, agent, "dev", 1, `{"v":1}`)
	it.Candidate = &fleet.Candidate{ReleaseID: uuid.NewString(), Digest: fleet.ReleaseDigest([]byte(`{"v":2}`)), SchemaVersion: 1, Artifact: `{"v":2}`, Percent: 15, Match: "robotelos.io/channel=preview"}
	if err := r.writer.Load(ctx, it); err != nil {
		t.Fatalf("Load: %v", err)
	}
	got, err := r.reader.AdmitSplit(ctx, acct, agent, "dev")
	if err != nil || got.Candidate == nil || got.Candidate.Percent != 15 || got.Candidate.Match != "robotelos.io/channel=preview" || got.Candidate.Digest != it.Candidate.Digest {
		t.Fatalf("AdmitSplit = %+v, %v", got, err)
	}
	if err := r.writer.Probe(ctx, it.Key()); err != nil {
		t.Fatalf("Probe: %v", err)
	}
	var _ fleet.CandidateRuntime = r.writer
	// A candidate that does not match its digest is refused, and nothing is stored.
	bad := item(acct, agent, "dev", 2, `{"v":1}`)
	bad.Candidate = &fleet.Candidate{ReleaseID: uuid.NewString(), Digest: it.Candidate.Digest, SchemaVersion: 1, Artifact: `{"v":"other"}`, Percent: 5}
	if err := r.writer.Load(ctx, bad); err == nil {
		t.Fatal("a candidate that does not match its digest was activated")
	}
	if got, _ := r.reader.AdmitSplit(ctx, acct, agent, "dev"); got.Stable.Generation != 1 || got.Candidate == nil || got.Candidate.Percent != 15 {
		t.Fatalf("a refused candidate changed the pointer: %+v", got)
	}
}

// Generations are comparable only within one epoch of the control plane: after a restore of the control
// database its generations are lower, and the pointer must take them once the epoch has changed, and only then.
func TestAPointerTakesALowerGenerationOnlyFromANewEpoch(t *testing.T) {
	r := newRig(t)
	acct, agent := uuid.NewString(), uuid.NewString()
	epochA, epochB := uuid.NewString(), uuid.NewString()
	at := func(epoch string, gen int64, artifact string) fleet.Item {
		it := item(acct, agent, "dev", gen, artifact)
		it.ControlEpoch = epoch
		return it
	}
	if err := r.writer.Load(ctx, at(epochA, 5, `{"v":5}`)); err != nil {
		t.Fatal(err)
	}
	if err := r.writer.Load(ctx, at(epochA, 3, `{"v":3}`)); !errors.Is(err, releasestore.ErrSuperseded) {
		t.Fatalf("a lower generation of the same epoch: err = %v, want ErrSuperseded", err)
	}
	restored := at(epochB, 2, `{"v":"restored"}`)
	if err := r.writer.Load(ctx, restored); err != nil {
		t.Fatalf("the first delivery of a new epoch must be taken whatever its generation: %v", err)
	}
	got, err := r.reader.Admit(ctx, acct, agent, "dev")
	if err != nil || got.Generation != 2 || got.Digest != restored.Digest {
		t.Fatalf("admitted %+v, %v, want the restored release at generation 2", got, err)
	}
	// Inside the new epoch the pointer is forward only again.
	if err := r.writer.Load(ctx, at(epochB, 1, `{"v":1}`)); !errors.Is(err, releasestore.ErrSuperseded) {
		t.Fatalf("a lower generation of the new epoch: err = %v, want ErrSuperseded", err)
	}
}
