// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleet

import (
	"context"
	"testing"
	"time"
)

type nopControl struct{}

func (nopControl) WaitRevision(context.Context, int64, time.Duration) (int64, error) { return 0, nil }

func (nopControl) Snapshot(context.Context) (Snapshot, error)         { return Snapshot{}, nil }
func (nopControl) ReportStatus(context.Context, []StatusReport) error { return nil }
func (nopControl) ReportPools(context.Context, []PoolStatus) error    { return nil }

type nopRuntime struct{}

func (nopRuntime) Load(context.Context, Item) error     { return nil }
func (nopRuntime) Probe(context.Context, string) error  { return nil }
func (nopRuntime) Unload(context.Context, string) error { return nil }

// The control plane counts a fleet connected while it heard from it within 30 s (fleetstatus.ConnectedWithin), and the
// agent says it is alive only between passes. So a pass of revocation writes never lasts longer than the heartbeat
// interval: with the default values, and with a budget configured above it.
func TestAPassOfRevocationWritesNeverOutlastsTheHeartbeatInterval(t *testing.T) {
	for name, o := range map[string]Options{
		"defaults":                         {},
		"a budget above the default beat":  {RevokePassBudget: time.Minute},
		"a budget above a configured beat": {HeartbeatEvery: 2 * time.Second, RevokePassBudget: 5 * time.Second},
	} {
		a, err := New(nopControl{}, nopRuntime{}, nil, nil, o)
		if err != nil {
			t.Fatal(err)
		}
		if a.opts.RevokePassBudget <= 0 || a.opts.RevokePassBudget > a.opts.HeartbeatEvery {
			t.Errorf("%s: pass budget %v, heartbeat every %v: a pass must not outlast the heartbeat interval", name, a.opts.RevokePassBudget, a.opts.HeartbeatEvery)
		}
	}
	a, err := New(nopControl{}, nopRuntime{}, nil, nil, Options{})
	if err != nil {
		t.Fatal(err)
	}
	// One silent stretch is at most one heartbeat interval plus one pass, well inside the control plane's 30 s.
	if gap := a.opts.HeartbeatEvery + a.opts.RevokePassBudget; gap >= 30*time.Second {
		t.Fatalf("with the defaults the agent can be silent for %v, want under 30 s", gap)
	}
	b, err := New(nopControl{}, nopRuntime{}, nil, nil, Options{HeartbeatEvery: 10 * time.Second, RevokePassBudget: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if b.opts.RevokePassBudget != time.Second {
		t.Fatalf("a budget below the heartbeat interval became %v, want it kept", b.opts.RevokePassBudget)
	}
}
