// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetagent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/internal/version"
)

// agentEnv sets what run needs to start without a coordinator, Kubernetes or a database.
func agentEnv(t *testing.T, diagAddr string) {
	t.Helper()
	dir := t.TempDir()
	credential := filepath.Join(dir, "credential")
	if err := os.WriteFile(credential, []byte("mfl_test"), 0o600); err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{
		"ROBOTELOS_FLEET_ADDR": "127.0.0.1:1", "ROBOTELOS_FLEET_INSECURE": "true", "ROBOTELOS_FLEET_CREDENTIAL_FILE": credential,
		"ROBOTELOS_FLEET_RELEASE_DIR": filepath.Join(dir, "releases"), "ROBOTELOS_FLEET_CACHE_DIR": filepath.Join(dir, "cache"),
		"ROBOTELOS_FLEET_PROJECT_POOLS": "false", "ROBOTELOS_FLEET_DIAG_ADDR": diagAddr,
		"ROBOTELOS_FLEET_URL": "", "ROBOTELOS_FLEET_TRANSPORT": "", "ROBOTELOS_FLEET_CA_FILE": "", "ROBOTELOS_FLEET_CERT_FILE": "",
		"ROBOTELOS_FLEET_KEY_FILE": "", "ROBOTELOS_FLEET_DATA_DATABASE_URL_FILE": "", "ROBOTELOS_FLEET_CONFIG_FILE": "",
	} {
		t.Setenv(k, v)
	}
}

// startAgent runs the agent. done receives what run returns; stop cancels the agent, waits for that and fails the
// test on an error other than the cancellation.
func startAgent(t *testing.T) (done <-chan error, stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	result := make(chan error, 1)
	go func() { result <- run(ctx, slog.New(slog.NewTextHandler(io.Discard, nil))) }()
	return result, func() {
		cancel()
		select {
		case err := <-result:
			if err != nil && !errors.Is(err, context.Canceled) {
				t.Errorf("run = %v, want nil or context.Canceled", err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("the agent did not stop")
		}
	}
}

func TestRunServesPprofOnlyWhileItRuns(t *testing.T) {
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	agentEnv(t, addr)
	_, stop := startAgent(t)
	client := &http.Client{Timeout: time.Second}
	status := 0
	for deadline := time.Now().Add(5 * time.Second); status == 0 && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+addr+"/debug/pprof/goroutine?debug=1", http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		if resp, err := client.Do(req); err == nil {
			status = resp.StatusCode
			_ = resp.Body.Close()
		}
	}
	stop()
	if status != http.StatusOK {
		t.Fatalf("pprof while the agent runs = %d, want 200", status)
	}
	if c, err := (&net.Dialer{Timeout: time.Second}).DialContext(t.Context(), "tcp", addr); err == nil {
		_ = c.Close()
		t.Error("the diagnostics listener is still open after the agent stopped")
	}
}

func TestRunStartsNoDiagnosticsListenerWithoutTheVariable(t *testing.T) {
	before := runtime.SetMutexProfileFraction(-1)
	agentEnv(t, "")
	done, stop := startAgent(t)
	time.Sleep(500 * time.Millisecond)
	// An agent that already returned would leave the fraction unchanged and prove nothing.
	select {
	case err := <-done:
		t.Fatalf("run returned before it was stopped: %v", err)
	default:
	}
	// diag.Start switches mutex sampling on, so an unchanged fraction means no listener was started.
	during := runtime.SetMutexProfileFraction(-1)
	stop()
	if during != before {
		t.Errorf("mutex sampling while the agent runs = %d, want %d", during, before)
	}
}

func TestLoadConfigRefusesADiagnosticsAddressThatIsNotLoopback(t *testing.T) {
	files := map[string]string{"/run/cred": "mfl_secret\n"}
	for _, addr := range []string{"0.0.0.0:6060", ":6060", "192.0.2.1:6060", "nonsense"} {
		m := valid()
		m["ROBOTELOS_FLEET_DIAG_ADDR"] = addr
		if _, err := loadConfig(env(m), reader(files)); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_FLEET_DIAG_ADDR") {
			t.Errorf("%q: err = %v, want it to name ROBOTELOS_FLEET_DIAG_ADDR", addr, err)
		}
	}
	m := valid()
	m["ROBOTELOS_FLEET_DIAG_ADDR"] = "127.0.0.1:6060"
	if _, err := loadConfig(env(m), reader(files)); err != nil {
		t.Errorf("a loopback address: %v", err)
	}
}

func TestRunLogsTheBuildAtStart(t *testing.T) {
	ov, oc := version.Version, version.Commit
	version.Version, version.Commit = "7.8.9", "0123456789abcdef"
	t.Cleanup(func() { version.Version, version.Commit = ov, oc })
	// Without configuration run fails in loadConfig, after it has logged its first line.
	for _, key := range []string{"ROBOTELOS_FLEET_ADDR", "ROBOTELOS_FLEET_URL", "ROBOTELOS_FLEET_CACHE_DIR", "ROBOTELOS_FLEET_CREDENTIAL_FILE", "ROBOTELOS_FLEET_CONFIG_FILE"} {
		t.Setenv(key, "")
	}
	var buf bytes.Buffer
	if err := run(t.Context(), slog.New(slog.NewJSONHandler(&buf, nil))); err == nil {
		t.Fatal("run() succeeded without configuration")
	}
	first, _, _ := strings.Cut(buf.String(), "\n")
	var rec map[string]any
	if err := json.Unmarshal([]byte(first), &rec); err != nil {
		t.Fatalf("the first log line %q is not JSON: %v", first, err)
	}
	if rec["version"] != "7.8.9" || rec["commit"] != "0123456789abcdef" {
		t.Fatalf("the first log line %v lacks the version and the commit", rec)
	}
}
