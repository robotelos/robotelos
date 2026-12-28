// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/diag"
	"github.com/robotelos/robotelos/protocol/server/serve"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/transport/httpsse"
	"github.com/robotelos/robotelos/protocol/usage"
	"github.com/robotelos/robotelos/runtime/dataplane/conversations/postgres"
	"github.com/robotelos/robotelos/runtime/dataplane/observeingress"
	"github.com/robotelos/robotelos/runtime/dataplane/usagegate"
	"github.com/robotelos/robotelos/runtime/dataplane/usagerecord"
	"github.com/robotelos/robotelos/runtime/internal/obs"
	"github.com/robotelos/robotelos/usagestore"
)

// Gateway is a running gateway.
type Gateway struct {
	// Addresses the listeners bound to (useful when the configuration says ":0").
	WebSocketURL string
	SSEURL       string
	GRPCAddr     string
	// DiagAddr is where the profiler listens, empty when it is off.
	DiagAddr string

	logger    *slog.Logger
	appDB     *sql.DB
	workerDB  *sql.DB
	dataPool  *pgxpool.Pool // robotelos_data; nil unless ROBOTELOS_GATEWAY_DATA_URL is set
	stopGate  func()        // stops the loader that keeps the hard stop current
	usagePool *pgxpool.Pool // the application database, as robotelos_app: where the usage of model calls is written
	store     *postgres.Store
	server    *server.Server
	bus       *postgres.Bus
	notifier  *postgres.Listener
	listener  *serve.Listener
	diag      *diag.Listener
	// shutdownServer bounds the close of the listeners and the protocol server after the drain
	// (ROBOTELOS_GATEWAY_SHUTDOWN_SERVER_TIMEOUT); shutdownClose the closes after it (ROBOTELOS_GATEWAY_SHUTDOWN_CLOSE_TIMEOUT).
	shutdownServer, shutdownClose time.Duration
}

// Start connects to the database, checks that it is safe to run on, and starts
// the listeners and the agent workers. It returns once they are up.
func Start(ctx context.Context, cfg Config, logger *slog.Logger) (*Gateway, error) {
	routing, err := cfg.sseRouting()
	if err != nil {
		return nil, err
	}
	authn, err := cfg.Authenticator()
	if err != nil {
		return nil, err
	}
	identity, err := cfg.IdentityAuthenticator()
	if err != nil {
		return nil, err
	}
	appDB, err := openPool(ctx, cfg.DatabaseURL, cfg.MaxConns)
	if err != nil {
		return nil, fmt.Errorf("application database: %w", err)
	}
	workerDB, err := openPool(ctx, cfg.WorkerDatabaseURL, max(cfg.Workers+2, 4))
	if err != nil {
		_ = appDB.Close()
		return nil, fmt.Errorf("worker database: %w", err)
	}
	g := &Gateway{logger: logger, appDB: appDB, workerDB: workerDB, shutdownServer: cfg.ShutdownServer, shutdownClose: cfg.ShutdownClose}
	if cfg.DataDatabaseURL != "" {
		// Fails closed, like the application database: a gateway told to serve released agents that cannot
		// reach their data does not start.
		if g.dataPool, err = openDataPool(ctx, cfg.DataDatabaseURL, cfg.MaxConns); err != nil {
			g.abort()
			return nil, fmt.Errorf("data database: %w", err)
		}
	}
	if err := g.preflight(ctx, cfg); err != nil {
		g.abort()
		return nil, err
	}
	// The usage of every model call of a turn is written to the application database (ADR 0041). A gateway that
	// cannot reach it does not start, like the other pools.
	if g.usagePool, err = openDataPool(ctx, cfg.DatabaseURL, 4); err != nil {
		g.abort()
		return nil, fmt.Errorf("usage database: %w", err)
	}
	usageWriter, err := usagestore.NewWriter(g.usagePool)
	if err != nil {
		g.abort()
		return nil, err
	}
	cfg.Models.Usage = usagerecord.New(usageWriter, cfg.Models.Telemetry, logger, cfg.Environment)
	// The hard stop (ADR 0041, S6): the gate refuses a model call of an account or member the control plane named, from a state
	// the fleet agent keeps in this database. It fails open when the state is missing or old.
	limitsReader, err := usagestore.NewLimitsReader(g.usagePool)
	if err != nil {
		g.abort()
		return nil, err
	}
	gate, stopGate := usagegate.Start(limitsReader, usagegate.DefaultMaxAge, logger)
	g.stopGate = stopGate
	cfg.Models.Gate = gate

	g.notifier = postgres.NewListener(cfg.DatabaseURL)
	g.store = postgres.New(appDB, cfg.devStore.storeOptions(logger,
		postgres.WithWorkerDB(workerDB),
		postgres.WithListener(g.notifier),
	)...)
	// Live frames (progress) reach clients on every gateway process: who listens is kept in
	// robotelos_presence, and frames travel over PostgreSQL NOTIFY.
	g.bus = postgres.NewBus(appDB, "", postgres.WithBusListener(g.notifier))
	specs, ms, err := agents(ctx, cfg, g.store, appDB, logger)
	if err != nil {
		g.abort()
		return nil, err
	}
	resolve, err := releaseResolver(cfg, g.dataPool, ms, g.store, logger)
	if err != nil {
		g.abort()
		return nil, err
	}
	g.server, err = server.New(server.Config{
		Store:                      g.store,
		Presence:                   postgres.NewPresence(appDB),
		Bus:                        g.bus,
		Logger:                     logger,
		Workers:                    cfg.Workers,
		TurnLease:                  cfg.TurnLease,
		MaxTurnAttempts:            cfg.MaxTurnAttempts,
		Reauthenticate:             authn.Authenticate, // refresh_auth checks a new token the way a connect does
		MaxConnectionsPerPrincipal: cfg.MaxConnectionsPerPrincipal, MaxSubscriptionsPerConnection: cfg.MaxSubscriptionsPerConnection,
		CommandRate: cfg.CommandRate, CommandBurst: cfg.CommandBurst,
		ProcessQueueBytes: cfg.ProcessQueueBytes,
		Agents:            specs, Resolve: resolve,
		Environment: cfg.Environment, // an assistant is one per environment (ADR 0063)
		// Every turn here runs an agent for its account. A playground or evaluation run is told apart when the
		// origin map of the plan (U0.11) is done; until then the class is the production one.
		TrafficClass: func(*store.Turn) string { return usage.ClassLive },
	})
	if err != nil {
		g.abort()
		return nil, err
	}
	var inspect, a2a func(http.Handler) http.Handler
	if cfg.Inspect {
		inspect = inspectRoute(appDB, authn, inspectionIDs(cfg))
	}
	if cfg.A2A {
		if a2a, err = a2aRoute(cfg, g.dataPool, authn, logger); err != nil {
			g.abort()
			return nil, err
		}
	}
	var observations func(http.Handler) http.Handler
	if cfg.ObservationKeysFile != "" {
		observations = observationRoute(appDB, &observeingress.FileKeys{Path: cfg.ObservationKeysFile}, logger)
	}
	middleware := chain(inspect, a2a, observations)
	g.listener, err = serve.Start(g.server, serve.Config{
		Middleware: middleware,
		SSERouting: routing,
		HTTPAddr:   cfg.HTTPAddr, GRPCAddr: cfg.GRPCAddr, Auth: authn, Identity: identity, PublicURL: cfg.PublicURL, PublicGRPCAddr: cfg.PublicGRPCAddr,
		AllowedOrigins: cfg.AllowedOrigins,
		Environment:    cfg.Environment, EffectsMode: cfg.EffectsMode,
		Ready: func(ctx context.Context) error {
			if err := appDB.PingContext(ctx); err != nil {
				return fmt.Errorf("application database: %w", err)
			}
			if err := workerDB.PingContext(ctx); err != nil {
				return fmt.Errorf("worker database: %w", err)
			}
			return nil
		},
	})
	if err != nil {
		g.abort()
		return nil, err
	}
	g.WebSocketURL, g.SSEURL, g.GRPCAddr = g.listener.WebSocketURL, g.listener.SSEURL, g.listener.GRPCAddr
	if cfg.DiagAddr != "" {
		var opts []diag.Option
		if cfg.DiagAllowRemote {
			opts = append(opts, diag.AllowRemote())
		}
		if g.diag, err = diag.Start(cfg.DiagAddr, opts...); err != nil {
			g.abort()
			return nil, fmt.Errorf("start diagnostics: %w", err)
		}
		g.DiagAddr = g.diag.Addr()
	}
	logger.Info("gateway started", "websocket", g.WebSocketURL, "sse", g.SSEURL, "grpc", g.GRPCAddr, "workers", cfg.Workers)
	return g, nil
}

func openPool(ctx context.Context, url string, conns int) (*sql.DB, error) {
	db := obs.OpenSQL(url, obs.Providers{})
	db.SetMaxOpenConns(conns)
	db.SetConnMaxLifetime(time.Hour)
	pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := db.PingContext(pctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("cannot connect: %w", err)
	}
	return db, nil
}

// preflight refuses to start where the gateway would run unsafely or not at all,
// and says why in words a person can act on.
func (g *Gateway) preflight(ctx context.Context, cfg Config) error {
	if err := checkRole(ctx, sqlQuerier{g.appDB}, "application", cfg.AllowUnsafeDatabaseRole); err != nil {
		return err
	}
	if g.dataPool != nil {
		q := poolQuerier{g.dataPool}
		if err := checkRole(ctx, q, "data", cfg.AllowUnsafeDatabaseRole); err != nil {
			return err
		}
		if err := checkDataSchema(ctx, q); err != nil {
			return err
		}
		if err := checkDataVersion(ctx, q); err != nil {
			return err
		}
	}
	var recorded bool
	if err := g.appDB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM robotelos_schema_migrations WHERE version = $1)`, RequiredSchemaVersion).Scan(&recorded); err != nil {
		return fmt.Errorf("the database has no migration record (%w): run the migration command first (cmd/robotelos-migrate)", err)
	}
	if !recorded {
		return fmt.Errorf("the database has not recorded the engine migration %s that the gateway needs: run the migration command first (cmd/robotelos-migrate)", RequiredSchemaVersion)
	}
	return nil
}

// abort releases what a failed Start built so far, through the same ordered stop as Close, which skips the parts
// that were never built. The error of Start is the one returned: a close error is dropped, and a close that does not end
// in time is logged by name.
func (g *Gateway) abort() {
	_ = g.Close()
}

// Close stops the listeners, lets running agent turns stop (their leases expire
// and another process continues them), and closes the database, in three ordered
// groups: the first under ROBOTELOS_GATEWAY_SHUTDOWN_SERVER_TIMEOUT, the others
// under ROBOTELOS_GATEWAY_SHUTDOWN_CLOSE_TIMEOUT counted from its end (see
// stop). A close that does not end in time is logged by name, left behind and
// returned as an error. Parts that were never built are skipped.
func (g *Gateway) Close() error {
	logger := g.logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	s, closeErrs := g.stop()
	err := s.run(logger)
	return errors.Join(err, closeErrs.join())
}

// Run starts the gateway and runs until ctx ends, then shuts down.
func Run(ctx context.Context, cfg Config, logger *slog.Logger) error {
	g, err := Start(ctx, cfg, logger)
	if err != nil {
		return err
	}
	<-ctx.Done()
	logger.Info("gateway draining")
	sctx, cancel := context.WithTimeout(context.Background(), effectiveDrain(cfg.ShutdownTimeout))
	defer cancel()
	return g.Shutdown(sctx)
}

// Shutdown drains the gateway (readiness off, new connections refused, open
// streams ended so clients reconnect elsewhere), waits for requests in flight
// until ctx ends, then stops the workers and closes the database.
func (g *Gateway) Shutdown(ctx context.Context) error {
	var err error
	if g.listener != nil {
		err = g.listener.Shutdown(ctx)
	}
	return errors.Join(err, g.Close())
}

func (cfg Config) sseRouting() (*httpsse.ReplicaRouting, error) {
	if cfg.SSEOwner == "" && cfg.SSEPeerDomain == "" {
		return nil, nil
	}
	_, rawPort, err := net.SplitHostPort(cfg.HTTPAddr)
	if err != nil {
		return nil, fmt.Errorf("SSE routing requires a fixed HTTP listen port: %w", err)
	}
	port, err := strconv.ParseUint(rawPort, 10, 16)
	if err != nil {
		return nil, fmt.Errorf("SSE routing requires a numeric HTTP listen port: %w", err)
	}
	return httpsse.NewReplicaRouting(cfg.SSEOwner, cfg.SSEPeerDomain, uint16(port))
}
