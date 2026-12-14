// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package serve

import (
	"testing"
	"time"
)

// SetGRPCGrace shortens the time Shutdown gives gRPC to stop gracefully, so a test need not wait the default.
func SetGRPCGrace(l *Listener, d time.Duration) { l.grpcGrace = d }

// SetGRPCCloseWait sets how long Close waits for gRPC's Stop.
func SetGRPCCloseWait(l *Listener, d time.Duration) { l.closeWait = d }

// SetGRPCConnectionTimeout sets the gRPC handshake timeout of the listeners started after it, until the test ends.
// Tests that call it must not run in parallel.
func SetGRPCConnectionTimeout(t *testing.T, d time.Duration) {
	t.Helper()
	old := grpcConnectionTimeout
	grpcConnectionTimeout = d
	t.Cleanup(func() { grpcConnectionTimeout = old })
}

// GRPCStopped is closed when the gRPC Stop that Close started has returned.
func GRPCStopped(l *Listener) <-chan struct{} { return l.grpcStopped }
