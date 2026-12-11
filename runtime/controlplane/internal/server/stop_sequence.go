// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/platform/shutdown"
)

// httpStopper is the part of *http.Server the stop sequence uses.
type httpStopper interface {
	Shutdown(ctx context.Context) error
	Close() error
}

type httpStep struct {
	name   string
	server httpStopper
	bound  time.Duration
}

type grpcStep struct {
	name   string
	server shutdown.GRPCServer
	bound  time.Duration
}

// roleStop is the one bounded stop sequence of a role (issue #216). A role registers what it opened as it opens it and
// runs the sequence in a defer, so every return path stops the same things: the steps before the HTTP servers, then
// each HTTP server with its bound, then each gRPC server with its bound, then all closes at once under the one close
// bound of the role. The order is fixed by the kind of step, not by the order of registration.
type roleStop struct {
	logger      *slog.Logger
	closeBound  time.Duration
	beforeSteps []shutdown.Step
	https       []httpStep
	grpcs       []grpcStep
	closes      []shutdown.Step
}

func newRoleStop(logger *slog.Logger, closeBound time.Duration) *roleStop {
	return &roleStop{logger: logger, closeBound: closeBound}
}

// before registers a step that must end before the HTTP servers shut down, such as a loopback server whose open streams
// would otherwise hold an HTTP request, and so the Shutdown, open. It shares one deadline with the Shutdown of the first
// HTTP server, the bound roleBound counts for that server, so the time it takes is taken from that Shutdown. Without
// an HTTP server it runs under the close bound.
func (s *roleStop) before(name string, run func()) {
	s.beforeSteps = append(s.beforeSteps, shutdown.Step{Name: name, Run: run})
}

func (s *roleStop) httpServer(name string, server httpStopper, bound time.Duration) {
	s.https = append(s.https, httpStep{name, server, bound})
}

func (s *roleStop) grpc(name string, server shutdown.GRPCServer, bound time.Duration) {
	s.grpcs = append(s.grpcs, grpcStep{name, server, bound})
}

func (s *roleStop) closeStep(name string, run func()) {
	s.closes = append(s.closes, shutdown.Step{Name: name, Run: run})
}

// listener registers a listener as a close step, right after it is opened. A server that has not taken its listener
// yet when the role stops does not close it: grpc.Server.GracefulStop finds no listener, http.Server.Shutdown does not
// know it, and Serve closes it only when it runs, after the role returned. Closing it here frees the address before
// run returns on every path. It runs with the closes, after the servers stopped, so a serving server sees its own stop
// and not a closed listener; a listener the server already closed is no error.
func (s *roleStop) listener(name string, l net.Listener) {
	s.closeStep(name, func() {
		if err := l.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			s.logger.Warn("a listener did not close", "step", name, "error", err)
		}
	})
}

// run stops everything that was registered and returns within the sum of the bounds. An HTTP Shutdown that runs out of
// time is logged, its connections are cut with Close, and it is an error; so is a close that is abandoned. A gRPC
// server that had to be stopped hard is logged by name and is not an error: a watch stream lives as long as its agent,
// so a forced stop is the normal end of a rollout.
func (s *roleStop) run() error {
	var errs []error
	if len(s.beforeSteps) > 0 && len(s.https) == 0 {
		ctx, cancel := context.WithTimeout(context.Background(), s.closeBound)
		errs = append(errs, shutdown.CloseAll(ctx, s.logger, s.beforeSteps...))
		cancel()
	}
	for i, h := range s.https {
		ctx, cancel := context.WithTimeout(context.Background(), h.bound)
		if i == 0 && len(s.beforeSteps) > 0 {
			errs = append(errs, shutdown.CloseAll(ctx, s.logger, s.beforeSteps...))
		}
		err := h.server.Shutdown(ctx)
		cancel()
		if err != nil {
			s.logger.Warn("an HTTP server did not shut down within its bound; its connections are cut", "step", h.name, "bound", h.bound.String(), "error", err)
			_ = h.server.Close()
			errs = append(errs, fmt.Errorf("shutdown %s: %w", h.name, err))
		}
	}
	for _, g := range s.grpcs {
		shutdown.StopGRPC(g.bound, s.logger, g.name, g.server)
	}
	if len(s.closes) > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), s.closeBound)
		errs = append(errs, shutdown.CloseAll(ctx, s.logger, s.closes...))
		cancel()
	}
	return errors.Join(errs...)
}
