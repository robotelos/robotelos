// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetlink_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	fleetv1 "github.com/robotelos/robotelos/api/robotelos/fleet/v1"
	"github.com/robotelos/robotelos/fleetlink"
)

// scripted is a transport whose answers a test controls.
type scripted struct {
	mu    sync.Mutex
	name  string
	err   error // returned by every call while set
	calls int
	// capable is supports_secret_revocations of the last GetSnapshot request.
	capable bool
}

func (s *scripted) set(err error) { s.mu.Lock(); s.err = err; s.mu.Unlock() }
func (s *scripted) count() int    { s.mu.Lock(); defer s.mu.Unlock(); return s.calls }

func (s *scripted) answer() error { s.mu.Lock(); defer s.mu.Unlock(); s.calls++; return s.err }

func (s *scripted) WaitRevision(context.Context, *fleetv1.WaitRevisionRequest, ...grpc.CallOption) (*fleetv1.WaitRevisionResponse, error) {
	if err := s.answer(); err != nil {
		return nil, err
	}
	return &fleetv1.WaitRevisionResponse{Revision: 5}, nil
}

func (s *scripted) GetSnapshot(_ context.Context, in *fleetv1.GetSnapshotRequest, _ ...grpc.CallOption) (*fleetv1.Snapshot, error) {
	if err := s.answer(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.capable = in.GetSupportsSecretRevocations()
	s.mu.Unlock()
	return &fleetv1.Snapshot{FleetId: s.name}, nil
}

func (s *scripted) ReportSecrets(_ context.Context, in *fleetv1.ReportSecretsRequest, _ ...grpc.CallOption) (*fleetv1.ReportSecretsResponse, error) {
	if err := s.answer(); err != nil {
		return nil, err
	}
	return &fleetv1.ReportSecretsResponse{AckedSeq: in.GetSeq()}, nil
}

func (s *scripted) ReportStatus(context.Context, *fleetv1.ReportStatusRequest, ...grpc.CallOption) (*fleetv1.ReportStatusResponse, error) {
	if err := s.answer(); err != nil {
		return nil, err
	}
	return &fleetv1.ReportStatusResponse{}, nil
}

func (s *scripted) ReportPools(context.Context, *fleetv1.ReportPoolsRequest, ...grpc.CallOption) (*fleetv1.ReportPoolsResponse, error) {
	if err := s.answer(); err != nil {
		return nil, err
	}
	return &fleetv1.ReportPoolsResponse{}, nil
}

var down = status.Error(codes.Unavailable, "connection refused")

func newAuto(t *testing.T, retry time.Duration, cs ...*scripted) *fleetlink.Auto {
	t.Helper()
	var cands []fleetlink.Candidate
	for _, c := range cs {
		cands = append(cands, fleetlink.Candidate{Name: c.name, Client: c})
	}
	a, err := fleetlink.NewAuto(cands, fleetlink.AutoOptions{ProbeTimeout: time.Second, RetryPreferredEvery: retry})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func snapshotFrom(t *testing.T, a *fleetlink.Auto) string {
	t.Helper()
	s, err := a.GetSnapshot(context.Background(), &fleetv1.GetSnapshotRequest{})
	if err != nil {
		t.Fatalf("GetSnapshot: %v", err)
	}
	return s.GetFleetId()
}

func TestAutoUsesTheFirstTransportThatWorks(t *testing.T) {
	g, w := &scripted{name: "grpc"}, &scripted{name: "http"}
	a := newAuto(t, time.Hour, g, w)
	if got := snapshotFrom(t, a); got != "grpc" {
		t.Fatalf("served by %s, want the preferred transport", got)
	}
	if w.count() != 0 {
		t.Fatal("the fallback was used while the preferred transport worked")
	}
}

func TestAutoFallsBackWhenTheTransportIsUnavailableAndSaysWhichOneServes(t *testing.T) {
	g, w, s := &scripted{name: "grpc", err: down}, &scripted{name: "http", err: down}, &scripted{name: "third"}
	a := newAuto(t, time.Hour, g, w, s)
	if got := snapshotFrom(t, a); got != "third" {
		t.Fatalf("served by %s, want the last one that works", got)
	}
	if a.Active() != "third" {
		t.Fatalf("Active() = %q, want third", a.Active())
	}
	before := g.count()
	for range 5 {
		snapshotFrom(t, a)
	}
	if g.count() != before {
		t.Fatal("the agent kept trying the dead transport on every call")
	}
}

func TestAutoNeverFailsOverOnAnAnswer(t *testing.T) {
	for _, c := range []codes.Code{codes.Unauthenticated, codes.PermissionDenied, codes.InvalidArgument, codes.NotFound, codes.Internal} {
		g, w := &scripted{name: "grpc", err: status.Error(c, "no")}, &scripted{name: "http"}
		a := newAuto(t, time.Hour, g, w)
		if _, err := a.GetSnapshot(context.Background(), &fleetv1.GetSnapshotRequest{}); status.Code(err) != c {
			t.Errorf("%v: err = %v, want the answer returned as it is", c, err)
		}
		if w.count() != 0 {
			t.Errorf("%v: a refusal was retried on another transport", c)
		}
	}
}

func TestAutoFailsWhenEveryTransportIsDown(t *testing.T) {
	a := newAuto(t, time.Hour, &scripted{name: "grpc", err: down}, &scripted{name: "http", err: down})
	if _, err := a.GetSnapshot(context.Background(), &fleetv1.GetSnapshotRequest{}); status.Code(err) != codes.Unavailable {
		t.Fatalf("every transport down = %v, want Unavailable so that the agent backs off and retries", err)
	}
}

func TestAutoSwitchesBackToThePreferredTransportWhenItReturns(t *testing.T) {
	g, w := &scripted{name: "grpc", err: down}, &scripted{name: "http"}
	a := newAuto(t, 30*time.Millisecond, g, w)
	if got := snapshotFrom(t, a); got != "http" {
		t.Fatalf("served by %s, want the fallback", got)
	}
	g.set(nil) // the network is repaired
	time.Sleep(60 * time.Millisecond)
	if got := snapshotFrom(t, a); got != "grpc" {
		t.Fatalf("served by %s after the retry interval, want the preferred transport again", got)
	}
	if a.Active() != "grpc" {
		t.Fatalf("Active() = %q", a.Active())
	}
}

func TestAutoStaysOnTheFallbackWhileThePreferredOneIsStillDown(t *testing.T) {
	g, w := &scripted{name: "grpc", err: down}, &scripted{name: "http"}
	a := newAuto(t, 20*time.Millisecond, g, w)
	snapshotFrom(t, a)
	time.Sleep(40 * time.Millisecond)
	if got := snapshotFrom(t, a); got != "http" {
		t.Fatalf("served by %s, want the fallback while gRPC is still down", got)
	}
}

func TestAutoMovesOnWhenTheActiveTransportFailsInTheMiddleOfTheRun(t *testing.T) {
	g, w := &scripted{name: "grpc"}, &scripted{name: "http"}
	a := newAuto(t, time.Hour, g, w)
	snapshotFrom(t, a)
	g.set(down)
	if got := snapshotFrom(t, a); got != "http" {
		t.Fatalf("served by %s after gRPC broke, want http", got)
	}
}

func TestAutoNeedsAtLeastOneTransport(t *testing.T) {
	if _, err := fleetlink.NewAuto(nil, fleetlink.AutoOptions{}); err == nil {
		t.Fatal("an Auto without transports was accepted")
	}
}

func TestAutoSaysWhenItSwitchesTransport(t *testing.T) {
	g, w := &scripted{name: "grpc", err: down}, &scripted{name: "http"}
	var mu sync.Mutex
	var moves []string
	a, err := fleetlink.NewAuto([]fleetlink.Candidate{{Name: "grpc", Client: g}, {Name: "http", Client: w}}, fleetlink.AutoOptions{
		ProbeTimeout: time.Second, RetryPreferredEvery: 20 * time.Millisecond,
		OnSwitch: func(from, to string, _ error) {
			mu.Lock()
			moves = append(moves, from+">"+to)
			mu.Unlock()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	snapshotFrom(t, a)
	snapshotFrom(t, a) // no further move
	g.set(nil)
	time.Sleep(40 * time.Millisecond)
	snapshotFrom(t, a)
	mu.Lock()
	defer mu.Unlock()
	if got := strings.Join(moves, ","); got != "grpc>http,http>grpc" {
		t.Fatalf("moves = %q, want the fall back and the return, each once", got)
	}
}

func (s *scripted) GetUsageLimits(context.Context, *fleetv1.GetUsageLimitsRequest, ...grpc.CallOption) (*fleetv1.UsageLimits, error) {
	if err := s.answer(); err != nil {
		return nil, err
	}
	return &fleetv1.UsageLimits{}, nil
}

func (s *scripted) ReportUsage(context.Context, *fleetv1.ReportUsageRequest, ...grpc.CallOption) (*fleetv1.ReportUsageResponse, error) {
	if err := s.answer(); err != nil {
		return nil, err
	}
	return &fleetv1.ReportUsageResponse{}, nil
}
