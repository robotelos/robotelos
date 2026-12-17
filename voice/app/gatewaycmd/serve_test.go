// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gatewaycmd

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

// fakeServer behaves as http.Server does: ListenAndServe returns ErrServerClosed as soon as Shutdown begins, while Shutdown still waits.
type fakeServer struct {
	listenErr   error
	closing     chan struct{}
	shutdownFor time.Duration
	shutdownEnd atomic.Bool
	sessionsAt  atomic.Bool // whether the sessions were closed before Shutdown began
	closed      *atomic.Bool
}

func (s *fakeServer) ListenAndServe() error {
	if s.listenErr != nil {
		return s.listenErr
	}
	<-s.closing
	return http.ErrServerClosed
}

func (s *fakeServer) Shutdown(context.Context) error {
	s.sessionsAt.Store(s.closed.Load())
	close(s.closing)
	time.Sleep(s.shutdownFor)
	s.shutdownEnd.Store(true)
	return nil
}

// On a signal the sessions are closed first, then the server is shut down, and serve returns only after both finished.
func TestServeClosesTheSessionsThenShutsDownAndWaitsForIt(t *testing.T) {
	var closed atomic.Bool
	srv := &fakeServer{closing: make(chan struct{}), shutdownFor: 200 * time.Millisecond, closed: &closed}
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(50*time.Millisecond, cancel)
	err := serve(ctx, srv, func() { time.Sleep(50 * time.Millisecond); closed.Store(true) }, time.Second)
	if err != nil {
		t.Fatalf("serve: %v", err)
	}
	if !srv.sessionsAt.Load() {
		t.Error("the server was shut down before the sessions were closed")
	}
	if !srv.shutdownEnd.Load() {
		t.Error("serve returned before the shutdown finished")
	}
}

// A server that cannot listen returns its error at once; the sessions are not closed and nothing is waited for.
func TestServeReturnsAListenErrorAtOnce(t *testing.T) {
	var closed atomic.Bool
	srv := &fakeServer{listenErr: errors.New("address in use"), closing: make(chan struct{}), closed: &closed}
	done := make(chan error, 1)
	go func() { done <- serve(t.Context(), srv, func() { closed.Store(true) }, time.Second) }()
	select {
	case err := <-done:
		if err == nil || err.Error() != "address in use" {
			t.Errorf("serve: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("serve waited after a listen error")
	}
	if closed.Load() {
		t.Error("the sessions were closed although no signal came")
	}
}
