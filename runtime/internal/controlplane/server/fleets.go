// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"

	"github.com/robotelos/robotelos/internal/pgdsn"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/fleetsync"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/reconcile"
	"github.com/robotelos/robotelos/runtime/internal/obs"
	"github.com/robotelos/robotelos/runtime/internal/platform/netaddr"
)

// reconcilerConfig is the configuration of the reconciler role. It connects as robotelos_control.
type reconcilerConfig struct {
	databaseURL string
	interval    time.Duration
}

func loadReconcilerConfig(getenv func(string) string) (reconcilerConfig, error) {
	value := func(key string) string { return strings.TrimSpace(getenv(key)) }
	cfg := reconcilerConfig{databaseURL: value("ROBOTELOS_CONTROL_DATABASE_URL"), interval: 2 * time.Second}
	if cfg.databaseURL == "" {
		return reconcilerConfig{}, errors.New("ROBOTELOS_CONTROL_DATABASE_URL is required by the reconciler role (a login that is a member of robotelos_control)")
	}
	var err error
	if cfg.databaseURL, err = pgdsn.DSNFromEnv(getenv, cfg.databaseURL); err != nil {
		return reconcilerConfig{}, err
	}
	if raw := value("ROBOTELOS_RECONCILE_INTERVAL"); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil || d < 50*time.Millisecond {
			return reconcilerConfig{}, errors.New("ROBOTELOS_RECONCILE_INTERVAL must be a duration of at least 50ms, for example 2s")
		}
		cfg.interval = d
	}
	return cfg, nil
}

func runReconciler(ctx context.Context, cfg reconcilerConfig, logger *slog.Logger) error {
	pool, err := obs.NewPool(ctx, cfg.databaseURL, obs.Providers{})
	if err != nil {
		return fmt.Errorf("configure control database pool: %w", err)
	}
	defer pool.Close()
	if err := pool.Ping(ctx); err != nil {
		return fmt.Errorf("connect control database: %w", err)
	}
	worker, err := reconcile.New(pool, reconcile.WithLogger(logger))
	if err != nil {
		return err
	}
	logger.Info("reconciler role running", "interval", cfg.interval.String())
	if err := worker.Run(ctx, cfg.interval); err != nil && !errors.Is(err, context.Canceled) {
		return fmt.Errorf("run reconciler: %w", err)
	}
	return nil
}

// fleetsConfig is the configuration of the fleets role: the gRPC address fleet agents dial and the
// two database roles the coordinator uses (robotelos_control to look up credentials, robotelos_fleet
// to read and write what a fleet may).
type fleetsConfig struct {
	address, httpAddr, controlURL, fleetURL, certFile, keyFile, clientCAFile string
}

func loadFleetsConfig(getenv func(string) string) (fleetsConfig, error) {
	value := func(key string) string { return strings.TrimSpace(getenv(key)) }
	cfg := fleetsConfig{
		address: value("ROBOTELOS_FLEET_GRPC_ADDR"), controlURL: value("ROBOTELOS_CONTROL_DATABASE_URL"), fleetURL: value("ROBOTELOS_FLEET_DATABASE_URL"),
		certFile: value("ROBOTELOS_FLEET_GRPC_TLS_CERT_FILE"), keyFile: value("ROBOTELOS_FLEET_GRPC_TLS_KEY_FILE"),
		clientCAFile: value("ROBOTELOS_FLEET_GRPC_CLIENT_CA_FILE"), httpAddr: value("ROBOTELOS_FLEET_HTTP_ADDR"),
	}
	if cfg.address == "" {
		cfg.address = ":8443"
	}
	var missing []string
	for key, v := range map[string]string{"ROBOTELOS_CONTROL_DATABASE_URL": cfg.controlURL, "ROBOTELOS_FLEET_DATABASE_URL": cfg.fleetURL} {
		if v == "" {
			missing = append(missing, key)
		}
	}
	if len(missing) > 0 {
		return fleetsConfig{}, fmt.Errorf("missing required fleets configuration: %s", strings.Join(missing, ", "))
	}
	var err error
	if cfg.controlURL, err = pgdsn.DSNFromEnv(getenv, cfg.controlURL); err != nil {
		return fleetsConfig{}, err
	}
	if cfg.fleetURL, err = pgdsn.DSNFromEnv(getenv, cfg.fleetURL); err != nil {
		return fleetsConfig{}, err
	}
	if (cfg.certFile == "") != (cfg.keyFile == "") {
		return fleetsConfig{}, errors.New("ROBOTELOS_FLEET_GRPC_TLS_CERT_FILE and ROBOTELOS_FLEET_GRPC_TLS_KEY_FILE must be set together")
	}
	if cfg.clientCAFile != "" && cfg.certFile == "" {
		return fleetsConfig{}, errors.New("ROBOTELOS_FLEET_GRPC_CLIENT_CA_FILE needs server TLS (ROBOTELOS_FLEET_GRPC_TLS_CERT_FILE and _KEY_FILE): client certificates are presented in the TLS handshake")
	}
	loopback, err := netaddr.IsLoopback(cfg.address)
	if err != nil {
		return fleetsConfig{}, fmt.Errorf("ROBOTELOS_FLEET_GRPC_ADDR must be host:port: %w", err)
	}
	if cfg.certFile == "" && !loopback {
		return fleetsConfig{}, errors.New("fleets authenticate with a bearer credential: TLS (ROBOTELOS_FLEET_GRPC_TLS_CERT_FILE and _KEY_FILE) is required unless the coordinator listens on a loopback address")
	}
	if cfg.httpAddr != "" {
		// The HTTP endpoint (the grpc-gateway mapping of the fleet services) carries the credential on every request.
		httpLoopback, err := netaddr.IsLoopback(cfg.httpAddr)
		if err != nil {
			return fleetsConfig{}, fmt.Errorf("ROBOTELOS_FLEET_HTTP_ADDR must be host:port: %w", err)
		}
		if cfg.certFile == "" && !httpLoopback {
			return fleetsConfig{}, errors.New("the HTTP endpoint carries the bearer credential on every request: TLS (ROBOTELOS_FLEET_GRPC_TLS_CERT_FILE and _KEY_FILE) is required unless ROBOTELOS_FLEET_HTTP_ADDR is a loopback address")
		}
	}
	return cfg, nil
}

// fleetsTLSConfig is the coordinator's TLS configuration: its own certificate and, when a client
// CA is configured, the requirement that every connection presents a certificate that CA issued.
// The certificate is read once at start; the fleets' certificates are verified on every handshake.
func fleetsTLSConfig(cfg fleetsConfig) (*tls.Config, error) {
	pair, err := tls.LoadX509KeyPair(cfg.certFile, cfg.keyFile)
	if err != nil {
		return nil, fmt.Errorf("load fleet coordinator TLS certificate: %w", err)
	}
	out := &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS13}
	if cfg.clientCAFile == "" {
		return out, nil
	}
	pem, err := os.ReadFile(cfg.clientCAFile)
	if err != nil {
		return nil, fmt.Errorf("read the fleet client CA: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return nil, errors.New("the fleet client CA file holds no certificate")
	}
	out.ClientCAs, out.ClientAuth = pool, tls.RequireAndVerifyClientCert
	return out, nil
}

func runFleets(ctx context.Context, cfg fleetsConfig, logger *slog.Logger) error {
	control, err := obs.NewPool(ctx, cfg.controlURL, obs.Providers{})
	if err != nil {
		return fmt.Errorf("configure control database pool: %w", err)
	}
	defer control.Close()
	fleetPool, err := obs.NewPool(ctx, cfg.fleetURL, obs.Providers{})
	if err != nil {
		return fmt.Errorf("configure fleet database pool: %w", err)
	}
	defer fleetPool.Close()
	for name, p := range map[string]*pgxpool.Pool{"control": control, "fleet": fleetPool} {
		if err := p.Ping(ctx); err != nil {
			return fmt.Errorf("connect %s database: %w", name, err)
		}
	}
	coordinator, err := fleetsync.New(control, fleetPool)
	if err != nil {
		return err
	}
	var options []grpc.ServerOption
	if cfg.certFile != "" {
		tlsConfig, err := fleetsTLSConfig(cfg)
		if err != nil {
			return err
		}
		options = append(options, grpc.Creds(credentials.NewTLS(tlsConfig)))
	}
	if cfg.clientCAFile != "" {
		// Mutual TLS: a call needs a certificate that the fleet CA issued for the same fleet as its credential.
		coordinator.RequireFleetCertificate()
	}
	// Wake waiting fleets by notification instead of reading every revision every poll interval. If the
	// database cannot do it (a connection pooler that does not carry LISTEN), the coordinator keeps polling.
	if err := coordinator.StartNotifications(ctx); err != nil {
		logger.Warn("fleet revision notifications are not available; waiting fleets are polled instead", "error", err)
	} else {
		logger.Info("fleet revision notifications started")
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.address)
	if err != nil {
		return fmt.Errorf("listen for fleets: %w", err)
	}
	server := coordinator.GRPCServer(logger, options...)
	errs := make(chan error, 2)
	go func() {
		logger.Info("fleets role listening", "address", listener.Addr().String(), "tls", cfg.certFile != "", "mutualTLS", cfg.clientCAFile != "")
		errs <- server.Serve(listener)
	}()
	var httpServer *http.Server
	if cfg.httpAddr != "" {
		httpListener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.httpAddr)
		if err != nil {
			return fmt.Errorf("listen for the fleet HTTP endpoint: %w", err)
		}
		gateway, err := coordinator.NewGateway(logger)
		if err != nil {
			return fmt.Errorf("start the fleet HTTP gateway: %w", err)
		}
		defer gateway.Close()
		httpServer = &http.Server{
			Handler: gateway, ReadHeaderTimeout: 15 * time.Second, IdleTimeout: 2 * time.Minute,
			// The HTTP endpoint is for paths where HTTP/2 does not work: serve HTTP/1.1 only.
			TLSNextProto: map[string]func(*http.Server, *tls.Conn, http.Handler){},
		}
		if cfg.certFile != "" {
			tlsConfig, err := fleetsTLSConfig(cfg)
			if err != nil {
				return err
			}
			httpServer.TLSConfig = tlsConfig
		}
		go func() {
			logger.Info("fleet HTTP endpoint listening", "address", httpListener.Addr().String(), "tls", cfg.certFile != "", "mutualTLS", cfg.clientCAFile != "")
			var err error
			if cfg.certFile != "" {
				err = httpServer.ServeTLS(httpListener, "", "")
			} else {
				err = httpServer.Serve(httpListener)
			}
			if !errors.Is(err, http.ErrServerClosed) {
				errs <- fmt.Errorf("serve the fleet HTTP endpoint: %w", err)
			}
		}()
	}
	select {
	case <-ctx.Done():
		stopFleetServers(server, httpServer, fleetsDrainBound)
		return nil
	case err := <-errs:
		if errors.Is(err, grpc.ErrServerStopped) {
			return nil
		}
		stopFleetServers(server, httpServer, fleetsDrainBound)
		return fmt.Errorf("serve fleets: %w", err)
	}
}

// fleetsDrainBound is how long shutdown waits for open gRPC calls before it closes them. FleetWatch
// streams stay open for the life of a fleet agent, so a drain without a bound never ends. The bound
// is 10s, as in the executions role, and stays well under the Kubernetes default grace period of 30s.
const fleetsDrainBound = 10 * time.Second

// stopFleetServers drains the gRPC server for at most bound, then closes what is still open (watch
// streams are read-only, so a forced close loses nothing; the fleet reconnects and resumes from its
// revision), then shuts the HTTP endpoint down within the same bound.
func stopFleetServers(server *grpc.Server, httpServer *http.Server, bound time.Duration) {
	stopped := make(chan struct{})
	go func() { server.GracefulStop(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(bound):
		server.Stop()
		<-stopped
	}
	if httpServer != nil {
		shutdown, cancel := context.WithTimeout(context.Background(), bound)
		defer cancel()
		_ = httpServer.Shutdown(shutdown)
	}
}
