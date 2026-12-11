// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package shutdown

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"
)

// GRPCServer is what StopGRPC stops; *grpc.Server satisfies it.
type GRPCServer interface {
	GracefulStop()
	Stop()
}

// maxForceGrace is the most StopGRPC keeps of its bound for the forced Stop.
const maxForceGrace = time.Second

// StopGRPC stops s and returns within bound, whatever the server does. It drains with GracefulStop for most of the
// bound, then calls Stop and waits for the rest of it; the time left for Stop (a tenth of the bound, at most 1s) comes
// out of the bound, so the caller's budget is the bound alone. It waits for neither call: GracefulStop still waits for
// running handlers after Stop, and Stop can wait for a connection in its TLS handshake. A call that is still left
// behind keeps running in its goroutine until it ends or the process exits.
//
// It reports whether it had to force the stop and logs that by name. A unary call cut by the forced stop has an
// UNKNOWN outcome for its client: the handler may have done its work or not. A nil logger logs nothing.
func StopGRPC(bound time.Duration, logger *slog.Logger, name string, s GRPCServer) (forced bool) {
	total := time.NewTimer(bound)
	defer total.Stop()
	drain := time.NewTimer(bound - min(bound/10, maxForceGrace))
	defer drain.Stop()
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		s.GracefulStop()
	}()
	select {
	case <-drained:
		return false
	case <-drain.C:
	}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		s.Stop()
	}()
	ended := true
	select {
	case <-drained:
	case <-stopped:
	case <-total.C:
		ended = false
	}
	if logger != nil {
		logger.Warn("a gRPC server did not drain within its bound and was stopped hard; cut calls have an unknown outcome for their clients",
			"step", name, "bound", bound.String(), "stopEnded", ended)
	}
	return true
}

// Step is one close of a stopping role.
type Step struct {
	Name string
	Run  func()
}

// CloseAll runs every step at once under the one deadline of ctx and returns when all have ended or ctx is done. Each
// step that did not end in time is logged by its own name (see Close) and left behind in its goroutine; because the
// steps run concurrently, a slow step cannot use up the time of another and make it log falsely. The error joins the
// errors of the steps that timed out.
func CloseAll(ctx context.Context, logger *slog.Logger, steps ...Step) error {
	errs := make([]error, len(steps))
	var wg sync.WaitGroup
	for i, s := range steps {
		wg.Go(func() { errs[i] = Close(ctx, logger, s.Name, s.Run) })
	}
	wg.Wait()
	return errors.Join(errs...)
}
