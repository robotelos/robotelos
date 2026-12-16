// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migratecmd

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestOpenDatabaseReportsAFailedPingAndReturnsNoPool(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	d, err := openDatabase(ctx, "postgres://user:secret@127.0.0.1:1/robotelos?sslmode=disable&connect_timeout=1")
	if d != nil {
		t.Fatalf("database = %v, want nil after a failed ping", d)
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if !strings.HasPrefix(err.Error(), "ping PostgreSQL: ") {
		t.Fatalf("err = %q, want the ping context", err)
	}
}

func TestOpenDatabaseReportsAnUnreachableServer(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	// Port 1 on the loopback address refuses the connection.
	d, err := openDatabase(ctx, "postgres://user:secret@127.0.0.1:1/robotelos?sslmode=disable&connect_timeout=2")
	if d != nil {
		t.Fatalf("database = %v, want nil after a failed ping", d)
	}
	if err == nil || !strings.HasPrefix(err.Error(), "ping PostgreSQL: ") {
		t.Fatalf("err = %v, want a ping error", err)
	}
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("err leaks the password: %v", err)
	}
}
