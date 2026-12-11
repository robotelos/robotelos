// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package shutdown

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/types/known/emptypb"
)

// lockedBuffer is a log sink that goroutines left behind may still write to while the test reads it.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func TestStopGRPCReturnsAtOnceWhenTheServerDrains(t *testing.T) {
	logs := &lockedBuffer{}
	server := grpc.NewServer()
	if forced := StopGRPC(time.Second, slog.New(slog.NewTextHandler(logs, nil)), "native gRPC", server); forced {
		t.Fatal("an idle server was forced")
	}
	if logs.String() != "" {
		t.Errorf("a clean stop logged %q", logs.String())
	}
}

// A unary handler that ignores cancellation holds GracefulStop, and even Stop, past any bound. The helper still returns
// within the bound, names the forced step, and the client sees its call cut.
func TestStopGRPCReturnsWithinTheBoundWhileAHandlerIgnoresCancellation(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	server := grpc.NewServer(grpc.UnknownServiceHandler(func(any, grpc.ServerStream) error {
		close(entered)
		<-release // ignores the stream's context on purpose
		return nil
	}))
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan struct{})
	go func() { defer close(served); _ = server.Serve(listener) }()
	conn, err := grpc.NewClient(listener.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		close(release)
		_ = conn.Close()
		<-served
	})
	callErr := make(chan error, 1)
	go func() {
		callErr <- conn.Invoke(context.Background(), "/test.Stuck/Call", &emptypb.Empty{}, &emptypb.Empty{})
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the call never reached the handler")
	}

	logs := &lockedBuffer{}
	const bound = 300 * time.Millisecond
	start := time.Now()
	forced := StopGRPC(bound, slog.New(slog.NewTextHandler(logs, nil)), "native gRPC", server)
	if took := time.Since(start); took > bound+150*time.Millisecond {
		t.Fatalf("StopGRPC took %v, want at most the bound %v", took, bound)
	}
	if !forced {
		t.Fatal("StopGRPC reported a clean drain while a handler was stuck")
	}
	if got := logs.String(); !strings.Contains(got, "native gRPC") || !strings.Contains(got, "level=WARN") {
		t.Errorf("log %q, want a warning naming the forced step", got)
	}
	select {
	case err := <-callErr:
		if err == nil {
			t.Error("the cut call succeeded, want an error for the client")
		}
	case <-time.After(5 * time.Second):
		t.Error("the client's call was not cut by the forced stop")
	}
}

// hungServer never returns from either stop, like a Stop that waits for a connection in its handshake.
type hungServer struct{ release chan struct{} }

func (h hungServer) GracefulStop() { <-h.release }
func (h hungServer) Stop()         { <-h.release }

func TestStopGRPCDoesNotWaitForAStopThatHangs(t *testing.T) {
	h := hungServer{release: make(chan struct{})}
	t.Cleanup(func() { close(h.release) })
	const bound = 200 * time.Millisecond
	start := time.Now()
	if !StopGRPC(bound, nil, "fleets gRPC", h) {
		t.Fatal("a hung server was not reported as forced")
	}
	if took := time.Since(start); took > bound+100*time.Millisecond {
		t.Fatalf("StopGRPC took %v on a hung Stop, want at most %v", took, bound)
	}
}

// All closes of a role run at once: a slow first close neither delays a later one nor makes it log a timeout.
func TestCloseAllRunsTheClosesConcurrentlyAndNamesOnlyTheStuckOne(t *testing.T) {
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	logs := &lockedBuffer{}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	second := false
	start := time.Now()
	err := CloseAll(ctx, slog.New(slog.NewTextHandler(logs, nil)),
		Step{Name: "control database pool", Run: func() { <-release }},
		Step{Name: "fleet database pool", Run: func() { second = true }})
	if took := time.Since(start); took > time.Second {
		t.Fatalf("CloseAll took %v, want about the 100ms deadline", took)
	}
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "control database pool") || strings.Contains(err.Error(), "fleet database pool") {
		t.Fatalf("CloseAll = %v, want a deadline error naming only the stuck close", err)
	}
	if !second {
		t.Error("the second close did not run")
	}
	if got := logs.String(); strings.Contains(got, "fleet database pool") {
		t.Errorf("log %q names the close that ended in time", got)
	}
	if err := CloseAll(t.Context(), nil, Step{Name: "a", Run: func() {}}); err != nil {
		t.Errorf("CloseAll of quick closes = %v, want nil", err)
	}
}

// drainsOnStop is a server whose GracefulStop ends only when Stop is called, while Stop itself does not end, as a
// server whose forced stop cuts the draining calls but waits for a connection in its TLS handshake.
type drainsOnStop struct {
	stopCalled, release chan struct{}
	once                sync.Once
}

func (d *drainsOnStop) GracefulStop() { <-d.stopCalled }
func (d *drainsOnStop) Stop() {
	d.once.Do(func() { close(d.stopCalled) })
	<-d.release
}

// When the forced Stop makes GracefulStop end but does not end itself, the drain counts as the end: the helper returns
// before the bound runs out and logs that the stop ended.
func TestStopGRPCCountsTheDrainThatEndsAfterTheForcedStop(t *testing.T) {
	server := &drainsOnStop{stopCalled: make(chan struct{}), release: make(chan struct{})}
	t.Cleanup(func() { close(server.release) })
	logs := &lockedBuffer{}
	if forced := StopGRPC(2*time.Second, slog.New(slog.NewTextHandler(logs, nil)), "fleets gRPC", server); !forced {
		t.Fatal("a server that drained only after Stop was not reported as forced")
	}
	select {
	case <-server.stopCalled:
	default:
		t.Fatal("StopGRPC returned without calling Stop")
	}
	if got := logs.String(); !strings.Contains(got, "fleets gRPC") || !strings.Contains(got, "stopEnded=true") {
		t.Errorf("log %q, want the forced step named and stopEnded=true", got)
	}
}
