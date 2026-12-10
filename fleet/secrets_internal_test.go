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

// The control plane counts a fleet connected while it heard from it within 30 s (fleetstatus.ConnectedWithin). The agent
// says it is alive right before a pass of revocation writes, unless it sent anything within a tenth of the heartbeat
// interval, and the pass never lasts longer than the heartbeat interval: with the default values, and with a budget
// configured above it.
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
	// The worst silence in the idle loop with the defaults: a send just under the floor (a tenth of the heartbeat
	// interval) before a pass, so the pass sends no heartbeat; the whole pass budget; then the wait until the next wake,
	// at most min(HeartbeatEvery, WaitTimeout, the next write's backoff). It must stay under the control plane's 30 s.
	wake := min(a.opts.HeartbeatEvery, a.opts.WaitTimeout, a.opts.RevokeMaxBackoff)
	if gap := a.opts.HeartbeatEvery/10 + a.opts.RevokePassBudget + wake; gap >= 30*time.Second {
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

// countingSession is an observation stream that counts the heartbeats sent on it.
type countingSession struct {
	heartbeats int
	done       chan struct{}
}

func (*countingSession) SendState(int64, []ObservedObject) error { return nil }
func (*countingSession) SendUpsert(int64, ObservedObject) error  { return nil }
func (*countingSession) SendDelete(int64, string, string) error  { return nil }
func (s *countingSession) SendHeartbeat() error                  { s.heartbeats++; return nil }
func (*countingSession) Acked() int64                            { return 0 }
func (s *countingSession) Done() <-chan struct{}                 { return s.done }
func (*countingSession) Err() error                              { return nil }
func (*countingSession) Close() error                            { return nil }

type okRevoker struct{ writes int }

func (r *okRevoker) Revoke(context.Context, SecretRevocation) error { r.writes++; return nil }

// A write that is due is preceded by a heartbeat only when the agent sent nothing within a tenth of the heartbeat
// interval (the floor), and never without an observation stream. The interval is an hour, so the floor (6 min) is far
// from anything the test's own timing can reach.
func TestTheHeartbeatBeforeADueWriteKeepsItsFloor(t *testing.T) {
	const every = time.Hour
	for name, tc := range map[string]struct {
		session  bool
		lastSend time.Duration // how long before the write the agent last sent anything
		want     int
	}{
		"sent just now":               {session: true, lastSend: 0, want: 0},
		"sent just inside the floor":  {session: true, lastSend: every/10 - time.Minute, want: 0},
		"sent longer ago than floor":  {session: true, lastSend: every/10 + time.Minute, want: 1},
		"no stream, nothing sent yet": {session: false, lastSend: every, want: 0},
	} {
		t.Run(name, func(t *testing.T) {
			rv := &okRevoker{}
			a, err := New(nopControl{}, nopRuntime{}, nil, nil, Options{HeartbeatEvery: every, SecretRevoker: rv})
			if err != nil {
				t.Fatal(err)
			}
			a.takeSecrets([]SecretRevocation{{AccountID: "acc-1", Environment: "dev", SecretRef: "secret://models/m", VersionID: "sv_a"}})
			sess := &countingSession{done: make(chan struct{})}
			if tc.session {
				a.st.sess = sess
			}
			a.st.lastSend = time.Now().Add(-tc.lastSend)
			a.writeSecrets(context.Background())
			if rv.writes != 1 {
				t.Fatalf("writes = %d, want the due write", rv.writes)
			}
			if sess.heartbeats != tc.want {
				t.Fatalf("heartbeats before the write = %d, want %d", sess.heartbeats, tc.want)
			}
		})
	}
}
