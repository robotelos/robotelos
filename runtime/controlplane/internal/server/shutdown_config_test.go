// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestShutdownBoundsDefaultToTheApprovedNumbers(t *testing.T) {
	b, err := loadShutdownBounds(env(nil), []string{RoleAccounts, RoleReconciler, RoleFleets})
	if err != nil {
		t.Fatal(err)
	}
	want := ShutdownBounds{
		AccountsHTTP: 10 * time.Second, NativeGRPC: 8 * time.Second, Close: 5 * time.Second,
		FleetsGRPC: 10 * time.Second, FleetsHTTP: 10 * time.Second, Telemetry: 5 * time.Second,
		GracePeriod: 45 * time.Second,
	}
	if b != want {
		t.Errorf("defaults = %+v, want %+v", b, want)
	}
}

func TestShutdownBoundsTakeTheEnvironment(t *testing.T) {
	b, err := loadShutdownBounds(env(map[string]string{
		ShutdownAccountsHTTPVar: "3s", ShutdownNativeGRPCVar: "2s", ShutdownCloseVar: "1500ms",
		ShutdownFleetsGRPCVar: "4s", ShutdownFleetsHTTPVar: "6s", ShutdownTelemetryVar: "7s",
		TerminationGracePeriodVar: "60",
	}), []string{RoleAccounts, RoleFleets})
	if err != nil {
		t.Fatal(err)
	}
	want := ShutdownBounds{
		AccountsHTTP: 3 * time.Second, NativeGRPC: 2 * time.Second, Close: 1500 * time.Millisecond,
		FleetsGRPC: 4 * time.Second, FleetsHTTP: 6 * time.Second, Telemetry: 7 * time.Second,
		GracePeriod: 60 * time.Second,
	}
	if b != want {
		t.Errorf("bounds = %+v, want %+v", b, want)
	}
}

func TestShutdownBoundsRefuseZeroNegativeTooSmallAndGarbage(t *testing.T) {
	bounds := []string{
		ShutdownAccountsHTTPVar, ShutdownNativeGRPCVar, ShutdownCloseVar,
		ShutdownFleetsGRPCVar, ShutdownFleetsHTTPVar, ShutdownTelemetryVar,
	}
	for _, name := range bounds {
		for _, value := range []string{"0s", "-1s", "50ms", "ten"} {
			_, err := loadShutdownBounds(env(map[string]string{name: value}), []string{RoleAccounts})
			if err == nil || !strings.Contains(err.Error(), name) {
				t.Errorf("%s=%s: got %v, want a refusal naming the variable", name, value, err)
			}
		}
	}
	for _, value := range []string{"0", "-45", "45s", "abc"} {
		_, err := loadShutdownBounds(env(map[string]string{TerminationGracePeriodVar: value}), []string{RoleAccounts})
		if err == nil || !strings.Contains(err.Error(), TerminationGracePeriodVar) {
			t.Errorf("%s=%s: got %v, want a refusal naming the variable", TerminationGracePeriodVar, value, err)
		}
	}
}

// The roles stop in parallel: the longest role, the telemetry flush and the fixed 10 s margin must fit the grace period.
func TestShutdownBoundsRefuseABudgetOverTheGracePeriod(t *testing.T) {
	// fleets 10+10+5 = 25, telemetry 5, margin 10: 40 fits 45 (the default) but not 39.
	if _, err := loadShutdownBounds(env(map[string]string{TerminationGracePeriodVar: "40"}), []string{RoleFleets}); err != nil {
		t.Errorf("a budget of exactly the grace period: %v", err)
	}
	_, err := loadShutdownBounds(env(map[string]string{TerminationGracePeriodVar: "39"}), []string{RoleFleets})
	if err == nil || !strings.Contains(err.Error(), TerminationGracePeriodVar) || !strings.Contains(err.Error(), "fleets") {
		t.Errorf("got %v, want a budget refusal naming the grace period and the longest role", err)
	}
	// Unset grace period means 45, and the check still runs.
	_, err = loadShutdownBounds(env(map[string]string{ShutdownAccountsHTTPVar: "30s"}), []string{RoleAccounts})
	if err == nil || !strings.Contains(err.Error(), "45s") {
		t.Errorf("got %v, want a budget refusal against the default 45s", err)
	}
	// A bound of a role that does not run does not count.
	if _, err := loadShutdownBounds(env(map[string]string{ShutdownAccountsHTTPVar: "30s"}), []string{RoleFleets}); err != nil {
		t.Errorf("an accounts bound without the accounts role: %v", err)
	}
}

// The executions role stops its gRPC server within a fixed 10 s and then closes: its budget counts both.
func TestShutdownBoundsCountTheExecutionsRoleStop(t *testing.T) {
	b, err := loadShutdownBounds(env(nil), []string{RoleExecutions})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := b.roleBound(RoleExecutions), executionsGRPCBound+b.Close; got != want || executionsGRPCBound != 10*time.Second {
		t.Fatalf("executions role bound = %s, want 10s plus the close bound (%s)", got, want)
	}
	// 10 + 5 + telemetry 5 + margin 10 = 30 fits 30 but not 29.
	if _, err := loadShutdownBounds(env(map[string]string{TerminationGracePeriodVar: "29"}), []string{RoleExecutions}); err == nil {
		t.Fatal("a grace period of 29s accepted the executions budget of 30s")
	}
}

func TestBuildLoadsTheShutdownBoundsAndRefusesABadOne(t *testing.T) {
	_, b, err := build(env(map[string]string{ShutdownTelemetryVar: "2s"}), quiet())
	if err != nil || b.Telemetry != 2*time.Second {
		t.Fatalf("build = %+v, %v; want the telemetry bound of the environment", b, err)
	}
	_, _, err = build(env(map[string]string{ShutdownCloseVar: "0s"}), quiet())
	if !isConfigError(err) || !strings.Contains(err.Error(), ShutdownCloseVar) {
		t.Fatalf("got %v, want a ConfigError naming %s", err, ShutdownCloseVar)
	}
}

// The configuration file must accept every bound, since the parse reads them all whichever roles run.
func TestBuildAcceptsTheShutdownBoundsFromTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "control.yaml")
	content := ShutdownTelemetryVar + ": 3s\n" + ShutdownAccountsHTTPVar + ": 9s\n" + ShutdownNativeGRPCVar + ": 7s\n" +
		ShutdownFleetsGRPCVar + ": 9s\n" + ShutdownFleetsHTTPVar + ": 9s\n" + ShutdownCloseVar + ": 4s\n" +
		TerminationGracePeriodVar + ": 50\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	_, b, err := build(env(map[string]string{"ROBOTELOS_CONTROLPLANE_CONFIG_FILE": path}), quiet())
	if err != nil || b.Telemetry != 3*time.Second || b.GracePeriod != 50*time.Second {
		t.Fatalf("build = %+v, %v; want the bounds of the file", b, err)
	}
}

func TestRunReturnsTheTelemetryBound(t *testing.T) {
	flush, err := Run(t.Context(), env(map[string]string{RolesVar: "web", ShutdownTelemetryVar: "2s"}), quiet())
	if !isConfigError(err) || flush != DefaultTelemetryFlush {
		t.Errorf("Run = %v, %v; want the default %v with a ConfigError", flush, err, DefaultTelemetryFlush)
	}
	flush, err = Run(t.Context(), env(map[string]string{ShutdownTelemetryVar: "0s"}), quiet())
	if !isConfigError(err) || flush != 5*time.Second {
		t.Errorf("Run = %v, %v; want 5s with a ConfigError", flush, err)
	}
}

// runErr drops the flush bound of Run for tests that only want its error.
func runErr(_ time.Duration, err error) error { return err }

// A normal stop returns the configured telemetry bound, for the flush that follows it.
func TestRunReturnsTheConfiguredTelemetryBoundOnANormalStop(t *testing.T) {
	addr := freeAddr(t)
	ctx, cancel := context.WithCancel(t.Context())
	type result struct {
		flush time.Duration
		err   error
	}
	done := make(chan result, 1)
	go func() {
		flush, err := Run(ctx, env(map[string]string{"ROBOTELOS_HTTP_ADDR": addr, ShutdownTelemetryVar: "3s"}), quiet())
		done <- result{flush, err}
	}()
	waitFor(t, "http://"+addr+"/healthz")
	cancel()
	select {
	case r := <-done:
		if r.err != nil || r.flush != 3*time.Second {
			t.Fatalf("Run = %v, %v; want the configured 3s and no error", r.flush, r.err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("Run did not stop")
	}
}
