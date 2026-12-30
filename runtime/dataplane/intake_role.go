// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dataplane

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/internal/pgdsn"
	"github.com/robotelos/robotelos/internal/serviceconfig"
	"github.com/robotelos/robotelos/runtime/dataplane/fleetsecrets"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/intake"
	"github.com/robotelos/robotelos/runtime/internal/domain/intakegrant"
	"github.com/robotelos/robotelos/runtime/internal/domain/jwks"
)

// The environment variables of the intake role (docs/architecture/design-secrets.md, section 4; deploy/gateway/README.md).
const (
	envIntakeJWKSURL    = "ROBOTELOS_INTAKE_JWKS_URL"
	envIntakeFleetID    = "ROBOTELOS_INTAKE_FLEET_ID"
	envIntakeFleetClass = "ROBOTELOS_INTAKE_FLEET_CLASS"
	envIntakeDB         = "ROBOTELOS_INTAKE_DATABASE_URL"
	envIntakeKeyFile    = "ROBOTELOS_INTAKE_KEY_FILE"
	envIntakeIssuer     = "ROBOTELOS_INTAKE_ISSUER"
	envIntakeAddr       = "ROBOTELOS_INTAKE_ADDR"
	// envProcessEnvironment is the process's environment (development, test, production), not the secret environment of a grant.
	envProcessEnvironment = "ROBOTELOS_ENVIRONMENT"
)

// IntakePath is the route of the intake.
const IntakePath = "/v1/intake"

// IntakeConfig configures the intake role.
type IntakeConfig struct {
	// JWKSURL is where the control plane publishes its keys (an absolute http or https URL).
	JWKSURL string
	// FleetID is this fleet; a grant is accepted only for it.
	FleetID string
	// FleetClass is prod (serves environment prod) or nonprod (serves dev and stg).
	FleetClass string
	// DatabaseURL connects as a login that is a member of robotelos_secret_intake and nothing more. The pool must never be an owner or
	// a superuser: row-level security would not apply to it. The role has INSERT only on fleet_secret_versions.
	DatabaseURL string
	// Issuer is the issuer the control plane writes into a grant.
	Issuer string
	// Addr is the listener's address, host:port.
	Addr string
	// Keys wraps the data keys of the stored versions. Only the development file provider exists today.
	Keys fleetsecrets.KeyProvider
}

// LoadIntakeConfig reads the intake role's configuration. Every problem is named at once.
func LoadIntakeConfig(getenv func(string) string) (IntakeConfig, error) {
	return serviceconfig.Load("ROBOTELOS_INTAKE_", getenv, os.ReadFile, loadIntakeConfig)
}

func loadIntakeConfig(getenv func(string) string) (IntakeConfig, error) {
	var problems []string
	get := func(key string) string { return strings.TrimSpace(getenv(key)) }
	cfg := IntakeConfig{
		JWKSURL: get(envIntakeJWKSURL), FleetID: get(envIntakeFleetID), FleetClass: get(envIntakeFleetClass),
		DatabaseURL: get(envIntakeDB), Issuer: get(envIntakeIssuer), Addr: get(envIntakeAddr),
	}
	if u, err := url.Parse(cfg.JWKSURL); cfg.JWKSURL == "" || err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		problems = append(problems, envIntakeJWKSURL+" is required: the control plane's JWKS as an absolute http or https URL")
	}
	if id, err := uuid.Parse(cfg.FleetID); err != nil || len(cfg.FleetID) != 36 || id.String() != strings.ToLower(cfg.FleetID) {
		problems = append(problems, envIntakeFleetID+" is required: this fleet's id, a UUID")
	}
	if cfg.FleetClass != intake.ClassProd && cfg.FleetClass != intake.ClassNonprod {
		problems = append(problems, envIntakeFleetClass+" is required: "+intake.ClassProd+" or "+intake.ClassNonprod)
	}
	if cfg.DatabaseURL == "" {
		problems = append(problems, envIntakeDB+" is required (a login that is a member of robotelos_secret_intake)")
	} else if _, err := pgxpool.ParseConfig(cfg.DatabaseURL); err != nil {
		// The parse error is not shown: a URL holds a password.
		problems = append(problems, envIntakeDB+" is not a valid PostgreSQL URL")
	} else if bounded, err := pgdsn.DSNFromEnv(getenv, cfg.DatabaseURL); err != nil {
		// Every pool carries the process lock wait bound (ROBOTELOS_DB_LOCK_TIMEOUT), like the other roles.
		problems = append(problems, err.Error())
	} else {
		cfg.DatabaseURL = bounded
	}
	if cfg.Issuer == "" {
		problems = append(problems, envIntakeIssuer+" is required: the issuer of the control plane's grants")
	}
	if _, _, err := net.SplitHostPort(cfg.Addr); err != nil {
		problems = append(problems, envIntakeAddr+" is required: the listener address as host:port")
	}
	if keyFile := get(envIntakeKeyFile); keyFile == "" {
		problems = append(problems, envIntakeKeyFile+" is required: the master key file of the file key provider")
	} else if kp, err := fleetsecrets.NewFileKeyProvider(keyFile, get(envProcessEnvironment)); err != nil {
		// The file provider is for development: its message names ROBOTELOS_ENVIRONMENT when that is the problem.
		problems = append(problems, envIntakeKeyFile+": "+err.Error())
	} else {
		cfg.Keys = kp
	}
	if len(problems) > 0 {
		return IntakeConfig{}, errors.New("intake role: " + strings.Join(problems, "; "))
	}
	return cfg, nil
}

// newIntakeServer sets every limit of the listener: a slow or large request must not hold the intake.
func newIntakeServer(h http.Handler) *http.Server {
	return &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       time.Minute,
		MaxHeaderBytes:    16 << 10,
	}
}

// serveIntake serves h at IntakePath on ln until ctx ends, then stops gracefully and waits for requests in flight.
func serveIntake(ctx context.Context, ln net.Listener, h http.Handler, logger *slog.Logger) error {
	mux := http.NewServeMux()
	mux.Handle(IntakePath, h)
	srv := newIntakeServer(mux)
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	select {
	case err := <-errc:
		_ = ln.Close()
		return fmt.Errorf("serve the intake: %w", err)
	case <-ctx.Done():
	}
	// A write in flight is not tied to its client and ends within the handler's timeout, which the grace period exceeds.
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(sctx); err != nil {
		logger.Warn("the intake did not stop cleanly", "error", err)
		_ = srv.Close()
	}
	_ = ln.Close()
	if err := <-errc; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve the intake: %w", err)
	}
	return nil
}

// checkIntakeRole refuses a pool whose login would not be held by the database to the intake's one right: INSERT on
// fleet_secret_versions, under row-level security, and SELECT (nothing else) on fleet_secret_revocations. It looks at session_user (who logged in) and at current_user (who the
// statements run as, which a SET ROLE can change): neither may be a superuser or bypass row-level security, and both may insert
// and nothing else on the versions. The message names the problem and never the URL, the password or a role.
func checkIntakeRole(ctx context.Context, pool *pgxpool.Pool) error {
	var super, bypass bool
	if err := pool.QueryRow(ctx, `SELECT COALESCE(bool_or(rolsuper), true), COALESCE(bool_or(rolbypassrls), true)
		FROM pg_roles WHERE rolname IN (session_user, current_user)`).Scan(&super, &bypass); err != nil {
		return errors.New("intake database: cannot read the role of the login")
	}
	if super {
		return errors.New("intake database: the login is a superuser; use a login that is a member of robotelos_secret_intake")
	}
	if bypass {
		return errors.New("intake database: the login bypasses row-level security; use a login that is a member of robotelos_secret_intake")
	}
	for _, who := range []string{"session_user", "current_user"} {
		var insert, selectp, update, del bool
		if err := pool.QueryRow(ctx, fmt.Sprintf(`SELECT has_table_privilege(%[1]s, 'fleet_secret_versions', 'INSERT'),
			has_table_privilege(%[1]s, 'fleet_secret_versions', 'SELECT'), has_table_privilege(%[1]s, 'fleet_secret_versions', 'UPDATE'),
			has_table_privilege(%[1]s, 'fleet_secret_versions', 'DELETE')`, who)).Scan(&insert, &selectp, &update, &del); err != nil {
			return errors.New("intake database: cannot read the privileges on fleet_secret_versions (is the data schema migrated and on the search path?)")
		}
		if !insert {
			return errors.New("intake database: the login cannot INSERT into fleet_secret_versions")
		}
		if selectp || update || del {
			return errors.New("intake database: the login can SELECT, UPDATE or DELETE fleet_secret_versions; the intake may only INSERT")
		}
		var rsel, rins, rupd, rdel bool
		if err := pool.QueryRow(ctx, fmt.Sprintf(`SELECT has_table_privilege(%[1]s, 'fleet_secret_revocations', 'SELECT'),
			has_table_privilege(%[1]s, 'fleet_secret_revocations', 'INSERT'), has_table_privilege(%[1]s, 'fleet_secret_revocations', 'UPDATE'),
			has_table_privilege(%[1]s, 'fleet_secret_revocations', 'DELETE')`, who)).Scan(&rsel, &rins, &rupd, &rdel); err != nil {
			return errors.New("intake database: cannot read the privileges on fleet_secret_revocations (is the data schema migrated and on the search path?)")
		}
		if !rsel {
			return errors.New("intake database: the login cannot SELECT fleet_secret_revocations; the intake reads the revocations before it writes")
		}
		if rins || rupd || rdel {
			return errors.New("intake database: the login can INSERT, UPDATE or DELETE fleet_secret_revocations; the intake may only SELECT there")
		}
	}
	return nil
}

// buildIntake opens the pool of the intake login, checks the login, and builds the handler. The returned function closes the pool.
// fetchOpts configure the key fetcher (the tests shorten its refresh gap).
func buildIntake(ctx context.Context, cfg IntakeConfig, logger *slog.Logger, fetchOpts ...jwks.FetcherOption) (http.Handler, func(), error) {
	poolCfg, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		return nil, nil, errors.New("intake database: the URL is not valid")
	}
	poolCfg.MaxConns = 4
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, nil, fmt.Errorf("intake database: %w", err)
	}
	pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := pool.Ping(pctx); err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("intake database: cannot connect: %w", err)
	}
	if err := checkIntakeRole(pctx, pool); err != nil {
		pool.Close()
		return nil, nil, err
	}
	store, err := fleetsecrets.NewStore(pool, cfg.Keys)
	if err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("intake store: %w", err)
	}
	fetcher, err := jwks.NewFetcher(cfg.JWKSURL, fetchOpts...)
	if err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("intake keys: %w", err)
	}
	verifier, err := intakegrant.NewVerifier(fetcher.Keys, cfg.FleetID, intakegrant.WithIssuer(cfg.Issuer), intakegrant.WithRefresh(fetcher.Refresh))
	if err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("intake verifier: %w", err)
	}
	handler, err := intake.New(verifier, store, cfg.FleetClass, logger)
	if err != nil {
		pool.Close()
		return nil, nil, err
	}
	return handler, pool.Close, nil
}

// runIntake is the intake role: it builds the handler over the intake login and serves until ctx ends.
func runIntake(ctx context.Context, cfg IntakeConfig, logger *slog.Logger) error {
	handler, closePool, err := buildIntake(ctx, cfg, logger)
	if err != nil {
		return err
	}
	defer closePool()
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.Addr)
	if err != nil {
		return fmt.Errorf("listen for the intake on %s: %w", cfg.Addr, err)
	}
	logger.Info("intake listening", "address", ln.Addr().String(), "fleet_class", cfg.FleetClass)
	return serveIntake(ctx, ln, handler, logger)
}
