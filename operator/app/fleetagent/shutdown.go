// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetagent

import (
	"context"
	"log/slog"
	"time"
)

// shutdownBound limits how long the exit waits for the telemetry flush and for each close, so that a
// stuck exporter, pool or connection cannot hold the process (issue #175). Same bound as the
// control plane and the data plane.
const shutdownBound = 5 * time.Second

// shutdownTelemetry flushes the telemetry with a deadline of bound. The context is fresh because the
// run context is already cancelled when the process stops.
func shutdownTelemetry(shutdown func(context.Context) error, bound time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), bound)
	defer cancel()
	_ = shutdown(ctx)
}

// closeWithin runs closeFn and waits at most bound for it. On timeout it logs and returns; the close
// keeps running in its goroutine until the process exits.
func closeWithin(logger *slog.Logger, name string, closeFn func(), bound time.Duration) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		closeFn()
	}()
	timer := time.NewTimer(bound)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
		logger.Warn("close did not finish in time; exiting without waiting", "resource", name, "bound", bound.String())
	}
}
