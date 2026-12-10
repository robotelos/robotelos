// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package shutdown bounds the close steps of a stopping role. A role gives all its closes one context with one
// deadline; a step that does not end in time is logged by name and left behind, so the role still returns.
package shutdown

import (
	"context"
	"fmt"
	"log/slog"
)

// Close runs step and waits until it ends or ctx is done. It suits closes that take no context, such as
// pgxpool.Pool.Close or grpc.Server.GracefulStop. On expiry it logs a warning that names the step and returns an
// error that wraps the context's error; the step keeps running in its goroutine until it ends by itself or the
// process exits. A nil logger logs nothing.
func Close(ctx context.Context, logger *slog.Logger, name string, step func()) error {
	done := make(chan struct{})
	go func() {
		defer close(done)
		step()
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		err := fmt.Errorf("close %s: %w", name, context.Cause(ctx))
		if logger != nil {
			logger.Warn("a shutdown step did not end within its bound", "step", name, "error", err)
		}
		return err
	}
}
