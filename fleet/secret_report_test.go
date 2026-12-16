// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleet_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"

	fleetv1 "github.com/robotelos/robotelos/api/robotelos/fleet/v1"
	"github.com/robotelos/robotelos/fleet"
)

// secretControl is a control plane with the observation stream (unless noObserve) and the sequenced unary reports,
// secret reports included. It records the epoch and the sequence of every unary report, of every kind.
type secretControl struct {
	*watchedControl
	umu     sync.Mutex
	epochs  []string
	seqs    []int64
	secrets [][]fleet.SecretStatus
}

func newSecretControl(c *scriptedControl) *secretControl {
	return &secretControl{watchedControl: newWatched(c)}
}

func (s *secretControl) note(epoch string, seq int64) {
	s.epochs = append(s.epochs, epoch)
	s.seqs = append(s.seqs, seq)
}

func (s *secretControl) ReportStatusSeq(_ context.Context, epoch string, seq int64, _ []fleet.StatusReport) error {
	s.umu.Lock()
	defer s.umu.Unlock()
	s.note(epoch, seq)
	return nil
}

func (s *secretControl) ReportPoolsSeq(_ context.Context, epoch string, seq int64, _ []fleet.PoolStatus) error {
	s.umu.Lock()
	defer s.umu.Unlock()
	s.note(epoch, seq)
	return nil
}

func (s *secretControl) ReportSecretsSeq(_ context.Context, epoch string, seq int64, reports []fleet.SecretStatus) error {
	s.umu.Lock()
	defer s.umu.Unlock()
	s.note(epoch, seq)
	s.secrets = append(s.secrets, append([]fleet.SecretStatus(nil), reports...))
	return nil
}

func (s *secretControl) secretReports() [][]fleet.SecretStatus {
	s.umu.Lock()
	defer s.umu.Unlock()
	return append([][]fleet.SecretStatus(nil), s.secrets...)
}

func secretAgent(t *testing.T, c fleet.Control, cache fleet.Cache, rv fleet.SecretRevoker) *fleet.Agent {
	t.Helper()
	a, err := fleet.New(c, newRecordingRuntime(), nil, cache, fleet.Options{
		MinBackoff: time.Millisecond, MaxBackoff: 5 * time.Millisecond, WaitTimeout: 5 * time.Millisecond, ResyncEvery: time.Hour,
		RevokeMinBackoff: time.Millisecond, RevokeMaxBackoff: 5 * time.Millisecond, SecretRevoker: rv,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func secretObjects(objs []fleet.ObservedObject) map[string]string {
	out := map[string]string{}
	for _, o := range objs {
		if o.Kind == "secret" {
			out[o.Name] = o.Phase
		}
	}
	return out
}

func statesOf(reports []fleet.SecretStatus) map[string]string {
	out := map[string]string{}
	for _, r := range reports {
		out[r.VersionID] = r.State
	}
	return out
}

func TestSecretStatesGoOnTheObserveStreamAsChangesOnly(t *testing.T) {
	rs := revocations()
	c := newSecretControl(&scriptedControl{snapshots: []fleet.Snapshot{withRevocations(snap(1), rs...)}})
	// Two failures: the second reconcile may retry the write (its backoff is short), and it must fail there too.
	rv := &fakeRevoker{script: map[fleet.SecretRevocation][]error{rs[0]: {errOutcomeUnknown, errOutcomeUnknown}}}
	a := secretAgent(t, c, nil, rv)
	for range 2 {
		if err := a.Reconcile(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	s := c.session(0)
	if s == nil {
		t.Fatal("no observation stream was opened")
	}
	// sent lists every secret object the stream carried, in the state of the world and as upserts.
	sent := func() []fleet.ObservedObject {
		_, states, upserts, _, _ := s.snapshot()
		var out []fleet.ObservedObject
		for _, st := range states {
			out = append(out, st...)
		}
		out = append(out, upserts...)
		var secrets []fleet.ObservedObject
		for _, o := range out {
			if o.Kind == "secret" {
				secrets = append(secrets, o)
			}
		}
		return secrets
	}
	first := sent()
	if got := secretObjects(first); len(first) != 2 || got["sv_01"] != fleet.SecretUnresolved || got["sv_02"] != fleet.SecretApplied {
		t.Fatalf("secret objects = %+v, want sv_01 UNRESOLVED and sv_02 APPLIED, named by version id, each sent once (a repeated snapshot changes no state)", first)
	}
	run(t, a)
	eventually(t, "the retried write to be reported APPLIED", func() bool {
		all := sent()
		return len(all) > 2 && all[len(all)-1].Name == "sv_01" && all[len(all)-1].Phase == fleet.SecretApplied
	})
	time.Sleep(30 * time.Millisecond)
	if all := sent(); len(all) != 3 {
		t.Fatalf("secret objects sent = %+v, want exactly one more after the first two: the change of sv_01 from UNRESOLVED to APPLIED", all)
	}
	if len(c.secretReports()) != 0 {
		t.Fatal("secret states also went by the unary call while the stream carried them")
	}
}

func TestANewObserveStreamStartsWithTheSecretStates(t *testing.T) {
	rs := revocations()
	c := newSecretControl(&scriptedControl{snapshots: []fleet.Snapshot{withRevocations(snap(1), rs...)}})
	a := secretAgent(t, c, nil, &fakeRevoker{})
	if err := a.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	c.session(0).kill()
	if err := a.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	s1 := c.session(1)
	if s1 == nil {
		t.Fatal("no new stream was opened")
	}
	_, states, _, _, _ := s1.snapshot()
	if len(states) != 1 || len(secretObjects(states[0])) != 2 {
		t.Fatalf("the new stream started with %v, want both secret states", states)
	}
}

func TestWithoutAStreamSecretStatesGoAsTheWholeSetInTheUnaryEpoch(t *testing.T) {
	rs := revocations()
	c := newSecretControl(&scriptedControl{snapshots: []fleet.Snapshot{withRevocations(snap(1), rs...)}})
	c.noObserve = true
	rv := &fakeRevoker{script: map[fleet.SecretRevocation][]error{rs[0]: {errors.New("down")}}}
	a := secretAgent(t, c, nil, rv)
	if err := a.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	reports := c.secretReports()
	if len(reports) != 1 {
		t.Fatalf("unary secret reports = %d, want one", len(reports))
	}
	if got := statesOf(reports[0]); len(reports[0]) != 2 || got["sv_01"] != fleet.SecretUnresolved || got["sv_02"] != fleet.SecretApplied {
		t.Fatalf("report = %+v, want the whole set: sv_01 UNRESOLVED, sv_02 APPLIED", reports[0])
	}
	if r := reports[0][0]; r.Environment != rs[0].Environment || r.SecretRef != rs[0].SecretRef {
		t.Fatalf("report entry = %+v, want the environment and reference of the revocation", r)
	}
	run(t, a)
	eventually(t, "a unary report with both applied", func() bool {
		rr := c.secretReports()
		last := statesOf(rr[len(rr)-1])
		return last["sv_01"] == fleet.SecretApplied && last["sv_02"] == fleet.SecretApplied
	})
	for _, r := range c.secretReports() {
		if len(r) != 2 {
			t.Fatalf("a unary secret report holds %d entries, want always the whole set of 2", len(r))
		}
	}
	c.umu.Lock()
	defer c.umu.Unlock()
	for i := range c.seqs {
		if c.epochs[i] == "" || c.seqs[i] < 1 {
			t.Fatalf("report %d has epoch %q and seq %d: never empty, never below 1", i, c.epochs[i], c.seqs[i])
		}
		if i > 0 && (c.epochs[i] != c.epochs[0] || c.seqs[i] <= c.seqs[i-1]) {
			t.Fatalf("epochs %v, seqs %v: one epoch for the run and a sequence that rises over every kind", c.epochs, c.seqs)
		}
	}
}

func TestARestartedAgentReportsTheCachedRevocationsAgain(t *testing.T) {
	rs := revocations()
	cache := &memoryCache{}
	if err := cache.Store(withRevocations(snap(1), rs...)); err != nil {
		t.Fatal(err)
	}
	c := newSecretControl(&scriptedControl{failNext: 1 << 30}) // no snapshot can be fetched
	c.noObserve = true
	rv := &fakeRevoker{}
	a := secretAgent(t, c, cache, rv)
	run(t, a)
	eventually(t, "the cached revocations to be reported applied", func() bool {
		rr := c.secretReports()
		if len(rr) == 0 {
			return false
		}
		last := statesOf(rr[len(rr)-1])
		return len(last) == 2 && last["sv_01"] == fleet.SecretApplied && last["sv_02"] == fleet.SecretApplied
	})
	for _, r := range rs {
		if rv.count(r) != 1 {
			t.Fatalf("a cached revocation was written %d times, want once", rv.count(r))
		}
	}
}

func TestAnAgentWithoutRevocationsSendsNoSecretReport(t *testing.T) {
	c := newSecretControl(&scriptedControl{snapshots: []fleet.Snapshot{snap(1)}})
	c.noObserve = true
	a := secretAgent(t, c, nil, &fakeRevoker{})
	if err := a.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := len(c.secretReports()); n != 0 {
		t.Fatalf("secret reports = %d, want none: a control plane of before ReportSecrets must not be asked", n)
	}
}

// secretCoordinator records the secret reports that cross the wire.
type secretCoordinator struct {
	fleetv1.UnimplementedFleetSyncServer
	mu   sync.Mutex
	reqs []*fleetv1.ReportSecretsRequest
}

func (s *secretCoordinator) ReportSecrets(_ context.Context, r *fleetv1.ReportSecretsRequest) (*fleetv1.ReportSecretsResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reqs = append(s.reqs, r)
	return &fleetv1.ReportSecretsResponse{AckedSeq: r.GetSeq()}, nil
}

func TestTheGRPCClientSendsSecretReportsWithTheirEpochAndSequence(t *testing.T) {
	stub := &secretCoordinator{}
	server := grpc.NewServer()
	fleetv1.RegisterFleetSyncServer(server, stub)
	l, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = server.Serve(l) }()
	t.Cleanup(server.Stop)
	c, err := fleet.Dial(fleet.DialOptions{Address: l.Addr().String(), Credential: "mfl_secret"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	var _ fleet.SecretReporter = c

	ctx := context.Background()
	reports := []fleet.SecretStatus{
		{Environment: "dev", SecretRef: "secret://models/m-1", VersionID: "sv_01", State: fleet.SecretApplied},
		{Environment: "prod", SecretRef: "secret://models/m-2", VersionID: "sv_02", State: fleet.SecretUnresolved},
	}
	if err := c.ReportSecretsSeq(ctx, "e1", 3, reports); err != nil {
		t.Fatal(err)
	}
	for name, call := range map[string]func() error{
		"no epoch":    func() error { return c.ReportSecretsSeq(ctx, "", 4, reports) },
		"no sequence": func() error { return c.ReportSecretsSeq(ctx, "e1", 0, reports) },
	} {
		if err := call(); err == nil {
			t.Fatalf("%s: a secret report was sent", name)
		}
	}
	stub.mu.Lock()
	defer stub.mu.Unlock()
	if len(stub.reqs) != 1 {
		t.Fatalf("requests = %d, want one: a report without an epoch or a sequence never leaves the agent", len(stub.reqs))
	}
	r := stub.reqs[0]
	got := r.GetReports()
	if r.GetEpoch() != "e1" || r.GetSeq() != 3 || len(got) != 2 ||
		got[0].GetState() != fleetv1.SecretRevocationState_SECRET_REVOCATION_STATE_APPLIED || got[0].GetVersionId() != "sv_01" || got[0].GetEnvironment() != "dev" || got[0].GetSecretRef() != "secret://models/m-1" ||
		got[1].GetState() != fleetv1.SecretRevocationState_SECRET_REVOCATION_STATE_UNRESOLVED {
		t.Fatalf("request = %v", r)
	}
}

// Two revocations of one version id (another account) are one report entry: APPLIED only when both writes are confirmed.
func TestAVersionIsReportedAppliedOnlyWhenEveryRevocationOfItIs(t *testing.T) {
	a1 := fleet.SecretRevocation{AccountID: "acc-1", Environment: "dev", SecretRef: "secret://models/m-1", VersionID: "sv_01"}
	a2 := a1
	a2.AccountID = "acc-2"
	c := newSecretControl(&scriptedControl{snapshots: []fleet.Snapshot{withRevocations(snap(1), a1, a2)}})
	c.noObserve = true
	rv := &fakeRevoker{script: map[fleet.SecretRevocation][]error{a2: {errors.New("down")}}}
	a := secretAgent(t, c, nil, rv)
	if err := a.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	first := c.secretReports()[0]
	if len(first) != 1 || first[0].VersionID != "sv_01" || first[0].State != fleet.SecretUnresolved {
		t.Fatalf("report = %+v, want one entry for sv_01, UNRESOLVED while one of its writes failed", first)
	}
	run(t, a)
	eventually(t, "the version to be reported applied", func() bool {
		rr := c.secretReports()
		last := rr[len(rr)-1]
		return len(last) == 1 && last[0].State == fleet.SecretApplied
	})
}
