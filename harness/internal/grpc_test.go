// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"

	"github.com/robotelos/robotelos/api/robotelos/execution"
	harnessv1 "github.com/robotelos/robotelos/api/robotelos/harness/v1"
)

// newBufconnClient serves a Runtime over an in-memory gRPC listener and
// returns a Client connected to it, so the tests exercise the real wire format.
func newBufconnClient(t *testing.T, runtime *Runtime) *Client {
	t.Helper()
	listener := bufconn.Listen(1 << 20)
	server := grpc.NewServer()
	harnessv1.RegisterHarnessServer(server, NewGRPCServer(runtime))
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)

	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return NewClient(conn)
}

func TestGRPCRoundTripStartAndInspect(t *testing.T) {
	client := newBufconnClient(t, NewRuntime(map[string]Operation{"lookup": func(input map[string]any) (map[string]any, error) {
		return map[string]any{"value": input["query"]}, nil
	}}))
	ctx := context.Background()

	receipt, err := client.Start(ctx, assignment("attempt-1", 1, "dispatch-1"))
	if err != nil {
		t.Fatal(err)
	}
	if receipt.State != execution.StateSucceeded || receipt.Result["value"] != "Rome" {
		t.Fatalf("receipt = %+v", receipt)
	}

	status, err := client.Inspect(ctx, "run-1")
	if err != nil {
		t.Fatal(err)
	}
	if status.Receipt == nil || status.Receipt.DispatchID != "dispatch-1" || status.State != execution.StateSucceeded {
		t.Fatalf("status = %+v", status)
	}
}

func TestGRPCErrorsMapToSentinels(t *testing.T) {
	client := newBufconnClient(t, NewRuntime(map[string]Operation{"lookup": func(map[string]any) (map[string]any, error) { return nil, nil }}))
	ctx := context.Background()
	if _, err := client.Start(ctx, assignment("attempt-2", 2, "dispatch-1")); err != nil {
		t.Fatal(err)
	}

	if _, err := client.Start(ctx, assignment("attempt-3", 2, "dispatch-1")); !errors.Is(err, execution.ErrConflict) {
		t.Fatalf("conflict err = %v", err)
	}
	if _, err := client.Start(ctx, assignment("attempt-1", 1, "dispatch-old")); !errors.Is(err, execution.ErrStaleAttempt) {
		t.Fatalf("stale err = %v", err)
	}
	if _, err := client.Inspect(ctx, "missing"); !errors.Is(err, execution.ErrNotFound) {
		t.Fatalf("not found err = %v", err)
	}
	bad := assignment("attempt-1", 1, "dispatch-2")
	bad.ProtocolVersion = "v9"
	if _, err := client.Start(ctx, bad); !errors.Is(err, execution.ErrInvalidRequest) {
		t.Fatalf("invalid err = %v", err)
	}
}

func TestProbesServeHealthAndReadiness(t *testing.T) {
	for _, path := range []string{"/healthz", "/readyz"} {
		recorder := httptest.NewRecorder()
		ProbeHandler().ServeHTTP(recorder, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody))
		if recorder.Code != http.StatusOK {
			t.Fatalf("%s status = %d, want 200", path, recorder.Code)
		}
	}
}
