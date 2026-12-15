// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetagent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"path/filepath"
	"testing"
)

// occupiedLoopback holds a loopback port for the test, so a listener the agent opened there would fail.
func occupiedLoopback(t *testing.T) string {
	t.Helper()
	var lc net.ListenConfig
	l, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l.Addr().String()
}

// A configuration error, here a credential file that cannot be read inside loadConfig, exits 2. The diagnostics
// address is occupied: had the agent opened its listener before the configuration was checked, it would have
// failed there with 1.
func TestAConfigurationErrorExitsTwoBeforeAnyListenerOpens(t *testing.T) {
	agentEnv(t, occupiedLoopback(t))
	t.Setenv("ROBOTELOS_FLEET_CREDENTIAL_FILE", filepath.Join(t.TempDir(), "missing"))
	if code := Execute(); code != 2 {
		t.Fatalf("Execute() = %d, want 2 for a configuration error", code)
	}
}

// A failure after the configuration was accepted, here the occupied diagnostics address, still exits 1.
func TestAFailureAfterTheConfigurationExitsOne(t *testing.T) {
	agentEnv(t, occupiedLoopback(t))
	if code := Execute(); code != 1 {
		t.Fatalf("Execute() = %d, want 1 for a failure while starting the work", code)
	}
}

func TestExitStatusSeparatesConfigurationFromRunErrors(t *testing.T) {
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	cfgErr := &configError{errors.New("missing required configuration: ROBOTELOS_FLEET_CACHE_DIR")}
	for _, c := range []struct {
		name    string
		ctx     context.Context
		err     error
		want    int
		logged  bool
		message string
	}{
		{"success", t.Context(), nil, 0, false, ""},
		{"configuration error", t.Context(), cfgErr, 2, true, "missing required configuration"},
		{"configuration error after a signal", cancelled, cfgErr, 2, true, "missing required configuration"},
		{"run error", t.Context(), errors.New("start diagnostics: in use"), 1, true, "start diagnostics"},
		{"run error after a signal", cancelled, errors.New("context canceled"), 0, false, ""},
	} {
		var buf bytes.Buffer
		got := exitStatus(c.ctx, slog.New(slog.NewJSONHandler(&buf, nil)), c.err)
		if got != c.want {
			t.Errorf("%s: exitStatus = %d, want %d", c.name, got, c.want)
		}
		if !c.logged {
			if buf.Len() != 0 {
				t.Errorf("%s: logged %q, want nothing", c.name, buf.String())
			}
			continue
		}
		var rec map[string]any
		if err := json.Unmarshal(buf.Bytes(), &rec); err != nil {
			t.Fatalf("%s: log %q is not one JSON line: %v", c.name, buf.String(), err)
		}
		if rec["msg"] != "fleet-agent stopped" || rec["level"] != "ERROR" || !bytes.Contains([]byte(rec["error"].(string)), []byte(c.message)) {
			t.Errorf("%s: log line %v, want the ERROR line \"fleet-agent stopped\" with the error", c.name, rec)
		}
	}
}

// An unrecognised boolean is a configuration error (ADR 0047, decision 1): the agent exits 2 before any listener opens.
func TestAnUnrecognisedBooleanExitsTwo(t *testing.T) {
	for _, name := range []string{"ROBOTELOS_FLEET_INSECURE", "ROBOTELOS_FLEET_PROJECT_POOLS"} {
		t.Run(name, func(t *testing.T) {
			agentEnv(t, occupiedLoopback(t))
			t.Setenv(name, "yes")
			if code := Execute(); code != 2 {
				t.Fatalf("%s=yes: Execute() = %d, want 2", name, code)
			}
		})
	}
}
