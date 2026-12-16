// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleet_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/fleet"
)

// fakeMarks stands for the marks of the fleet's data database: what is marked stays marked, also for a second agent.
type fakeMarks struct {
	mu     sync.Mutex
	marked map[string]bool
	err    error
	reads  int
}

func newFakeMarks() *fakeMarks { return &fakeMarks{marked: map[string]bool{}} }

func (m *fakeMarks) HasMark(_ context.Context, key string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reads++
	if m.err != nil {
		return false, m.err
	}
	return m.marked[key], nil
}

func (m *fakeMarks) mark(key string) { m.mu.Lock(); m.marked[key] = true; m.mu.Unlock() }

func (m *fakeMarks) fail(err error) { m.mu.Lock(); m.err = err; m.mu.Unlock() }

func newMarkedAgent(t *testing.T, c fleet.Control, rt fleet.Runtime, cache fleet.Cache, marks fleet.RevisionMarks) *fleet.Agent {
	t.Helper()
	a, err := fleet.New(c, rt, nil, cache, fleet.Options{
		MinBackoff: time.Millisecond, MaxBackoff: 5 * time.Millisecond, WaitTimeout: 5 * time.Millisecond,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Marks: marks,
	})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// Once a revision was stored for an agent and environment, a later item without one is refused before the runtime sees
// it: no Load, the release that served keeps serving, Degraded at the digest that serves. That holds for an item from an
// old control plane and for one the control plane sent without a revision because it could not compute one.
func TestAgentRefusesAnItemWithoutRevisionOnceOneWasStored(t *testing.T) {
	good := withRevision(t, release(1, `{"v":1}`), connection("s1", "https://a.example/mcp"))
	plain := release(2, `{"v":2}`)
	hashError := release(2, `{"v":2}`) // connections, but both revision slots cleared
	hashError.Connections = []fleet.Connection{connection("s1", "https://a.example/mcp")}
	for name, next := range map[string]fleet.Item{"no revision": plain, "hash error": hashError} {
		c := &scriptedControl{snapshots: []fleet.Snapshot{snap(1, good), snap(2, next)}}
		rt := revisionRuntime{newRecordingRuntime()}
		marks := newFakeMarks()
		a := newMarkedAgent(t, c, rt, nil, marks)
		reconcileAll(t, a, 1)
		if rt.loads() != 1 || c.lastStatus(t).Phase != "Ready" {
			t.Fatalf("%s: loads = %d, status %+v; want the revision applied", name, rt.loads(), c.lastStatus(t))
		}
		marks.mark(good.Key()) // the database marks the first usable revision
		reconcileAll(t, a, 2)
		if rt.loads() != 1 {
			t.Fatalf("%s: loads = %d, want no Load for an item without revision", name, rt.loads())
		}
		st := c.lastStatus(t)
		if st.Phase != "Degraded" || st.Digest != good.Digest || st.Generation != 2 || !strings.Contains(st.Message, "revision was stored") {
			t.Fatalf("%s: status = %+v, want Degraded at the digest that serves, naming the stored revision", name, st)
		}
		if rt.loaded[good.Key()] != good.Digest {
			t.Fatalf("%s: the previous release no longer serves", name)
		}
	}
}

// A revoke applies also once a revision was stored, and needs no mark read.
func TestAgentRevokesAMarkedItemWithoutRevision(t *testing.T) {
	live := withRevision(t, release(1, `{"v":1}`), connection("s1", "https://a.example/mcp"))
	revoked := release(2, `{"v":1}`)
	revoked.State = "REVOKED"
	c := &scriptedControl{snapshots: []fleet.Snapshot{snap(1, live), snap(2, revoked)}}
	rt := revisionRuntime{newRecordingRuntime()}
	marks := newFakeMarks()
	a := newMarkedAgent(t, c, rt, nil, marks)
	reconcileAll(t, a, 1)
	marks.mark(live.Key())
	reads := marks.reads
	reconcileAll(t, a, 1)
	if _, ok := rt.loaded[live.Key()]; ok {
		t.Fatal("a marked revoke did not unload")
	}
	if st := c.lastStatus(t); st.Phase != "Applied" {
		t.Fatalf("status = %+v, want the revoke applied", st)
	}
	if marks.reads != reads {
		t.Fatalf("mark reads = %d, want none for a revoke", marks.reads-reads)
	}
}

// A mark that cannot be read refuses the item: the agent cannot tell whether a revision was stored, so it fails closed.
// A release that was Ready turns Degraded until a read succeeds again, and it keeps serving meanwhile.
func TestAgentRefusesAnItemWithoutRevisionWhenTheMarkCannotBeRead(t *testing.T) {
	it := release(1, `{"v":1}`)
	c := &scriptedControl{snapshots: []fleet.Snapshot{snap(1, it)}}
	rt := revisionRuntime{newRecordingRuntime()}
	marks := newFakeMarks()
	marks.fail(errors.New("data database unreachable"))
	a := newMarkedAgent(t, c, rt, nil, marks)
	reconcileAll(t, a, 1)
	if rt.loads() != 0 {
		t.Fatalf("loads = %d, want none while the mark cannot be read", rt.loads())
	}
	if st := c.lastStatus(t); st.Phase != "Degraded" || !strings.Contains(st.Message, "revision") {
		t.Fatalf("status = %+v, want Degraded naming the revision", st)
	}
	marks.fail(nil)
	reconcileAll(t, a, 1)
	if rt.loads() != 1 || c.lastStatus(t).Phase != "Ready" {
		t.Fatalf("loads = %d, status %+v; want it applied once the mark reads as absent", rt.loads(), c.lastStatus(t))
	}
	marks.fail(errors.New("data database unreachable"))
	reconcileAll(t, a, 1)
	if st := c.lastStatus(t); rt.loads() != 1 || st.Phase != "Degraded" || st.Digest != it.Digest {
		t.Fatalf("loads = %d, status = %+v; want the Ready release Degraded at its digest, not loaded again", rt.loads(), st)
	}
}

// The refusal holds after a restart: the second agent reads the mark from the store, not from what the first one
// remembered, and loads nothing. With nothing applied since the start, it reports no digest.
func TestAgentRefusesAnItemWithoutRevisionAfterARestart(t *testing.T) {
	good := withRevision(t, release(1, `{"v":1}`), connection("s1", "https://a.example/mcp"))
	plain := release(2, `{"v":2}`)
	cache := &memoryCache{}
	marks := newFakeMarks()
	c := &scriptedControl{snapshots: []fleet.Snapshot{snap(1, good), snap(2, plain)}}
	first := newMarkedAgent(t, c, revisionRuntime{newRecordingRuntime()}, cache, marks)
	reconcileAll(t, first, 1)
	marks.mark(good.Key())
	reconcileAll(t, first, 1)

	rt := revisionRuntime{newRecordingRuntime()}
	second := newMarkedAgent(t, &scriptedControl{failNext: 100, snapshots: []fleet.Snapshot{snap(1)}}, rt, cache, marks)
	if err := second.Restore(context.Background()); err != nil {
		t.Fatal(err)
	}
	if rt.loads() != 0 {
		t.Fatalf("loads = %d after a restart, want none for an item without revision", rt.loads())
	}
	if st := second.State()[plain.Key()]; st.Phase != "Degraded" || st.Digest != "" || st.Generation != 2 {
		t.Fatalf("state = %+v, want Degraded at generation 2 with no digest", st)
	}
}

// The short-circuit for an unchanged item does not hide a mark that appeared after it was applied.
func TestAgentSeesAMarkThatAppearsAfterAnUnchangedItemWasApplied(t *testing.T) {
	it := release(1, `{"v":1}`)
	c := &scriptedControl{snapshots: []fleet.Snapshot{snap(1, it)}}
	rt := revisionRuntime{newRecordingRuntime()}
	marks := newFakeMarks()
	a := newMarkedAgent(t, c, rt, nil, marks)
	reconcileAll(t, a, 1)
	if c.lastStatus(t).Phase != "Ready" {
		t.Fatalf("status = %+v, want Ready before any mark", c.lastStatus(t))
	}
	marks.mark(it.Key())
	reconcileAll(t, a, 1)
	if st := c.lastStatus(t); st.Phase != "Degraded" || !strings.Contains(st.Message, "revision was stored") {
		t.Fatalf("status = %+v, want the unchanged item refused once marked", st)
	}
	if rt.loads() != 1 || rt.loaded[it.Key()] != it.Digest {
		t.Fatalf("loads = %d, loaded %v; want no new Load and the release still serving", rt.loads(), rt.loaded)
	}
}

// Without marks, a runtime that stores no revision applies an item without revision as before.
func TestAgentWithoutMarksAppliesAnItemWithoutRevision(t *testing.T) {
	it := release(2, `{"v":2}`)
	c := &scriptedControl{snapshots: []fleet.Snapshot{snap(1, it)}}
	rt := newRecordingRuntime()
	reconcileAll(t, newAgent(t, c, rt, nil, nil), 1)
	if rt.loads() != 1 || c.lastStatus(t).Phase != "Ready" {
		t.Fatalf("loads = %d, status %+v; want it applied", rt.loads(), c.lastStatus(t))
	}
}

// A runtime that stores revisions needs the marks: without them the agent could not keep the rule, so it is not built.
func TestNewRefusesARevisionRuntimeWithoutMarks(t *testing.T) {
	if _, err := fleet.New(&scriptedControl{}, revisionRuntime{newRecordingRuntime()}, nil, nil, fleet.Options{}); err == nil {
		t.Fatal("a runtime that stores revisions was accepted without marks")
	}
	if _, err := fleet.New(&scriptedControl{}, revisionRuntime{newRecordingRuntime()}, nil, nil, fleet.Options{Marks: newFakeMarks()}); err != nil {
		t.Fatalf("with marks: %v", err)
	}
	if _, err := fleet.New(&scriptedControl{}, newRecordingRuntime(), nil, nil, fleet.Options{}); err != nil {
		t.Fatalf("a runtime that stores no revision needs no marks: %v", err)
	}
}
