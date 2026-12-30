// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package asterisk

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/voice/participation"
)

var labPeer = netip.MustParseAddrPort("127.0.0.1:20000")

func notCreated(err error) bool {
	var outcome interface{ NotCreated() bool }
	return errors.As(err, &outcome) && outcome.NotCreated()
}

func TestCreateReportsNotCreatedOnlyForDefiniteRefusals(t *testing.T) {
	for status, definite := range map[int]bool{
		http.StatusBadRequest: true, http.StatusNotFound: true, http.StatusUnprocessableEntity: true,
		// 409 means a channel with our random ID exists: our own earlier create landed.
		http.StatusConflict: false, http.StatusUnauthorized: false, http.StatusInternalServerError: false,
		http.StatusBadGateway: false, http.StatusServiceUnavailable: false,
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
		}))
		c, err := New(server.URL+"/ari", "lab", "test-only", "lab")
		if err != nil {
			t.Fatal(err)
		}
		err = c.Create(t.Context(), "rbt-1", labPeer)
		server.Close()
		var code *StatusError
		if err == nil || notCreated(err) != definite || !errors.As(err, &code) || code.Code != status {
			t.Errorf("HTTP %d: notCreated=%t want %t, err=%v", status, notCreated(err), definite, err)
		}
	}
}

func TestCreateKeepsTimeoutsAndTransportErrorsUnknown(t *testing.T) {
	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	t.Cleanup(slow.Close)
	t.Cleanup(func() { close(release) })
	c, err := New(slow.URL+"/ari", "lab", "test-only", "lab")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if err := c.Create(ctx, "rbt-1", labPeer); err == nil || notCreated(err) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout: notCreated=%t err=%v", notCreated(err), err)
	}

	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	c, err = New(closed.URL+"/ari", "lab", "test-only", "lab")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Create(t.Context(), "rbt-1", labPeer); err == nil || notCreated(err) {
		t.Fatalf("transport error: notCreated=%t err=%v", notCreated(err), err)
	}
}

// fakeARI records requests and answers create with a fixed status. A channel
// exists after create only when the create landed.
type fakeARI struct {
	mu       sync.Mutex
	create   int
	channels map[string]bool
	requests []string
}

func (f *fakeARI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, r.Method+" "+r.URL.Path)
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/ari/channels/externalMedia":
		if f.create == http.StatusConflict {
			f.channels[r.URL.Query().Get("channelId")] = true
		}
		w.WriteHeader(f.create)
	case r.Method == http.MethodGet && f.channels[r.URL.Path[len("/ari/channels/"):]]:
		w.WriteHeader(http.StatusOK)
	case r.Method == http.MethodDelete:
		delete(f.channels, r.URL.Path[len("/ari/channels/"):])
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakeARI) seen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.requests...)
}

// labRecord is a record with short times, so that a removal does not take long. They are no proven values for Asterisk, and they
// are not the agreed ones for the lab, which are 5 s and 5 s.
func labRecord(t *testing.T) *participation.Memory {
	t.Helper()
	record, err := participation.NewMemory(participation.Timing{Command: 2 * time.Second, Settle: 100 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	return record
}

func announcedActivation(t *testing.T) (*participation.Session, participation.Request, *participation.Activation) {
	t.Helper()
	scope := participation.Scope{
		Call: "humans", Owner: participation.Subject{Tenant: "acct", Principal: "owner"},
		Other: participation.Subject{Tenant: "guests", Principal: "other"}, Agent: "mock", Audience: "shared",
	}
	s, err := participation.New(t.Context(), scope, labRecord(t), "lab", time.Minute, 4)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Consent(scope.Owner, true); err != nil {
		t.Fatal(err)
	}
	revision, err := s.Consent(scope.Other, true)
	if err != nil {
		t.Fatal(err)
	}
	req := participation.Request{ID: "activation", Scope: scope, Grant: "grant", ConsentRevision: revision}
	a, _, err := s.Reserve(scope.Owner, req)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.ConfirmAnnouncement(); err != nil {
		t.Fatal(err)
	}
	return s, req, a
}

func TestAllocationAfterDefiniteCreateFailureDeletesNothingAndFreesTheCall(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		status      int
		destination netip.AddrPort
		created     bool
	}{
		"HTTP 400":         {status: http.StatusBadRequest, destination: labPeer, created: true},
		"local validation": {status: http.StatusOK, destination: netip.MustParseAddrPort("224.0.0.1:20000")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel() // each one waits for the settle time
			ari := &fakeARI{create: tc.status, channels: map[string]bool{}}
			server := httptest.NewServer(ari)
			t.Cleanup(server.Close)
			c, err := New(server.URL+"/ari", "lab", "test-only", "lab")
			if err != nil {
				t.Fatal(err)
			}
			s, req, a := announcedActivation(t)
			err = a.AllocateResource(t.Context(), c, func(ctx context.Context, id string) error {
				return c.Create(ctx, id, tc.destination)
			})
			if err == nil || !notCreated(err) || errors.Is(err, participation.ErrCleanupUnconfirmed) {
				t.Fatalf("definite failure: %v", err)
			}
			// The record asks once, after the settle time, whether the channel is there.
			want := []string{"GET /ari/channels/" + a.ResourceID()}
			if tc.created {
				want = slices.Insert(want, 0, "POST /ari/channels/externalMedia")
			}
			if got := ari.seen(); !slices.Equal(got, want) {
				t.Fatalf("ARI requests %v, want %v", got, want)
			}
			if a.State() != participation.Ended {
				t.Fatalf("state %s", a.State())
			}
			next := req
			next.ID = "next"
			if _, fresh, err := s.Reserve(req.Scope.Owner, next); err != nil || !fresh {
				t.Fatalf("reserve after definite failure: fresh=%t err=%v", fresh, err)
			}
		})
	}
}

func TestAllocationAfterCreateConflictRemovesAndConfirmsTheResource(t *testing.T) {
	ari := &fakeARI{create: http.StatusConflict, channels: map[string]bool{"activation": true}}
	server := httptest.NewServer(ari)
	t.Cleanup(server.Close)
	c, err := New(server.URL+"/ari", "lab", "test-only", "lab")
	if err != nil {
		t.Fatal(err)
	}
	s, req, a := announcedActivation(t)
	err = a.AllocateResource(t.Context(), c, func(ctx context.Context, id string) error {
		return c.Create(ctx, id, labPeer)
	})
	var code *StatusError
	if !errors.As(err, &code) || code.Code != http.StatusConflict || notCreated(err) || errors.Is(err, participation.ErrCleanupUnconfirmed) {
		t.Fatalf("conflict: %v", err)
	}
	ari.mu.Lock()
	foreign, own := ari.channels["activation"], ari.channels[a.ResourceID()]
	ari.mu.Unlock()
	if !foreign || own || a.State() != participation.Ended {
		t.Fatalf("foreign present=%t own present=%t state=%s requests=%v", foreign, own, a.State(), ari.seen())
	}
	if !slices.Contains(ari.seen(), "DELETE /ari/channels/"+a.ResourceID()) {
		t.Fatalf("cleanup did not delete the resource it created: %v", ari.seen())
	}
	next := req
	next.ID = "next"
	if _, fresh, err := s.Reserve(req.Scope.Owner, next); err != nil || !fresh {
		t.Fatalf("reserve after confirmed cleanup: fresh=%t err=%v", fresh, err)
	}
}
