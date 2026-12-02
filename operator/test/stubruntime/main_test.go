// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"net"
	"strings"
	"testing"
)

func TestStubReportsListenerConflicts(t *testing.T) {
	var listen net.ListenConfig
	listener, err := listen.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	occupied := listener.Addr().String()
	free := "127.0.0.1:0"
	if err := run(free, occupied); err == nil || !strings.Contains(err.Error(), "listen for runtime traffic:") {
		t.Fatalf("run() = %v with occupied runtime address", err)
	}
	if err := run(occupied, free); err == nil || !strings.Contains(err.Error(), "serve runtime probes:") {
		t.Fatalf("run() = %v with occupied probe address", err)
	}
}
