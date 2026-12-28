// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package app runs the IMS Application Server (docs/architecture/design-ims-application-server.md): configuration,
// start, stop, health and counters. The SIP side is package isc.
//
// The environment configures it:
//
//	ROBOTELOS_IMS_AS_LISTEN         UDP address for SIP, IP address and port (required)
//	ROBOTELOS_IMS_AS_HOST           name or IP address under which the core calls this server, without a port (required)
//	ROBOTELOS_IMS_AS_PEERS          trusted core servers, name=ip:port, separated by commas; name is the host the core
//	                                server writes in its own Route entry (required)
//	ROBOTELOS_IMS_AS_INSECURE_UDP   true confirms that only the core can reach this network (required)
//	ROBOTELOS_IMS_AS_HEALTH_LISTEN  HTTP address of /healthz, /readyz and /metrics (default 127.0.0.1:8091)
//	ROBOTELOS_IMS_AS_DRAIN          how long to keep forwarding after SIGTERM, 0s to 10m (default 30s)
//
// Exit status (ADR 0045): 0 after a signal, 2 for invalid settings, found before any socket opens, and 1 when a
// listener cannot start or fails later.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/robotelos/robotelos/ims/internal/isc"
	"github.com/robotelos/robotelos/internal/version"
)

// healthShutdown bounds the wait for a health request that is being answered at the end.
const healthShutdown = 2 * time.Second

// Execute runs the server until SIGTERM or an interrupt and returns the exit status.
func Execute() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return run(ctx, environment{
		getenv: os.Getenv, listenSIP: listenSIP, listenHealth: listenHealth, drain: context.WithTimeout,
		log: slog.New(slog.NewJSONHandler(os.Stderr, nil)),
	})
}

// sipSocket is what the process needs of *net.UDPConn.
type sipSocket interface {
	isc.PacketConn
	Close() error
}

// environment is what the process takes from outside. Tests replace the parts.
type environment struct {
	getenv       func(string) string
	listenSIP    func(netip.AddrPort) (sipSocket, error)
	listenHealth func(string) (net.Listener, error)
	// drain returns a context that ends with the drain time (context.WithTimeout).
	drain func(context.Context, time.Duration) (context.Context, context.CancelFunc)
	log   *slog.Logger
}

func listenSIP(address netip.AddrPort) (sipSocket, error) {
	network := "udp" // [::] also takes IPv4
	if address.Addr().Is4() {
		network = "udp4"
	}
	conn, err := net.ListenUDP(network, net.UDPAddrFromAddrPort(address))
	if err != nil {
		return nil, fmt.Errorf("open the SIP socket: %w", err)
	}
	return conn, nil
}

func listenHealth(address string) (net.Listener, error) {
	listener, err := net.Listen("tcp", address) //nolint:noctx // opened once at the start
	if err != nil {
		return nil, fmt.Errorf("open the health address: %w", err)
	}
	return listener, nil
}

func run(ctx context.Context, env environment) int {
	env.log.Info("IMS Application Server starting", version.Attrs()...)
	cfg, problems := loadConfig(env.getenv)
	if len(problems) > 0 {
		env.log.Error("the settings are invalid", "problems", problems)
		return 2
	}
	if err := serve(ctx, cfg, env); err != nil {
		env.log.Error("IMS Application Server stopped", "error", err)
		return 1
	}
	env.log.Info("IMS Application Server stopped")
	return 0
}

// serve runs until ctx ends and the drain time is over, or until a listener fails.
func serve(ctx context.Context, cfg config, env environment) error {
	counters := newMetrics()
	// The SIP socket comes first: while it is not open, nothing answers on the health address.
	socket, err := env.listenSIP(cfg.sip.Listen)
	if err != nil {
		return err
	}
	health, err := env.listenHealth(cfg.healthListen)
	if err != nil {
		return errors.Join(err, socket.Close())
	}

	var ready atomic.Bool
	ready.Store(true)
	server := isc.New(cfg.sip, socket, counters)
	sipEnded := make(chan error, 1)
	go func() { sipEnded <- server.Serve() }()

	web := &http.Server{
		Handler: routes(&ready, counters), ReadHeaderTimeout: 5 * time.Second,
		ErrorLog: slog.NewLogLogger(env.log.Handler(), slog.LevelWarn),
	}
	webEnded := make(chan error, 1)
	go func() { webEnded <- web.Serve(health) }()
	env.log.Info("IMS Application Server ready", "core_servers", len(cfg.sip.Peers), "drain", cfg.drain.String())

	sipRuns, webRuns := true, true
	// wait returns an error when a listener ends before done.
	wait := func(done <-chan struct{}) error {
		select {
		case <-done:
			return nil
		case err := <-sipEnded:
			sipRuns = false
			return fmt.Errorf("the SIP socket failed: %w", orClosed(err))
		case err := <-webEnded:
			webRuns = false
			return fmt.Errorf("the health address failed: %w", err)
		}
	}
	failure := wait(ctx.Done())
	if failure == nil {
		ready.Store(false)
		server.Drain()
		env.log.Info("IMS Application Server stopping", "drain", cfg.drain.String())
		drained, cancel := env.drain(context.WithoutCancel(ctx), cfg.drain)
		failure = wait(drained.Done())
		cancel()
	}

	ready.Store(false)
	failure = errors.Join(failure, ignoreClosed(socket.Close()))
	if sipRuns {
		failure = errors.Join(failure, <-sipEnded)
	}
	bounded, cancel := context.WithTimeout(context.WithoutCancel(ctx), healthShutdown)
	defer cancel()
	if err := web.Shutdown(bounded); err != nil {
		_ = web.Close()
	}
	if webRuns {
		if err := <-webEnded; !errors.Is(err, http.ErrServerClosed) {
			failure = errors.Join(failure, err)
		}
	}
	return failure
}

// orClosed names the reason when the loop ended without an error although nobody asked it to.
func orClosed(err error) error {
	if err == nil {
		return net.ErrClosed
	}
	return err
}

func ignoreClosed(err error) error {
	if errors.Is(err, net.ErrClosed) {
		return nil
	}
	return err
}

func routes(ready *atomic.Bool, counters http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		if !ready.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	mux.Handle("GET /metrics", counters)
	return mux
}
