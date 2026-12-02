//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dataplane

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/transport/websocket"
	"github.com/robotelos/robotelos/runtime/internal/pgtest"
	"github.com/robotelos/robotelos/runtime/internal/testkit"
)

const migrationsDir = "../../../db/migrations" // two levels below runtime/, three below the root

const token = "dataplane-test-token"

func freeAddr(t *testing.T) string {
	t.Helper()
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	return l.Addr().String()
}

func gatewayEnv(t *testing.T, roles, httpAddr string) map[string]string {
	t.Helper()
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), migrationsDir)
	tokens := filepath.Join(t.TempDir(), "tokens.json")
	body := fmt.Sprintf(`{"tokens":{%q:{"id":"par_dp","account":"acct_dp","display":"DP"}}}`, token)
	if err := os.WriteFile(tokens, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return map[string]string{
		"ROBOTELOS_DATAPLANE_ROLES":             roles,
		"ROBOTELOS_GATEWAY_DATABASE_URL":        sd.App,
		"ROBOTELOS_GATEWAY_WORKER_DATABASE_URL": sd.Worker,
		"ROBOTELOS_GATEWAY_TOKENS_FILE":         tokens,
		"ROBOTELOS_GATEWAY_HTTP_ADDR":           httpAddr,
		"ROBOTELOS_GATEWAY_GRPC_ADDR":           "off",
		"ROBOTELOS_GATEWAY_MAX_CONNS":           "10",
		"ROBOTELOS_GATEWAY_AGENT":               "mock", // these tests are about the roles, not the models
	}
}

func status(t *testing.T, url string) int {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		return 0
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

func waitFor(t *testing.T, url string) {
	t.Helper()
	testkit.WaitFor(t, 20*time.Second, func() bool { return status(t, url) == http.StatusOK }, url, " did not answer 200 in time")
}

// start runs the data plane in the background and returns its result when stopped.
func start(t *testing.T, env map[string]string) (stop func() error) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	errc := make(chan error, 1)
	go func() {
		err := Run(ctx, func(k string) string { return env[k] }, quiet())
		if err != nil && ctx.Err() == nil {
			fmt.Fprintln(os.Stderr, "the data plane ended on its own:", err)
		}
		errc <- err
	}()
	return func() error {
		cancel()
		select {
		case err := <-errc:
			return err
		case <-time.After(40 * time.Second):
			return errors.New("the data plane did not stop")
		}
	}
}

// With the gateway role the data plane serves the conversation protocol, and it ends cleanly.
func TestDataPlaneServesTheConversationProtocolWithTheGatewayRole(t *testing.T) {
	addr := freeAddr(t)
	stop := start(t, gatewayEnv(t, "gateway", addr))
	waitFor(t, "http://"+addr+"/readyz")

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	conn, err := websocket.Dial(ctx, "ws://"+addr+"/v1/ws", token)
	if err != nil {
		t.Fatal(err)
	}
	c := client.New(conn)
	defer func() { _ = c.Close() }()
	if _, err := c.Initialize(ctx, protocol.InitializeRequest{ProtocolVersions: []string{"1"}}); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	if err := stop(); err != nil {
		t.Fatalf("a clean stop returned %v", err)
	}
	if status(t, "http://"+addr+"/readyz") != 0 {
		t.Fatal("the gateway still answers after the data plane stopped")
	}
}

// Both roles run in one process and are stopped together.
func TestDataPlaneRunsTheGatewayAndTheDispatchWorkerTogether(t *testing.T) {
	gw, eng := freeAddr(t), freeAddr(t)
	env := gatewayEnv(t, "gateway,dispatch", gw)
	env["ROBOTELOS_HTTP_ADDR"] = eng // dispatch has no database here and serves liveness
	stop := start(t, env)
	waitFor(t, "http://"+gw+"/readyz")
	waitFor(t, "http://"+eng+"/healthz")
	if err := stop(); err != nil {
		t.Fatalf("a clean stop returned %v", err)
	}
	if status(t, "http://"+gw+"/readyz") != 0 || status(t, "http://"+eng+"/healthz") != 0 {
		t.Fatal("a role still answers after the data plane stopped")
	}
}

// A dispatch configuration error prevents the gateway from starting.
func TestDataPlaneRejectsInvalidDispatchConfigurationBeforeStartingTheGateway(t *testing.T) {
	gw := freeAddr(t)
	env := gatewayEnv(t, "gateway,dispatch", gw)
	env["ROBOTELOS_DATABASE_URL"] = env["ROBOTELOS_GATEWAY_DATABASE_URL"]
	errc := make(chan error, 1)
	go func() { errc <- Run(t.Context(), func(k string) string { return env[k] }, quiet()) }()
	select {
	case err := <-errc:
		if err == nil || !strings.Contains(err.Error(), "dispatch") || !strings.Contains(err.Error(), "SUBSTRATE") {
			t.Fatalf("got %v, want the dispatch worker's failure", err)
		}
	case <-time.After(40 * time.Second):
		t.Fatal("the data plane kept running after a role failed")
	}
	if status(t, "http://"+gw+"/readyz") != 0 {
		t.Fatal("the gateway kept serving after the engine failed")
	}
}
