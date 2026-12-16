// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build unix

package main

import (
	"context"
	"net"
	"net/http"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"
)

// The real process: SIGTERM makes it report not ready and it goes on, and after the drain time it ends with status 0.
// The drain of the first case is longer than the test, so no look can come too late. Windows has no SIGTERM to send.
func TestSIGTERMDrains(t *testing.T) {
	cmd, until := startReal(t, "10m")
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	until(http.StatusServiceUnavailable)
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait() // killed
}

func TestSIGTERMEndsWithZeroAfterTheDrain(t *testing.T) {
	cmd, _ := startReal(t, "100ms")
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Errorf("the process ended with %v, want status 0", err)
	}
}

// startReal starts the process and waits until it is ready. until waits for a status of /readyz.
func startReal(t *testing.T, drain string) (cmd *exec.Cmd, until func(int)) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	t.Cleanup(cancel)
	udp, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	tcp, err := net.Listen("tcp4", "127.0.0.1:0") //nolint:noctx // only finds a free port
	if err != nil {
		t.Fatal(err)
	}
	health := tcp.Addr().String()
	cmd = exec.CommandContext(ctx, os.Args[0]) //nolint:gosec // the test binary itself
	cmd.Env = []string{
		"ROBOTELOS_TEST_RUN_MAIN=1", "GOCOVERDIR=" + t.TempDir(),
		"ROBOTELOS_IMS_AS_LISTEN=" + udp.LocalAddr().String(), "ROBOTELOS_IMS_AS_HOST=as", "ROBOTELOS_IMS_AS_PEERS=core=127.0.0.1:5060",
		"ROBOTELOS_IMS_AS_INSECURE_UDP=true", "ROBOTELOS_IMS_AS_HEALTH_LISTEN=" + health, "ROBOTELOS_IMS_AS_DRAIN=" + drain,
	}
	_, _ = udp.Close(), tcp.Close()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	until = func(want int) {
		t.Helper()
		for {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+health+"/readyz", http.NoBody)
			if err != nil {
				t.Fatal(err)
			}
			if res, err := http.DefaultClient.Do(req); err == nil {
				_ = res.Body.Close()
				if res.StatusCode == want {
					return
				}
			}
			if ctx.Err() != nil {
				t.Fatalf("/readyz never was %d", want)
			}
			time.Sleep(5 * time.Millisecond) // between two looks at a condition
		}
	}
	until(http.StatusOK)
	return cmd, until
}
