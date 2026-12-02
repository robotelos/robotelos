// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/diag"
	"github.com/robotelos/robotelos/protocol/server/serve"
	"github.com/robotelos/robotelos/runtime/internal/conversations/postgres"
	"github.com/robotelos/robotelos/runtime/internal/obs"
)

// Gateway is a running gateway.
type Gateway struct {
	// Addresses the listeners bound to (useful when the configuration says ":0").
	WebSocketURL string
	SSEURL       string
	GRPCAddr     string
	// DiagAddr is where the profiler listens, empty when it is off.
	DiagAddr string

	logger   *slog.Logger
	appDB    *sql.DB
	workerDB *sql.DB
	store    *postgres.Store
	server   *server.Server
	bus      *postgres.Bus
	notifier *postgres.Listener
	listener *serve.Listener
	diag     *diag.Listener
}

// Start connects to the database, checks that it is safe to run on, and starts
// the listeners and the agent workers. It returns once they are up.
func Start(ctx context.Context, cfg Config, logger *slog.Logger) (*Gateway, error) {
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
	if err := g.preflight(ctx, cfg); err != nil {
		g.closePools()
		return nil, err
	}

	g.notifier = postgres.NewListener(cfg.DatabaseURL)
	g.store = postgres.New(appDB, cfg.devStore.storeOptions(logger,
		postgres.WithWorkerDB(workerDB),
		postgres.WithListener(g.notifier),
	)...)
	// Live frames (progress) reach clients on every gateway process: who listens is kept in
	// robotelos_presence, and frames travel over PostgreSQL NOTIFY.
	g.bus = postgres.NewBus(appDB, "", postgres.WithBusListener(g.notifier))
	specs, err := agents(ctx, cfg, g.store, appDB, logger)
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
		Agents: specs,
	})
	if err != nil {
		_ = g.bus.Close()
		_ = g.store.Close()
		g.notifier.Close()
		g.closePools()
		return nil, err
	}
	var middleware func(http.Handler) http.Handler
	if cfg.Inspect {
		middleware = inspectRoute(appDB, authn, inspectionIDs(cfg))
	}
	g.listener, err = serve.Start(g.server, serve.Config{
		Middleware: middleware,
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
	var user string
	var super, bypass bool
	err := g.appDB.QueryRowContext(ctx,
		`SELECT current_user, r.rolsuper, r.rolbypassrls FROM pg_roles r WHERE r.rolname = current_user`).Scan(&user, &super, &bypass)
	if err != nil {
		return fmt.Errorf("check the application role: %w", err)
	}
	if (super || bypass) && !cfg.AllowUnsafeDatabaseRole {
		return fmt.Errorf("the database role %q bypasses row level security (superuser: %v, bypassrls: %v), so tenants are not separated; "+
			"connect as a member of robotelos_app instead (see db/README.md), or set ROBOTELOS_GATEWAY_ALLOW_UNSAFE_DATABASE_ROLE=true for a local experiment", user, super, bypass)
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
	_ = g.appDB.Close()
	_ = g.workerDB.Close()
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
