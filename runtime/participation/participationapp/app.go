// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationapp

import (
	"context"
	cryptorand "crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf8"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"

	"github.com/robotelos/robotelos/internal/version"
	"github.com/robotelos/robotelos/otelsetup"
	"github.com/robotelos/robotelos/runtime/dataplane/participationstore"
	"github.com/robotelos/robotelos/runtime/internal/obs"
	"github.com/robotelos/robotelos/runtime/participation/participationmetrics"
	"github.com/robotelos/robotelos/voice/asterisk"
)

const (
	// startLimit bounds the first answer of both databases and the proof of the two logins together.
	startLimit = 10 * time.Second
	// healthShutdown bounds the wait for a health request that is being answered at the end.
	healthShutdown = 2 * time.Second
	// telemetryFlush bounds the last flush of the telemetry.
	telemetryFlush = 5 * time.Second
	// longestOwner is the most characters of an owner name that the sweep accepts (SweepConfig adds a suffix to 128).
	longestOwner = 101
)

// Execute runs the process until SIGTERM or an interrupt and returns the exit status.
func Execute() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	tel, err := otelsetup.Setup(ctx, otelsetup.Config{ServiceName: "robotelos-participation", ServiceVersion: version.Get().Version})
	if err != nil {
		slog.New(slog.NewJSONHandler(os.Stdout, nil)).Error("telemetry cannot start", "error", err)
		return 2
	}
	meter := otel.GetMeterProvider()
	code := run(ctx, environment{
		getenv: os.Getenv, openDB: sqlOpener(meter), listen: listenHealth, prove: participationstore.ProveLogins,
		hostname: os.Hostname, meter: meter, log: tel.Logger,
	})
	// Flush last, so the final lines of the stop are delivered.
	flush, cancel := context.WithTimeout(context.Background(), telemetryFlush)
	defer cancel()
	_ = tel.Shutdown(flush)
	return code
}

// environment is what the process takes from outside. Tests replace the parts.
type environment struct {
	getenv func(string) string
	// openDB returns a pool that connects to nothing yet, with at most conns connections, all of them kept.
	openDB   func(url string, conns int) *sql.DB
	listen   func(address string) (net.Listener, error)
	prove    func(ctx context.Context, store *participationstore.Store, finder *participationstore.Finder) error
	hostname func() (string, error)
	meter    metric.MeterProvider
	log      *slog.Logger
}

func sqlOpener(meter metric.MeterProvider) func(string, int) *sql.DB {
	return func(url string, conns int) *sql.DB {
		db := obs.OpenSQL(url, obs.Providers{Meter: meter})
		db.SetMaxOpenConns(conns)
		db.SetMaxIdleConns(conns)        // a pool that closes idle connections would connect again for each look
		db.SetConnMaxLifetime(time.Hour) // as the pools of the data plane: a connection is renewed, so a changed server or proxy is met
		return db
	}
}

func listenHealth(address string) (net.Listener, error) {
	listener, err := net.Listen("tcp", address) //nolint:noctx // opened once at the start
	if err != nil {
		return nil, fmt.Errorf("open the health address: %w", err)
	}
	return listener, nil
}

// run returns the exit status (ADR 0045). 0: after a signal, also during the start. 2: invalid settings. 1: everything from the proof of
// the logins on, an occupied health address, and a part that ends early. A telemetry that cannot start is 2 in Execute.
func run(ctx context.Context, env environment) int {
	env.log.Info("participation process starting", version.Attrs()...)
	cfg, problems := loadConfig(env.getenv)
	if len(problems) > 0 {
		env.log.Error("the settings are invalid", "problems", problems)
		return 2
	}
	p, err := build(cfg, env)
	if err != nil {
		env.log.Error("the participation process cannot be built", "error", err)
		if errors.Is(err, participationstore.ErrInvalid) {
			return 2
		}
		return 1
	}
	defer p.close(env.log)
	return serve(ctx, cfg, env, p)
}

// process is what runs: two pools that are not connected yet, the store and the finder on them, and the upkeep.
type process struct {
	callsDB, sweeperDB *sql.DB
	store              *participationstore.Store
	finder             *participationstore.Finder
	upkeep             *upkeep
}

// build makes everything that a setting can refuse, before any socket to a database or to the media server is opened.
func build(cfg config, env environment) (*process, error) {
	// The sweep claims and renews through the calls pool. Each visit can use one connection for a request and one for the renewal at
	// the same time, and at most SWEEP_PARALLEL visits run, so the pool has twice that: a renewal never waits for a request of
	// another visit. The finder serves three readers that can run together: the look of the sweep (Stranded), the look of the search
	// (InUse) and the gauges (Open). The search writes nothing, so its parallelism needs no connection of the calls pool.
	p := &process{
		callsDB:   env.openDB(cfg.databaseURL, 2*cfg.sweepParallel),
		sweeperDB: env.openDB(cfg.sweeperURL, 3),
	}
	closing := true
	defer func() {
		if closing {
			p.close(env.log)
		}
	}()
	var err error
	if p.store, err = participationstore.New(p.callsDB, cfg.timing); err != nil {
		return nil, fmt.Errorf("the store: %w", err)
	}
	if p.finder, err = participationstore.NewFinder(p.sweeperDB); err != nil {
		return nil, fmt.Errorf("the finder: %w", err)
	}
	// The name of the Stasis application is not a setting: the upkeep lists and removes channels, which needs no application.
	media, err := asterisk.New(cfg.ariURL, cfg.ariUser, cfg.ariPassword, processName(cfg.installation))
	if err != nil {
		return nil, fmt.Errorf("the media server: %w", err)
	}
	metrics, err := participationmetrics.New(env.meter)
	if err != nil {
		return nil, fmt.Errorf("the metrics: %w", err)
	}
	host, err := env.hostname()
	if err != nil {
		host = "" // the owner name then has only its random part
	}
	p.upkeep, err = newUpkeep(upkeepParts{
		cfg: cfg, owner: ownerName(host), store: p.store, finder: p.finder, media: media, metrics: metrics, log: env.log,
	})
	if err != nil {
		return nil, err
	}
	closing = false
	return p, nil
}

func (p *process) close(log *slog.Logger) {
	for name, db := range map[string]*sql.DB{"calls": p.callsDB, "sweeper": p.sweeperDB} {
		if db == nil {
			continue
		}
		if err := db.Close(); err != nil {
			log.Warn("a database pool did not close cleanly", "pool", name, "error", err)
		}
	}
}

// processName is a name for this process that the media server client accepts: robotelos-installation-random.
func processName(installation string) string {
	var random [4]byte
	_, _ = cryptorand.Read(random[:]) // it never returns an error since Go 1.24
	return "robotelos-" + installation + "-" + hex.EncodeToString(random[:])
}

// ownerName is what an operator sees as the owner of a call: the host name, cut to what the sweep accepts.
func ownerName(host string) string {
	host = strings.ToValidUTF8(strings.TrimSpace(host), "")
	host = strings.ReplaceAll(host, "\x00", "")
	if host == "" {
		return "robotelos-participation"
	}
	if utf8.RuneCountInString(host) > longestOwner {
		return string([]rune(host)[:longestOwner])
	}
	return host
}

// start asks both databases once and proves the two logins. Nothing else may run before it has succeeded.
func (p *process) start(ctx context.Context, env environment) error {
	for name, db := range map[string]*sql.DB{"calls": p.callsDB, "sweeper": p.sweeperDB} {
		if err := db.PingContext(ctx); err != nil {
			return fmt.Errorf("the database of the %s login does not answer: %w", name, err)
		}
	}
	if err := env.prove(ctx, p.store, p.finder); err != nil {
		return fmt.Errorf("the logins are not proved: %w", err)
	}
	return nil
}

// serve opens the health address first, proves the logins, runs the upkeep until ctx ends or a part fails, and stops in this order:
// readiness goes away, the upkeep ends and unregisters the gauges, the health server stops. The caller closes the pools.
func serve(ctx context.Context, cfg config, env environment, p *process) int {
	listener, err := env.listen(cfg.healthListen)
	if err != nil {
		return failed(ctx, env.log, "the health address cannot be opened", err)
	}
	var ready atomic.Bool
	web := &http.Server{
		Handler: routes(&ready), ReadHeaderTimeout: 5 * time.Second, ErrorLog: slog.NewLogLogger(env.log.Handler(), slog.LevelWarn),
	}
	// The upkeep does not end with the signal at once: readiness goes away first.
	upkeepCtx, endUpkeep := context.WithCancel(context.WithoutCancel(ctx))
	defer endUpkeep()
	var webFailure error // written before webEnded is closed
	webEnded := make(chan struct{})
	go func() {
		defer close(webEnded)
		if err := web.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
			webFailure = fmt.Errorf("the health address failed: %w", err)
			ready.Store(false) // the process is on its way down: no new traffic
			endUpkeep()
		}
	}()
	stopWeb := func() {
		ready.Store(false)
		bounded, cancel := context.WithTimeout(context.WithoutCancel(ctx), healthShutdown)
		defer cancel()
		if err := web.Shutdown(bounded); err != nil {
			_ = web.Close()
		}
		<-webEnded
	}

	proof, cancel := context.WithTimeout(ctx, startLimit)
	err = p.start(proof, env)
	cancel()
	if err != nil || upkeepCtx.Err() != nil {
		stopWeb()
		if err == nil {
			err = webFailure
		}
		return failed(ctx, env.log, "the process cannot start", err)
	}

	// A part that ends early takes readiness away at once, before the other parts have stopped, which can take a while.
	p.upkeep.early = func() { ready.Store(false) }
	ready.Store(true)
	env.log.Info("participation process ready")
	signalled := make(chan struct{})
	stopAfter := context.AfterFunc(ctx, func() {
		defer close(signalled)
		ready.Store(false)
		endUpkeep()
	})
	err = p.upkeep.run(upkeepCtx)
	if !stopAfter() {
		<-signalled
	}
	stopWeb()
	if err = errors.Join(err, webFailure); err != nil {
		env.log.Error("the participation process stopped", "error", err)
		return 1
	}
	env.log.Info("participation process stopped")
	return 0
}

// failed logs an error that ends the start and returns 0 when a signal caused it, else 1.
func failed(ctx context.Context, log *slog.Logger, what string, err error) int {
	if ctx.Err() != nil {
		log.Info("participation process stopped during the start")
		return 0
	}
	log.Error(what, "error", err)
	return 1
}

func routes(ready *atomic.Bool) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		if !ready.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	return mux
}
