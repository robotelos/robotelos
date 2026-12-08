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
	g := &Gateway{logger: logger, appDB: appDB, workerDB: workerDB}
	if cfg.DataDatabaseURL != "" {
		// Fails closed, like the application database: a gateway told to serve released agents that cannot
		// reach their data does not start.
		if g.dataPool, err = openDataPool(ctx, cfg.DataDatabaseURL, cfg.MaxConns); err != nil {
			g.closePools()
			return nil, fmt.Errorf("data database: %w", err)
		}
	}
	if err := g.preflight(ctx, cfg); err != nil {
		g.closePools()
		return nil, err
	}
	// The usage of every model call of a turn is written to the application database (ADR 0041). A gateway that
	// cannot reach it does not start, like the other pools.
	if g.usagePool, err = openDataPool(ctx, cfg.DatabaseURL, 4); err != nil {
		g.closePools()
		return nil, fmt.Errorf("usage database: %w", err)
	}
	usageWriter, err := usagestore.NewWriter(g.usagePool)
	if err != nil {
		g.closePools()
		return nil, err
	}
	cfg.Models.Usage = usagerecord.New(usageWriter, cfg.Models.Telemetry, logger, cfg.Environment)
	// The hard stop (ADR 0041, S6): the gate refuses a model call of an account or member the control plane named, from a state
	// the fleet agent keeps in this database. It fails open when the state is missing or old.
	limitsReader, err := usagestore.NewLimitsReader(g.usagePool)
	if err != nil {
		g.closePools()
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
		_ = g.bus.Close()
		_ = g.store.Close()
		g.notifier.Close()
		g.closePools()
		return nil, err
	}
	resolve, err := releaseResolver(cfg, g.dataPool, ms, g.store, logger)
	if err != nil {
		_ = g.bus.Close()
		_ = g.store.Close()
		g.notifier.Close()
		g.closePools()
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
		Agents: specs, Resolve: resolve,
		// Every turn here runs an agent for its account. A playground or evaluation run is told apart when the
		// origin map of the plan (U0.11) is done; until then the class is the production one.
		TrafficClass: func(*store.Turn) string { return usage.ClassLive },
	})
	if err != nil {
		_ = g.bus.Close()
		_ = g.store.Close()
		g.notifier.Close()
		g.closePools()
		return nil, err
	}
	var inspect, a2a func(http.Handler) http.Handler
	if cfg.Inspect {
		inspect = inspectRoute(appDB, authn, inspectionIDs(cfg))
	}
	if cfg.A2A {
		if a2a, err = a2aRoute(cfg, g.dataPool, authn, logger); err != nil {
			g.server.Close()
			_ = g.bus.Close()
			_ = g.store.Close()
			g.notifier.Close()
			g.closePools()
			return nil, err
		}
	}
	middleware := chain(inspect, a2a)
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
		g.server.Close()
		_ = g.bus.Close()
		_ = g.store.Close()
		g.notifier.Close()
		g.closePools()
		return nil, err
	}
	g.WebSocketURL, g.SSEURL, g.GRPCAddr = g.listener.WebSocketURL, g.listener.SSEURL, g.listener.GRPCAddr
	if cfg.DiagAddr != "" {
		var opts []diag.Option
		if cfg.DiagAllowRemote {
			opts = append(opts, diag.AllowRemote())
		}
		if g.diag, err = diag.Start(cfg.DiagAddr, opts...); err != nil {
			_ = g.listener.Close()
			g.server.Close()
			_ = g.bus.Close()
			_ = g.store.Close()
			g.notifier.Close()
			g.closePools()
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
	}
	var version sql.NullString
	if err := g.appDB.QueryRowContext(ctx, `SELECT max(version) FROM robotelos_schema_migrations`).Scan(&version); err != nil {
		return fmt.Errorf("the database has no migration record (%w): run the migration command first (runtime/cmd/migrate)", err)
	}
	if !version.Valid || version.String < RequiredSchemaVersion {
		return fmt.Errorf("the database schema is at version %q but the gateway needs %s: run the migration command first (runtime/cmd/migrate)", version.String, RequiredSchemaVersion)
	}
	return nil
}

func (g *Gateway) closePools() {
	if g.stopGate != nil {
		g.stopGate()
	}
	_ = g.appDB.Close()
	_ = g.workerDB.Close()
	if g.dataPool != nil {
		g.dataPool.Close()
	}
	if g.usagePool != nil {
		g.usagePool.Close()
	}
}

// Close stops the listeners, lets running agent turns stop (their leases expire
// and another process continues them), and closes the database.
func (g *Gateway) Close() error {
	var errs []error
	if g.diag != nil {
		errs = append(errs, g.diag.Close())
	}
	errs = append(errs, g.listener.Close())
	g.server.Close()
	_ = g.bus.Close()
	errs = append(errs, g.store.Close())
	g.notifier.Close()
	g.closePools()
	return errors.Join(errs...)
}

// Run starts the gateway and runs until ctx ends, then shuts down.
func Run(ctx context.Context, cfg Config, logger *slog.Logger) error {
	g, err := Start(ctx, cfg, logger)
	if err != nil {
		return err
	}
	<-ctx.Done()
	logger.Info("gateway draining")
	timeout := cfg.ShutdownTimeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	sctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return g.Shutdown(sctx)
}

// Shutdown drains the gateway (readiness off, new connections refused, open
// streams ended so clients reconnect elsewhere), waits for requests in flight
// until ctx ends, then stops the workers and closes the database.
func (g *Gateway) Shutdown(ctx context.Context) error {
	err := g.listener.Shutdown(ctx)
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
