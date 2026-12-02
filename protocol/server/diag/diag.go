// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package diag serves the Go profiler (pprof) on a listener of its own. A profile holds memory
// and stack contents, so this listener is never the public port: it is off unless an address is
// given, and an address that is not a loopback address is refused unless the operator asks for
// it by name. Design: docs/architecture/measurement-design.md, section 9.
package diag

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/pprof"
	"runtime"
	"sync"
	"time"
)

// mutexFraction is how often a contended mutex is sampled while the listener runs: one event in
// five. The setting is process wide, so it is restored on Close.
const mutexFraction = 5

// Option changes how Start behaves.
type Option func(*options)

type options struct{ allowRemote bool }

// AllowRemote accepts an address that is not loopback, for a profiler behind a private network or
// a tunnel that the operator controls. Without it such an address is an error.
func AllowRemote() Option { return func(o *options) { o.allowRemote = true } }

// Listener is a running diagnostics listener.
type Listener struct {
	srv       *http.Server
	ln        net.Listener
	addr      string
	prevMutex int
	once      sync.Once
	err       error
}

// Addr is the address the listener accepts connections on, with the port that was chosen.
func (l *Listener) Addr() string { return l.addr }

// Start serves pprof on addr, for example "127.0.0.1:6060". Only the profiles are served: not
// the command line of the process, which can hold a token, and nothing else.
func Start(addr string, opts ...Option) (*Listener, error) {
	var o options
	for _, opt := range opts {
		opt(&o)
	}
	if err := CheckAddr(addr, o.allowRemote); err != nil {
		return nil, err
	}
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("listen for diagnostics on %s: %w", addr, err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("GET /debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("GET /debug/pprof/trace", pprof.Trace)
	mux.HandleFunc("GET /debug/pprof/{name}", pprof.Index) // heap, mutex, goroutine, allocs, block
	mux.HandleFunc("GET /debug/pprof/{$}", pprof.Index)

	l := &Listener{
		ln:        ln,
		addr:      ln.Addr().String(),
		prevMutex: runtime.SetMutexProfileFraction(mutexFraction),
		// No WriteTimeout: a CPU profile is written after its sampling time of seconds or minutes.
		srv: &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second},
	}
	go func() { _ = l.srv.Serve(ln) }()
	return l, nil
}

// Close stops the listener and puts mutex sampling back. A second call does nothing.
func (l *Listener) Close() error {
	l.once.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := l.srv.Shutdown(ctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
			l.err = fmt.Errorf("shut down diagnostics: %w", err)
			_ = l.srv.Close()
		}
		// Shutdown closes only the listeners that Serve has registered. Close can run before the
		// goroutine started in Start has reached Serve; then the socket would stay open, and accept
		// connections, until that goroutine ran. Closing it here makes Close final.
		if err := l.ln.Close(); err != nil && !errors.Is(err, net.ErrClosed) && l.err == nil {
			l.err = fmt.Errorf("close the diagnostics listener: %w", err)
		}
		runtime.SetMutexProfileFraction(l.prevMutex)
	})
	return l.err
}

// isLoopback reports whether host is "localhost" or a loopback IP address. An empty host means
// all interfaces and is not loopback.
func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// CheckAddr says whether Start would accept addr, without binding it: it is a host:port, and the
// host is loopback unless allowRemote. A configuration uses it to refuse a bad address at
// startup, with the reason.
func CheckAddr(addr string, allowRemote bool) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("diagnostics address %q: %w", addr, err)
	}
	if !allowRemote && !isLoopback(host) {
		return fmt.Errorf("diagnostics address %q is not a loopback address: profiles hold memory and stacks; bind 127.0.0.1 and tunnel to it, or allow a remote address explicitly", addr)
	}
	return nil
}
