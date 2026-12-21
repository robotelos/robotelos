//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"bufio"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"

	fleetv1 "github.com/robotelos/robotelos/api/robotelos/fleet/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// startLogged runs the control plane with a logger the test reads, and returns the stop that cancels it and how long
// the stop took.
func startLogged(t *testing.T, env map[string]string, logger *slog.Logger) (stop func() (time.Duration, error)) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	errc := make(chan error, 1)
	go func() { errc <- runErr(Run(ctx, func(k string) string { return env[k] }, logger)) }()
	return func() (time.Duration, error) {
		start := time.Now()
		cancel()
		select {
		case err := <-errc:
			return time.Since(start), err
		case <-time.After(40 * time.Second):
			return time.Since(start), context.DeadlineExceeded
		}
	}
}

func fleetsEnv(t *testing.T) (map[string]string, platformtest.Fleet) {
	t.Helper()
	e := platformtest.New(t)
	fleet := e.NewFleet("nonprod")
	return map[string]string{
		RolesVar:                         RoleFleets,
		"ROBOTELOS_CONTROL_DATABASE_URL": e.Schema.Control,
		"ROBOTELOS_FLEET_DATABASE_URL":   e.Schema.Fleet,
		"ROBOTELOS_FLEET_GRPC_ADDR":      freeAddr(t),
		ShutdownFleetsGRPCVar:            "500ms",
		ShutdownFleetsHTTPVar:            "500ms",
	}, fleet
}

// A rollout stops the fleets role while a fleet agent watches: the open stream is cut at the configured bound, the
// forced stop is logged by name, and the role exits cleanly.
func TestFleetsRoleExitsCleanAtItsBoundWithAnOpenWatchStream(t *testing.T) {
	env, fleet := fleetsEnv(t)
	logger, logs := capture()
	stop := startLogged(t, env, logger)
	dialUp(t, env["ROBOTELOS_FLEET_GRPC_ADDR"])
	conn, err := grpc.NewClient(env["ROBOTELOS_FLEET_GRPC_ADDR"], grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	ctx := metadata.AppendToOutgoingContext(t.Context(), "authorization", "Bearer "+fleet.Token)
	stream, err := fleetv1.NewFleetWatchClient(conn).Watch(ctx, &fleetv1.WatchRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := stream.Recv(); err != nil {
		t.Fatalf("the opening watch event: %v", err)
	}
	took, err := stop()
	if err != nil {
		t.Fatalf("a rollout with an open watch stream exited with %v, want a clean exit", err)
	}
	if took > 500*time.Millisecond+3*time.Second {
		t.Fatalf("the stop took %v, want about the configured 500ms gRPC bound", took)
	}
	if !strings.Contains(logs.String(), "fleets gRPC") {
		t.Errorf("log %q, want the forced gRPC stop named", logs.String())
	}
}

// The HTTP endpoint carries Watch too, through a loopback gRPC server; the role closes that first, so an open HTTP watch
// does not make the HTTP Shutdown run out of time.
func TestFleetsRoleExitsCleanWithAnOpenHTTPWatch(t *testing.T) {
	env, fleet := fleetsEnv(t)
	env["ROBOTELOS_FLEET_HTTP_ADDR"] = freeAddr(t)
	logger, logs := capture()
	stop := startLogged(t, env, logger)
	dialUp(t, env["ROBOTELOS_FLEET_HTTP_ADDR"])
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+env["ROBOTELOS_FLEET_HTTP_ADDR"]+"/v1/fleet/watch", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+fleet.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("HTTP watch answered %d", resp.StatusCode)
	}
	if _, err := bufio.NewReader(resp.Body).ReadString('\n'); err != nil {
		t.Fatalf("the opening watch line: %v", err)
	}
	took, err := stop()
	if err != nil {
		t.Fatalf("a stop with an open HTTP watch exited with %v (log %q), want a clean exit", err, logs.String())
	}
	if took > time.Second+3*time.Second {
		t.Fatalf("the stop took %v, want within the configured bounds", took)
	}
}

// A start that fails after the gRPC server serves still stops it: the address is free again when Run returns.
func TestFleetsRoleStopsWhatItStartedWhenALaterStepFails(t *testing.T) {
	env, _ := fleetsEnv(t)
	taken, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = taken.Close() }()
	env["ROBOTELOS_FLEET_HTTP_ADDR"] = taken.Addr().String()
	if err := runOnce(t, env); err == nil || !strings.Contains(err.Error(), "fleet HTTP endpoint") {
		t.Fatalf("got %v, want the HTTP listen failure", err)
	}
	again, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", env["ROBOTELOS_FLEET_GRPC_ADDR"])
	if err != nil {
		t.Fatalf("the gRPC address is still held after the failed start: %v", err)
	}
	_ = again.Close()
}

// An accounts HTTP Shutdown that runs out of its configured bound is logged by name, cut, and fails the role.
func TestAccountsRoleFailsWhenItsHTTPShutdownRunsOutOfTime(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	addr := freeAddr(t)
	env := webEnv(t, "accounts", addr, sd.App)
	env[ShutdownAccountsHTTPVar] = "300ms"
	logger, logs := capture()
	stop := startLogged(t, env, logger)
	waitFor(t, "http://"+addr+"/healthz")
	openHalfRequest(t, addr)
	took, err := stop()
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "accounts HTTP") {
		t.Fatalf("got %v, want the expired HTTP shutdown named", err)
	}
	if took > 300*time.Millisecond+3*time.Second {
		t.Fatalf("the stop took %v, want about the configured 300ms", took)
	}
	if !strings.Contains(logs.String(), "accounts HTTP") {
		t.Errorf("log %q, want the timed-out step named", logs.String())
	}
}
