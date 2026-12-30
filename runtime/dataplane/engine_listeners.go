// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dataplane

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/robotelos/robotelos/protocol/server/diag"
)

// The optional listeners of the engine role. The engine itself knows no HTTP: it only says how long its current pass has run.

// readyTimeout bounds the checks of one readiness probe.
const readyTimeout = 2 * time.Second

// startEngineDiag serves the Go profiler on addr, a loopback address; an empty address starts nothing. The returned function closes it.
func startEngineDiag(addr string, logger *slog.Logger) (func(), error) {
	if addr == "" {
		return func() {}, nil
	}
	l, err := diag.Start(addr)
	if err != nil {
		return nil, fmt.Errorf("start diagnostics: %w", err)
	}
	logger.Info("diagnostics listening", "address", l.Addr())
	return func() {
		if err := l.Close(); err != nil {
			logger.Warn("the diagnostics listener did not close cleanly", "error", err)
		}
	}, nil
}

// engineHealth answers the probes of the engine role.
type engineHealth struct {
	pass interface {
		PassRunningFor() (time.Duration, bool)
	}
	limit           time.Duration // how long a pass may run
	engineDB, appDB interface{ PingContext(context.Context) error }
	schema          func(context.Context) error // the schema is as new as the engine needs
	stopped         atomic.Bool                 // the work loop has ended
	stopping        <-chan struct{}             // closed when the role is asked to stop; nil in tests that do not stop
	log             *slog.Logger
}

// handler serves GET /healthz and GET /readyz and nothing else.
func (h *engineHealth) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { answerProbe(w, h.unhealthy()) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) { answerProbe(w, h.unready(r.Context())) })
	return mux
}

// answerProbe writes 200 without a problem and 503 with one. A problem is a fixed text: it never holds an address or a driver error.
func answerProbe(w http.ResponseWriter, problem string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if problem == "" {
		problem = "ok"
	} else {
		w.WriteHeader(http.StatusServiceUnavailable)
	}
	_, _ = io.WriteString(w, problem+"\n")
}

// unhealthy says why the process should be restarted. The databases play no part: a pass that fails has ended.
func (h *engineHealth) unhealthy() string {
	if h.stopped.Load() {
		return "the work loop has stopped"
	}
	if d, running := h.pass.PassRunningFor(); running && d > h.limit {
		return "a pass has run longer than its limit"
	}
	return ""
}

// unready says what the engine lacks to work. The model is not checked. The details go to the log only.
func (h *engineHealth) unready(ctx context.Context) string {
	select {
	case <-h.stopping:
		return "the engine is stopping"
	default:
	}
	ctx, cancel := context.WithTimeout(ctx, readyTimeout)
	defer cancel()
	for _, c := range []struct {
		problem string
		check   func(context.Context) error
	}{
		{"the engine database does not answer", h.engineDB.PingContext},
		{"the application database does not answer", h.appDB.PingContext},
		{"the database schema is not ready", h.schema},
	} {
		if err := c.check(ctx); err != nil {
			h.log.Warn("engine not ready", "reason", c.problem, "error", err)
			return c.problem
		}
	}
	return ""
}

// startEngineHealth serves the probes on addr and returns the address it listens on; an empty address starts nothing. The returned
// function closes the listener and returns when its goroutine has ended. The address need not be loopback: the kubelet probes it.
func startEngineHealth(addr string, h *engineHealth, bound time.Duration) (string, func(), error) {
	if addr == "" {
		return "", func() {}, nil
	}
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", addr)
	if err != nil {
		return "", nil, fmt.Errorf("listen for health probes on %s: %w", addr, err)
	}
	srv := &http.Server{
		Handler: h.handler(), ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: time.Minute,
	}
	served := make(chan struct{})
	go func() {
		defer close(served)
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
			h.log.Error("the health listener failed", "error", err)
		}
	}()
	return ln.Addr().String(), func() {
		ctx, cancel := context.WithTimeout(context.Background(), bound)
		defer cancel()
		if err := srv.Shutdown(ctx); err != nil {
			h.log.Warn("the health listener did not close cleanly", "error", err)
			_ = srv.Close()
		}
		// Shutdown closes only a listener that Serve has registered, which may not have happened yet.
		_ = ln.Close()
		<-served
	}, nil
}
