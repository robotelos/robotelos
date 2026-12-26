// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
)

// syncBuffer is a log sink that goroutines left behind may still write to while the test reads it.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func capture() (*slog.Logger, *syncBuffer) {
	buf := &syncBuffer{}
	return slog.New(slog.NewTextHandler(buf, nil)), buf
}

// recorder notes the order of the stop steps.
type recorder struct {
	mu    sync.Mutex
	steps []string
}

func (r *recorder) note(s string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.steps = append(r.steps, s)
}

func (r *recorder) String() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return strings.Join(r.steps, ",")
}

// fakeGRPC records its stop; hang makes it never drain.
type fakeGRPC struct {
	rec     *recorder
	hang    chan struct{}
	stopped bool
}

func (f *fakeGRPC) GracefulStop() {
	f.rec.note("grpc")
	if f.hang != nil {
		<-f.hang
	}
}
func (f *fakeGRPC) Stop() { f.stopped = true }

// fakeHTTP records its shutdown.
type fakeHTTP struct{ rec *recorder }

func (f fakeHTTP) Shutdown(context.Context) error { f.rec.note("http"); return nil }
func (f fakeHTTP) Close() error                   { return nil }

func TestRoleStopRunsBeforeThenHTTPThenGRPCThenTheCloses(t *testing.T) {
	rec := &recorder{}
	logger, logs := capture()
	stop := newRoleStop(logger, time.Second)
	stop.closeStep("pool", func() { rec.note("close") })
	stop.grpc("native gRPC", &fakeGRPC{rec: rec}, time.Second)
	stop.httpServer("accounts HTTP", fakeHTTP{rec}, time.Second)
	stop.before("gateway", func() { rec.note("before") })
	if err := stop.run(); err != nil {
		t.Fatalf("a clean stop = %v, want nil", err)
	}
	if got := rec.String(); got != "before,http,grpc,close" {
		t.Fatalf("stop order %q, want before,http,grpc,close", got)
	}
	if logs.String() != "" {
		t.Errorf("a clean stop logged %q", logs.String())
	}
}

// dialRefused is nil only when a TCP dial to addr is refused, that is, when nobody listens there. It does not ask
// whether addr can be bound again: any socket, such as an outgoing connection of another test or process that got the
// freed port as its source port, can hold it without anybody serving it. One dial and no retries: the role closes its
// listeners before it returns. The timeout is long because Windows repeats a refused SYN for about two seconds.
func dialRefused(ctx context.Context, addr string) error {
	conn, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", addr)
	if err == nil {
		_ = conn.Close()
		return fmt.Errorf("something accepts on %s", addr)
	}
	if !isRefused(err) {
		return fmt.Errorf("dial %s was not refused: %w", addr, err)
	}
	return nil
}

// nobodyAccepts fails the test unless nobody accepts connections on address now.
func nobodyAccepts(t *testing.T, address, what string) {
	t.Helper()
	if err := dialRefused(t.Context(), address); err != nil {
		t.Fatalf("the %s address may still be served: %v", what, err)
	}
}

// listenLocal listens on a free loopback port until the test ends.
func listenLocal(t *testing.T) net.Listener {
	t.Helper()
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l
}

// closedAddress is a loopback address that was just listened on and is closed again.
func closedAddress(t *testing.T) string {
	t.Helper()
	l := listenLocal(t)
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	return l.Addr().String()
}

func TestDialRefusedIsNilForAClosedAddress(t *testing.T) {
	if err := dialRefused(t.Context(), closedAddress(t)); err != nil {
		t.Fatalf("dialRefused of a closed address = %v, want nil", err)
	}
}

func TestDialRefusedReportsAListenerThatAccepts(t *testing.T) {
	l := listenLocal(t)
	accepted := make(chan struct{})
	go func() {
		defer close(accepted)
		if conn, err := l.Accept(); err == nil {
			_ = conn.Close()
		}
	}()
	err := dialRefused(t.Context(), l.Addr().String())
	_ = l.Close() // ends Accept if the dial never arrived
	<-accepted
	if err == nil || !strings.Contains(err.Error(), "something accepts on "+l.Addr().String()) {
		t.Fatalf("dialRefused of a served address = %v, want it reported", err)
	}
}

// A listener that is left open is the leak the check is for, even when nothing calls Accept: the kernel completes the
// handshake.
func TestDialRefusedReportsAnOpenListenerThatNeverAccepts(t *testing.T) {
	l := listenLocal(t)
	err := dialRefused(t.Context(), l.Addr().String())
	if err == nil || !strings.Contains(err.Error(), "something accepts on "+l.Addr().String()) {
		t.Fatalf("dialRefused of an open listener = %v, want it reported", err)
	}
}

// A dial that fails for another reason than a refusal proves nothing and is an error.
func TestDialRefusedReportsADialThatWasNotRefused(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := dialRefused(ctx, closedAddress(t))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("dialRefused with a canceled context = %v, want the cause", err)
	}
}

// An outgoing connection that has a freed port as its source port holds the port without serving it: binding it again
// may fail although the role let go, and the dial is still refused.
func TestDialRefusedIgnoresASocketThatOnlyHoldsThePort(t *testing.T) {
	address := closedAddress(t)
	source, err := net.ResolveTCPAddr("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	elsewhere := listenLocal(t)
	conn, err := (&net.Dialer{LocalAddr: source}).DialContext(t.Context(), "tcp", elsewhere.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	if again, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", address); err == nil {
		_ = again.Close()
		t.Log("this platform allows to listen on the source port of a connection; a re-listen is not broken by it here")
	} else {
		t.Logf("a re-listen on the held port fails: %v", err)
	}
	if err := dialRefused(t.Context(), address); err != nil {
		t.Fatalf("dialRefused of a port that only a connection holds = %v, want nil", err)
	}
}

// A start can fail before the gRPC server takes its listener; GracefulStop then finds no listener to close, and Serve
// would close it only later, after the role returned. The stop sequence closes it itself: nobody accepts on the address
// when it returns.
func TestRoleStopFreesAGRPCListenerThatWasNeverServed(t *testing.T) {
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	logger, logs := capture()
	stop := newRoleStop(logger, time.Second)
	stop.listener("fleets gRPC listener", listener)
	stop.grpc("fleets gRPC", grpc.NewServer(), time.Second)
	if err := stop.run(); err != nil {
		t.Fatalf("stop = %v, want nil", err)
	}
	nobodyAccepts(t, listener.Addr().String(), "gRPC")
	if logs.String() != "" {
		t.Errorf("a clean stop logged %q", logs.String())
	}
}

// The same for an HTTP listener: http.Server.Serve closes a listener it gets after Shutdown only when it runs.
func TestRoleStopFreesAnHTTPListenerThatWasNeverServed(t *testing.T) {
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	logger, logs := capture()
	stop := newRoleStop(logger, time.Second)
	stop.listener("fleets HTTP listener", listener)
	stop.httpServer("fleets HTTP", &http.Server{ReadHeaderTimeout: time.Second}, time.Second)
	if err := stop.run(); err != nil {
		t.Fatalf("stop = %v, want nil", err)
	}
	nobodyAccepts(t, listener.Addr().String(), "HTTP")
	if logs.String() != "" {
		t.Errorf("a clean stop logged %q", logs.String())
	}
}

// A listener the server already closed is closed again without an error or a log line. Serve has returned before the
// sequence runs, so the server closed the listener and the sequence only closes it again.
func TestRoleStopIgnoresAListenerTheServerClosed(t *testing.T) {
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := grpc.NewServer()
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
	server.Stop()
	if err := <-served; err != nil && !errors.Is(err, grpc.ErrServerStopped) {
		t.Fatalf("Serve = %v, want a clean stop", err)
	}
	logger, logs := capture()
	stop := newRoleStop(logger, time.Second)
	stop.listener("gRPC listener", listener)
	stop.grpc("gRPC", server, time.Second)
	if err := stop.run(); err != nil {
		t.Fatalf("stop = %v, want nil", err)
	}
	if logs.String() != "" {
		t.Errorf("a clean stop logged %q", logs.String())
	}
	nobodyAccepts(t, listener.Addr().String(), "gRPC")
}

// failingListener is a listener whose Close fails with an error other than net.ErrClosed.
type failingListener struct{ net.Listener }

func (failingListener) Close() error { return errors.New("close tcp 127.0.0.1:1: device busy") }

// A listener that does not close is logged by name with its error and does not fail the role; the other closes still
// run.
func TestRoleStopLogsAListenerThatDidNotCloseWithoutFailing(t *testing.T) {
	rec := &recorder{}
	logger, logs := capture()
	stop := newRoleStop(logger, time.Second)
	stop.listener("fleets gRPC listener", failingListener{})
	stop.closeStep("control database pool", func() { rec.note("pool") })
	if err := stop.run(); err != nil {
		t.Fatalf("stop = %v, want nil: a listener close error does not fail the role", err)
	}
	got := logs.String()
	if !strings.Contains(got, "a listener did not close") || !strings.Contains(got, "fleets gRPC listener") || !strings.Contains(got, "device busy") {
		t.Errorf("log %q, want the warning naming the listener and its error", got)
	}
	if rec.String() != "pool" {
		t.Errorf("the other closes ran %q, want pool", rec.String())
	}
}

// Without an HTTP server the steps before the servers run first, under the close bound; one that outlives it is
// abandoned, named, and fails the role.
func TestRoleStopRunsTheBeforeStepsWithoutAnHTTPServerUnderTheCloseBound(t *testing.T) {
	rec := &recorder{}
	logger, logs := capture()
	stop := newRoleStop(logger, time.Second)
	stop.closeStep("pool", func() { rec.note("close") })
	stop.grpc("native gRPC", &fakeGRPC{rec: rec}, time.Second)
	stop.before("gateway", func() { rec.note("before") })
	if err := stop.run(); err != nil {
		t.Fatalf("a clean stop = %v, want nil", err)
	}
	if got := rec.String(); got != "before,grpc,close" {
		t.Fatalf("stop order %q, want before,grpc,close", got)
	}
	if logs.String() != "" {
		t.Errorf("a clean stop logged %q", logs.String())
	}

	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	logger, logs = capture()
	stop = newRoleStop(logger, 100*time.Millisecond)
	stop.before("gateway", func() { <-release })
	err := stop.run()
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "gateway") {
		t.Fatalf("stop = %v, want the before step that outlived the close bound named", err)
	}
	if !strings.Contains(logs.String(), "gateway") {
		t.Errorf("log %q, want the abandoned step named", logs.String())
	}
}

// A forced gRPC stop is logged by name and is no error: a watch stream lives as long as its agent.
func TestRoleStopReturnsNilForAForcedGRPCStop(t *testing.T) {
	logger, logs := capture()
	f := &fakeGRPC{rec: &recorder{}, hang: make(chan struct{})}
	t.Cleanup(func() { close(f.hang) })
	stop := newRoleStop(logger, time.Second)
	stop.grpc("fleets gRPC", f, 200*time.Millisecond)
	if err := stop.run(); err != nil {
		t.Fatalf("a forced gRPC stop = %v, want nil", err)
	}
	if !strings.Contains(logs.String(), "fleets gRPC") {
		t.Errorf("log %q, want the forced step named", logs.String())
	}
}

// An HTTP Shutdown that runs out of time is logged, the connections are cut, and the role fails.
func TestRoleStopCutsAndFailsWhenTheHTTPShutdownExpires(t *testing.T) {
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.NotFoundHandler(), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(listener) }()
	conn := openHalfRequest(t, listener.Addr().String())

	logger, logs := capture()
	stop := newRoleStop(logger, time.Second)
	stop.httpServer("accounts HTTP", srv, 200*time.Millisecond)
	start := time.Now()
	err = stop.run()
	if took := time.Since(start); took > time.Second {
		t.Fatalf("stop took %v, want about the 200ms bound", took)
	}
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "accounts HTTP") {
		t.Fatalf("stop = %v, want a deadline error naming the HTTP step", err)
	}
	if !strings.Contains(logs.String(), "accounts HTTP") {
		t.Errorf("log %q, want the timed-out step named", logs.String())
	}
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := conn.Read(make([]byte, 1)); !errors.Is(err, io.EOF) && !isReset(err) {
		t.Errorf("read on the open connection = %v, want it cut by Close", err)
	}
}

func TestRoleStopFailsWhenACloseIsAbandoned(t *testing.T) {
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	logger, logs := capture()
	stop := newRoleStop(logger, 100*time.Millisecond)
	stop.closeStep("control database pool", func() { <-release })
	stop.closeStep("fleet database pool", func() {})
	err := stop.run()
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "control database pool") {
		t.Fatalf("stop = %v, want the abandoned close named", err)
	}
	if strings.Contains(logs.String(), "fleet database pool") {
		t.Errorf("log %q names a close that ended in time", logs.String())
	}
}

// openHalfRequest opens a connection that sent part of a request, so the server counts it active and Shutdown waits.
func openHalfRequest(t *testing.T, addr string) net.Conn {
	t.Helper()
	conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if _, err := conn.Write([]byte("GET /healthz HTTP/1.1\r\n")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond) // let the server read the first bytes and mark the connection active
	return conn
}

func isReset(err error) bool {
	var op *net.OpError
	return errors.As(err, &op) && !op.Timeout()
}

// slowHTTP holds its Shutdown until the deadline, as a server with a request that does not end.
type slowHTTP struct{}

func (slowHTTP) Shutdown(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }
func (slowHTTP) Close() error                       { return nil }

// The step before the HTTP servers and the first HTTP Shutdown share one deadline, so the role stops within the bound
// that roleBound counts for that server, not within two of them.
func TestRoleStopGivesTheBeforeStepAndTheFirstHTTPShutdownOneDeadline(t *testing.T) {
	logger, _ := capture()
	stop := newRoleStop(logger, time.Second)
	stop.before("fleet HTTP gateway", func() { time.Sleep(3 * time.Second) })
	stop.httpServer("fleets HTTP", slowHTTP{}, 600*time.Millisecond)
	start := time.Now()
	err := stop.run()
	if took := time.Since(start); took > 600*time.Millisecond+1500*time.Millisecond {
		t.Fatalf("stop took %v, want the before step and the Shutdown within the one 600ms bound", took)
	}
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "fleets HTTP") {
		t.Fatalf("stop = %v, want the expired HTTP shutdown named", err)
	}
}

// Readiness is 200 while the role runs and 503 as soon as its context ends; the HTTP Shutdown comes after.
func TestReadinessAnswersNotReadyOnceTheRoleContextEnds(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	handler := readiness(ctx)
	answer := func() int {
		rec := httptest.NewRecorder()
		handler(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/readyz", http.NoBody))
		return rec.Code
	}
	if got := answer(); got != http.StatusOK {
		t.Fatalf("readiness while running = %d, want 200", got)
	}
	cancel()
	if got := answer(); got != http.StatusServiceUnavailable {
		t.Fatalf("readiness after the context ended = %d, want 503", got)
	}
}

// The drain pause waits its delay; 0 does not wait, and a server that ends during the pause ends it with its result.
func TestDrainPauseWaitsTheDelayUnlessTheServerEnds(t *testing.T) {
	start := time.Now()
	if err := drainPause(0, make(chan error)); err != nil || time.Since(start) > 100*time.Millisecond {
		t.Fatalf("delay 0 = %v after %v, want nil at once", err, time.Since(start))
	}
	start = time.Now()
	if err := drainPause(300*time.Millisecond, make(chan error)); err != nil || time.Since(start) < 300*time.Millisecond {
		t.Fatalf("delay 300ms = %v after %v, want nil after the delay", err, time.Since(start))
	}
	served := make(chan error, 1)
	served <- errors.New("accept failed")
	start = time.Now()
	err := drainPause(time.Minute, served)
	if err == nil || !strings.Contains(err.Error(), "serve accounts role: accept failed") || time.Since(start) > time.Second {
		t.Fatalf("a serve error during the pause = %v after %v, want it at once", err, time.Since(start))
	}
	served <- http.ErrServerClosed
	if err := drainPause(time.Minute, served); err != nil {
		t.Fatalf("a closed server during the pause = %v, want nil", err)
	}
}
