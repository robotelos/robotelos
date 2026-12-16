// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build devtools

package devstack

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/capabilities/sandbox"
	"github.com/robotelos/robotelos/runtime/internal/platform/netaddr"
)

// requireSandboxBuild accepts every agent: this build carries the sandbox.
func requireSandboxBuild() error { return nil }

// startSandbox serves the sandbox provider on a loopback address and returns its URL and the function that stops it. "off" starts none.
// The sandbox confirms every booking it is asked for, so it is never offered to the network.
func startSandbox(addr string) (url string, stop func(), err error) {
	if addr == "off" {
		return "", func() {}, nil
	}
	// A measurement can make the sandbox refuse a booking by what it books (docs/architecture/design-long-plans.md, M2); unset, it
	// refuses none. Only this build reads the setting.
	rules, err := sandbox.ParseRefusals(lookupEnv("ROBOTELOS_SANDBOX_REFUSE"))
	if err != nil {
		return "", nil, fmt.Errorf("ROBOTELOS_SANDBOX_REFUSE: %w", err)
	}
	loop, err := netaddr.IsLoopback(addr)
	if err != nil {
		return "", nil, fmt.Errorf("the sandbox address %q: %w", addr, err)
	}
	if !loop {
		return "", nil, fmt.Errorf("the sandbox address %q is not a loopback address: it confirms every booking and must not be open to the network", addr)
	}
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", addr)
	if err != nil {
		return "", nil, fmt.Errorf("the sandbox cannot listen on %s: %w", addr, err)
	}
	srv := &http.Server{Handler: sandbox.NewServerRefusing(rules), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	return "http://" + ln.Addr().String(), func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}, nil
}
