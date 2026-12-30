// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dataplane

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // registers the pgx driver

	"github.com/robotelos/robotelos/internal/netaddr"
	"github.com/robotelos/robotelos/internal/pgdsn"
	"github.com/robotelos/robotelos/internal/serviceconfig"
	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/diag"
	convstore "github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/agentauthoring"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/platform"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/research"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/reservation"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilityrules"
	"github.com/robotelos/robotelos/runtime/dataplane/compose"
	"github.com/robotelos/robotelos/runtime/dataplane/conversations/postgres"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/gateway"
	"github.com/robotelos/robotelos/runtime/dataplane/mcpegress"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
	"github.com/robotelos/robotelos/runtime/dataplane/notify"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
	"github.com/robotelos/robotelos/runtime/dataplane/terms"
	"github.com/robotelos/robotelos/runtime/dataplane/usagegate"
	"github.com/robotelos/robotelos/runtime/dataplane/usagerecord"
	"github.com/robotelos/robotelos/runtime/internal/domain/delegation"
	"github.com/robotelos/robotelos/runtime/internal/obs"
	"github.com/robotelos/robotelos/runtime/internal/platform/shutdown"
	"github.com/robotelos/robotelos/usagestore"
)

// The environment variables of the engine role (docs/architecture/engine-and-harness.md).
const (
	envEngineDB    = "ROBOTELOS_ENGINE_DATABASE_URL"
	envEngineAppDB = "ROBOTELOS_ENGINE_APP_DATABASE_URL"
	envEngineOwner = "ROBOTELOS_ENGINE_OWNER"
	envEngineZone  = "ROBOTELOS_ENGINE_ZONE"
	// envEngineEnvironment is the environment the process serves (local, dev, stg or prod): it is stamped on the usage rows and
	// selects the releases the engine serves. With MCP targets it is required and must be dev: MCP calls are for development only
	// until credentials and admission are built (#470).
	envEngineEnvironment   = "ROBOTELOS_ENGINE_ENVIRONMENT"
	envEngineLease         = "ROBOTELOS_ENGINE_LEASE"
	envEnginePoll          = "ROBOTELOS_ENGINE_POLL"
	envEngineRestaurantURL = "ROBOTELOS_ENGINE_RESTAURANT_URL"
	envEngineTaxiURL       = "ROBOTELOS_ENGINE_TAXI_URL"
	// envEngineInputTTL is how long a question about a missing value of a plan waits for the person's answer, whatever it is about; zero
	// lets the engine work it out (engine/asklife.go). It holds for the installation, within the limit that an agent sets for itself.
	envEngineInputTTL = "ROBOTELOS_ENGINE_INPUT_TTL"
	// envEngineMaxModelCalls is the budget of model calls of one run (robotelos/robotelos#771); empty selects engine.DefaultMaxModelCalls.
	envEngineMaxModelCalls = "ROBOTELOS_ENGINE_MAX_MODEL_CALLS"
	// envEngineWorkers is how many runs the engine works on side by side (robotelos/robotelos#1054), 1 to maxEngineWorkers. Empty selects
	// defaultEngineWorkers, and 1 with a model server that the operator runs (Ollama): it answers one request at a time by default, and a
	// request that waits there uses up its timeout, while a run that waits in the database does not.
	envEngineWorkers = "ROBOTELOS_ENGINE_WORKERS"
	// The engine creates agent drafts for the person a run acts for, through the public Control API (ADR-MA-009). It needs the
	// address of the native gRPC listener and its own signing key, a PEM file; neither alone is accepted.
	envEngineControlAPIAddr    = "ROBOTELOS_ENGINE_CONTROLAPI_ADDR"
	envEngineDelegationKeyFile = "ROBOTELOS_ENGINE_DELEGATION_KEY_FILE"
	// envEngineDelegationKeyID names the key at a Control API that registers several engines, each with the accounts it may serve.
	envEngineDelegationKeyID = "ROBOTELOS_ENGINE_DELEGATION_KEY_ID"
	// envEngineTestCapabilities adds the capabilities that exist for tests to the catalog (test.hold).
	envEngineTestCapabilities = "ROBOTELOS_ENGINE_TEST_CAPABILITIES"
	// envEngineKeepThings keeps what a capability made as a thing with an identity (ADR 0059). Outside local and dev it needs
	// envThingsRetention (ADR 0066 decision 6).
	envEngineKeepThings = "ROBOTELOS_ENGINE_KEEP_THINGS"
	// envThingsRetention is how long a thing is kept after it is over. The retention command reads the same variable and deletes by
	// it; the engine only refuses to keep things outside local and dev without it.
	envThingsRetention = "ROBOTELOS_THINGS_RETENTION"
	// envEngineTrustReferences stores the earlier thing that the model picks for a new one without asking the person. It is off until the
	// model has met the bar of the measurement (robotelos-eval refer).
	envEngineTrustReferences = "ROBOTELOS_ENGINE_TRUST_REFERENCES"
	// envEngineTerms gives the question which earlier thing is meant the reviewed terms of its types (ADR 0062). It is off until the
	// measurement (robotelos-eval refer --terms) shows that the answers are no worse with them.
	envEngineTerms = "ROBOTELOS_ENGINE_TERMS"
	// envEngineDiagAddr is a loopback address for the Go profiler (pprof); empty switches it off.
	envEngineDiagAddr = "ROBOTELOS_ENGINE_DIAG_ADDR"
	// envEngineHTTPAddr is the address of the probes /healthz and /readyz; empty switches them off.
	envEngineHTTPAddr = "ROBOTELOS_ENGINE_HTTP_ADDR"
	// envEnginePassLimit is how long one pass of the work loop may run before /healthz fails.
	envEnginePassLimit = "ROBOTELOS_ENGINE_PASS_LIMIT"
	// envEngineNotifyChannels names the channels the notifier serves and the kind of adapter of each, comma separated, as
	// channel=kind (for example push=simulated,whatsapp=simulated). Unset, notifications are off. The only kind so far is simulated,
	// which reaches nobody and is for local and dev (robotelos/robotelos#595); real kinds come with robotelos/robotelos#862.
	envEngineNotifyChannels = "ROBOTELOS_ENGINE_NOTIFY_CHANNELS"
	// envEngineNotifyInterval is how often the notifier takes the notifications that are due; 5s by default, at least 50ms.
	envEngineNotifyInterval = "ROBOTELOS_ENGINE_NOTIFY_INTERVAL"
	// The outbound rules of MCP calls (package mcpegress): the origins the engine may call, the private ranges a connection may
	// reach, and whether plain http targets may be listed. Unset, no MCP server is called.
	envEngineMCPTargets         = "ROBOTELOS_ENGINE_MCP_TARGETS"
	envEngineMCPEgressAllow     = "ROBOTELOS_ENGINE_MCP_EGRESS_ALLOW"
	envEngineMCPEgressAllowHTTP = "ROBOTELOS_ENGINE_MCP_EGRESS_ALLOW_HTTP"
)

// The number of runs an engine works on side by side. Each has connections of its own (runEngine).
const (
	defaultEngineWorkers = 4
	maxEngineWorkers     = 32
)

// The default pass limit is passLimitModelCalls model calls of full length, and at least minPassLimit: one pass processes a whole run
// and can make many calls. defaultModelTimeout is the timeout of package models when none is configured.
const (
	minPassLimit        = 30 * time.Minute
	passLimitModelCalls = 10
	defaultModelTimeout = 2 * time.Minute
)

// EngineConfig configures the engine role: the engine of ADR 0002 with the goal path.
type EngineConfig struct {
	// DatabaseURL connects as robotelos_engine, which works across accounts under explicit policies.
	DatabaseURL string
	// AppDatabaseURL connects as robotelos_app: the report into the conversation is written the way
	// the gateway writes it, bound by row level security.
	AppDatabaseURL string
	Owner          string // names this process in the run row
	Zone           string // the IANA zone in which times are asked and answered
	// Environment (local, dev, stg or prod) is the environment this engine serves. It is stamped on the usage rows; empty states none.
	// With MCP targets it is dev.
	Environment   string
	Lease, Poll   time.Duration // how long a claim lasts without a heartbeat, how often to look
	Models        models.Config
	RestaurantURL string
	// TaxiURL is the remote provider of the taxi, like RestaurantURL of the table. A capability without a provider is not offered.
	TaxiURL string
	// Research configures web.search, offers.compare and restaurant.search (engine_research.go); without a source none is offered.
	Research ResearchConfig
	// InputTTL is how long a question waits for its answer; zero selects the engine's default.
	InputTTL time.Duration
	// MaxModelCalls is the budget of model calls of one run; zero selects the engine's default.
	MaxModelCalls int
	// Workers is how many runs the engine works on side by side; zero selects 1.
	Workers int
	// ControlAPIAddr and DelegationKey together switch agent authoring on: the agent.create_draft capability is offered and the
	// engine signs a short-lived delegation for the person of each run.
	ControlAPIAddr string
	DelegationKey  ed25519.PrivateKey
	// DelegationKeyID is the id of that key at a Control API that registers several engines; empty for a single-key Control API.
	DelegationKeyID string
	// TestCapabilities adds the capabilities for tests to the catalog and gives the engine their
	// providers. It is off in the product: a person's request can then never plan them.
	TestCapabilities bool
	// KeepThings keeps what a capability made as a thing with an identity (engine.Config.KeepThings); outside local and dev only with
	// a retention period for things.
	KeepThings bool
	// TrustReferences stores the model's pick of an earlier thing without asking (engine.Config.TrustReferences).
	TrustReferences bool
	// Terms gives the question for an earlier thing the terms of its types (engine.Config.Terms).
	Terms bool
	// NotifyChannels maps each channel the notifier serves to the kind of its adapter; none leaves notifications off.
	NotifyChannels map[string]string
	// NotifyInterval is how often the notifier takes the notifications that are due.
	NotifyInterval time.Duration
	// DiagAddr is the loopback address of the profiler and HTTPAddr the address of the probes; empty means no listener.
	DiagAddr, HTTPAddr string
	// PassLimit is how long a pass of the work loop may run before the engine reports itself unhealthy.
	PassLimit time.Duration
	// The shutdown bounds (engine_shutdown.go): ShutdownRun the in-flight pass after the stop signal, ShutdownRelease its
	// claim release, ShutdownHealth the health listener, ShutdownProgress the progress lines, ShutdownClose all closes after
	// them, ShutdownTelemetry the command's telemetry flush; zero selects the defaults. GracePeriod is the pod's termination
	// grace period the bounds were checked against.
	ShutdownRun, ShutdownRelease, ShutdownHealth, ShutdownProgress, ShutdownClose, ShutdownTelemetry, GracePeriod time.Duration
	// MCPEgress lists the MCP servers the engine may call; the zero value refuses every URL. With targets the engine
	// builds the MCP client, gated on every request by these rules, the connection lookup and the release checker
	// (robotelos/robotelos#470); without, none of that is built. Read at start, so that a bad setting stops the role.
	MCPEgress mcpegress.Rules
}

// LoadEngineConfig reads the engine role's configuration. Every problem is named at once, and
// a role without its database or its models does not start.
func LoadEngineConfig(getenv func(string) string) (EngineConfig, error) {
	return serviceconfig.Load("ROBOTELOS_ENGINE_", getenv, os.ReadFile, loadEngineConfig)
}

func loadEngineConfig(getenv func(string) string) (EngineConfig, error) {
	var problems []string
	cfg := EngineConfig{
		DatabaseURL:    strings.TrimSpace(getenv(envEngineDB)),
		AppDatabaseURL: strings.TrimSpace(getenv(envEngineAppDB)),
		Owner:          strings.TrimSpace(getenv(envEngineOwner)),
		Zone:           strings.TrimSpace(getenv(envEngineZone)),
		Environment:    strings.TrimSpace(getenv(envEngineEnvironment)),
		RestaurantURL:  strings.TrimRight(strings.TrimSpace(getenv(envEngineRestaurantURL)), "/"),
		TaxiURL:        strings.TrimRight(strings.TrimSpace(getenv(envEngineTaxiURL)), "/"),
	}
	if cfg.DatabaseURL == "" {
		problems = append(problems, envEngineDB+" is required (the robotelos_engine role)")
	}
	if cfg.AppDatabaseURL == "" {
		problems = append(problems, envEngineAppDB+" is required (the robotelos_app role, for the report into the conversation)")
	}
	for _, u := range []*string{&cfg.DatabaseURL, &cfg.AppDatabaseURL} {
		bounded, err := pgdsn.DSNFromEnv(getenv, *u)
		if err != nil {
			problems = append(problems, err.Error())
			break
		}
		*u = bounded
	}
	if cfg.Owner == "" {
		host, _ := os.Hostname()
		cfg.Owner = fmt.Sprintf("%s-%d", host, os.Getpid())
	}
	if cfg.Environment != "" && !protocol.ValidEnvironment(cfg.Environment) {
		problems = append(problems, envEngineEnvironment+" must be local, dev, stg or prod, not "+cfg.Environment)
	}
	if cfg.Zone == "" {
		cfg.Zone = "UTC"
	}
	if _, err := time.LoadLocation(cfg.Zone); err != nil {
		problems = append(problems, envEngineZone+" must be an IANA time zone such as Europe/Berlin")
	}
	duration := func(key string, def time.Duration) time.Duration {
		v := strings.TrimSpace(getenv(key))
		if v == "" {
			return def
		}
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			problems = append(problems, key+" must be a positive duration such as 30s")
			return def
		}
		return d
	}
	if v := strings.TrimSpace(getenv(envEngineTestCapabilities)); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			problems = append(problems, envEngineTestCapabilities+" must be true or false")
		}
		cfg.TestCapabilities = b
	}
	if v := strings.TrimSpace(getenv(envEngineKeepThings)); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			problems = append(problems, envEngineKeepThings+" must be true or false")
		}
		if b && cfg.Environment != "local" && cfg.Environment != "dev" {
			if d, err := time.ParseDuration(strings.TrimSpace(getenv(envThingsRetention))); err != nil || d <= 0 {
				problems = append(problems, envEngineKeepThings+" outside "+envEngineEnvironment+" local or dev needs "+envThingsRetention+
					", a positive duration such as 2160h, and the retention command run with it (ADR 0066)")
			}
		}
		cfg.KeepThings = b
	}
	if v := strings.TrimSpace(getenv(envEngineTrustReferences)); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			problems = append(problems, envEngineTrustReferences+" must be true or false")
		}
		if b && !cfg.KeepThings {
			problems = append(problems, envEngineTrustReferences+" needs "+envEngineKeepThings)
		}
		cfg.TrustReferences = b
	}
	if v := strings.TrimSpace(getenv(envEngineTerms)); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			problems = append(problems, envEngineTerms+" must be true or false")
		}
		if b && !cfg.KeepThings {
			problems = append(problems, envEngineTerms+" needs "+envEngineKeepThings)
		}
		cfg.Terms = b
	}
	cfg.ControlAPIAddr = strings.TrimSpace(getenv(envEngineControlAPIAddr))
	keyFile := strings.TrimSpace(getenv(envEngineDelegationKeyFile))
	cfg.DelegationKeyID = strings.TrimSpace(getenv(envEngineDelegationKeyID))
	switch {
	case cfg.ControlAPIAddr == "" && keyFile == "":
		if cfg.DelegationKeyID != "" {
			problems = append(problems, envEngineDelegationKeyID+" needs "+envEngineControlAPIAddr+" and "+envEngineDelegationKeyFile)
		}
	case cfg.ControlAPIAddr == "" || keyFile == "":
		problems = append(problems, envEngineControlAPIAddr+" and "+envEngineDelegationKeyFile+" must be set together")
	default:
		if _, err := netaddr.IsLoopback(cfg.ControlAPIAddr); err != nil {
			problems = append(problems, envEngineControlAPIAddr+" must be host:port")
		}
		key, err := delegation.LoadPrivateKey(keyFile)
		if err != nil {
			problems = append(problems, envEngineDelegationKeyFile+": "+err.Error())
		}
		cfg.DelegationKey = key
	}
	cfg.InputTTL = duration(envEngineInputTTL, 0)
	if v := strings.TrimSpace(getenv(envEngineMaxModelCalls)); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			problems = append(problems, envEngineMaxModelCalls+" must be a positive number of model calls")
		}
		cfg.MaxModelCalls = max(n, 0)
	}
	cfg.Lease = duration(envEngineLease, 75*time.Second)
	// Another engine takes a run over when its claim lapses: the claim must outlast a model call.
	if least := engine.DefaultModelTimeout + 15*time.Second; cfg.Lease < least {
		problems = append(problems, fmt.Sprintf("%s must be at least %s: one model call may take %s, and the claim must outlast it by 15s", envEngineLease, least, engine.DefaultModelTimeout))
	}
	cfg.Poll = duration(envEnginePoll, 100*time.Millisecond)
	m, err := models.LoadConfig(getenv, models.NeedNarrator, models.NeedPlanner)
	if err != nil {
		problems = append(problems, strings.TrimPrefix(err.Error(), "models: "))
	}
	cfg.Models = m
	cfg.Workers = defaultEngineWorkers
	if m.Provider == models.ProviderOllama {
		cfg.Workers = 1
	}
	if v := strings.TrimSpace(getenv(envEngineWorkers)); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxEngineWorkers {
			problems = append(problems, fmt.Sprintf("%s must be a number from 1 to %d", envEngineWorkers, maxEngineWorkers))
		}
		cfg.Workers = n
	}
	if cfg.DiagAddr = strings.TrimSpace(getenv(envEngineDiagAddr)); cfg.DiagAddr != "" {
		if err := diag.CheckAddr(cfg.DiagAddr, false); err != nil {
			problems = append(problems, envEngineDiagAddr+" takes a loopback address only: "+err.Error())
		}
	}
	if cfg.HTTPAddr = strings.TrimSpace(getenv(envEngineHTTPAddr)); cfg.HTTPAddr != "" {
		if _, _, err := net.SplitHostPort(cfg.HTTPAddr); err != nil {
			problems = append(problems, envEngineHTTPAddr+" must be host:port")
		}
	}
	modelTimeout := m.Timeout
	if modelTimeout <= 0 {
		modelTimeout = defaultModelTimeout
	}
	cfg.PassLimit = duration(envEnginePassLimit, max(minPassLimit, passLimitModelCalls*modelTimeout))
	problems = loadEngineNotify(getenv, &cfg, problems)
	if cfg.NotifyInterval = duration(envEngineNotifyInterval, defaultNotifyInterval); cfg.NotifyInterval < minNotifyInterval {
		problems = append(problems, envEngineNotifyInterval+" must be at least "+minNotifyInterval.String())
	}
	problems = loadEngineShutdown(getenv, &cfg, problems)
	problems = loadEngineMCPEgress(getenv, &cfg, problems)
	problems = loadEngineResearch(getenv, &cfg, problems)
	if len(problems) > 0 {
		return EngineConfig{}, errors.New("engine role: " + strings.Join(problems, "; "))
	}
	return cfg, nil
}

// notifyKindSimulated is the adapter that reaches nobody (notify.Simulated).
const notifyKindSimulated = "simulated"

// The notifier runs every defaultNotifyInterval unless configured, never more often than minNotifyInterval, and waits at most
// maxNotifyBackoff after ticks that failed.
const (
	defaultNotifyInterval = 5 * time.Second
	minNotifyInterval     = 50 * time.Millisecond
	maxNotifyBackoff      = time.Minute
)

// loadEngineNotify reads the channels of the notifier and the kind of each. A simulated channel tells nobody, so it is refused outside
// local and dev, where a person would believe they had been told.
func loadEngineNotify(getenv func(string) string, cfg *EngineConfig, problems []string) []string {
	for entry := range strings.SplitSeq(getenv(envEngineNotifyChannels), ",") {
		if entry = strings.TrimSpace(entry); entry == "" {
			continue
		}
		name, kind, ok := strings.Cut(entry, "=")
		name, kind = strings.TrimSpace(name), strings.TrimSpace(kind)
		switch {
		case !ok || name == "" || kind == "":
			problems = append(problems, envEngineNotifyChannels+": "+entry+" must be channel=kind")
			continue
		case kind != notifyKindSimulated:
			problems = append(problems, envEngineNotifyChannels+": "+name+" has kind "+kind+"; the only kind so far is "+notifyKindSimulated)
			continue
		case cfg.NotifyChannels[name] != "":
			problems = append(problems, envEngineNotifyChannels+": "+name+" is named twice")
			continue
		}
		if cfg.NotifyChannels == nil {
			cfg.NotifyChannels = map[string]string{}
		}
		cfg.NotifyChannels[name] = kind
	}
	for name, kind := range cfg.NotifyChannels {
		if kind == notifyKindSimulated && cfg.Environment != "local" && cfg.Environment != "dev" {
			problems = append(problems, envEngineNotifyChannels+": the simulated channel "+name+" reaches nobody: it needs "+envEngineEnvironment+" local or dev")
		}
	}
	return problems
}

// loadEngineMCPEgress reads the outbound rules of MCP calls into cfg and adds every problem to problems.
func loadEngineMCPEgress(getenv func(string) string, cfg *EngineConfig, problems []string) []string {
	var allowHTTP bool
	if v := strings.TrimSpace(getenv(envEngineMCPEgressAllowHTTP)); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return append(problems, envEngineMCPEgressAllowHTTP+" must be true or false")
		}
		allowHTTP = b
	}
	rules, err := mcpegress.Parse(getenv(envEngineMCPTargets), allowHTTP, getenv(envEngineMCPEgressAllow))
	if err != nil {
		return append(problems, fmt.Sprintf("%s, %s and %s: %v", envEngineMCPTargets, envEngineMCPEgressAllow, envEngineMCPEgressAllowHTTP, err))
	}
	cfg.MCPEgress = rules
	// cfg.Environment is read and checked by loadEngineConfig; MCP calls are for development only until credentials and admission
	// are built (#470).
	if !rules.Empty() && cfg.Environment != protocol.EnvironmentDev {
		return append(problems, envEngineEnvironment+" must be dev when "+envEngineMCPTargets+" is set: MCP calls are for development only")
	}
	return problems
}

// engineDiagStart starts the profiler of the engine role. It is a variable so that a test can give it a close that hangs.
var engineDiagStart = startEngineDiag

// runEngine is the engine role: it opens its databases and models, builds the engine with the
// goal path and the domain capabilities, and runs it until ctx ends.
func runEngine(ctx context.Context, cfg EngineConfig, logger *slog.Logger) error {
	stopDiag, err := engineDiagStart(cfg.DiagAddr, logger)
	if err != nil {
		return err
	}
	stopDiag = sync.OnceFunc(stopDiag)
	// The profiler closes inside the close bound: with the services on the normal path, here on a failed start. A pass
	// left behind at shutdown leaves it open too. Once the bounded stop owns the close (handedToStop), this defer does not
	// close it again: a close the stop left behind is not waited for a second time under a fresh bound.
	leftBehind, handedToStop := false, false
	defer func() {
		if leftBehind || handedToStop {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), nonZero(cfg.ShutdownClose, defaultEngineShutdownClose))
		defer cancel()
		_ = shutdown.Close(ctx, logger, "profiler listener", stopDiag)
	}()
	engineDB, err := openPool(ctx, cfg.DatabaseURL, 4+4*max(cfg.Workers, 1))
	if err != nil {
		return fmt.Errorf("engine database: %w", err)
	}
	appDB, err := openPool(ctx, cfg.AppDatabaseURL, 2+2*max(cfg.Workers, 1))
	if err != nil {
		_ = engineDB.Close()
		return fmt.Errorf("application database: %w", err)
	}
	// The pools close last, after everything that uses them: by the bounded stop below, or here when the engine never started.
	pools := []shutdown.Step{
		{Name: "application database", Run: func() { _ = appDB.Close() }},
		{Name: "engine database", Run: func() { _ = engineDB.Close() }},
	}
	closePools := func() {
		for _, p := range pools {
			p.Run()
		}
	}
	if err := checkSchema(ctx, appDB); err != nil { // the application role may read the migration record
		closePools()
		return err
	}

	// The usage of every model call is written as robotelos_engine (ADR 0041). An engine run carries its origin
	// (the engine sets it per claim); a call outside a run, such as the planner of a goal, is counted as unattributed and writes no row.
	usagePool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		closePools()
		return fmt.Errorf("usage database: %w", err)
	}
	// The pool joins the pools that close last; the gate is added to the same step once it runs, so it stops before the pool closes.
	pools = append(pools, usageStep(nil, usagePool))
	usageWriter, err := usagestore.NewWriter(usagePool)
	if err != nil {
		closePools()
		return err
	}
	cfg.Models.Usage = usagerecord.New(usageWriter, cfg.Models.Telemetry, logger, cfg.Environment)
	// The hard stop (ADR 0041, S6): see the gateway. The state is read through the same role that writes the usage.
	limitsReader, err := usagestore.NewLimitsReader(usagePool)
	if err != nil {
		closePools()
		return err
	}
	gate, stopGate := usagegate.Start(limitsReader, usagegate.DefaultMaxAge, logger)
	pools[len(pools)-1] = usageStep(stopGate, usagePool)
	cfg.Models.Gate = gate
	// The MCP tool calls exist only with targets (dev only); their pool closes after the services, unless one hung.
	mcp, err := openEngineMCP(ctx, cfg)
	if err != nil {
		closePools()
		return err
	}
	var servicePools []shutdown.Step
	if mcp != nil {
		servicePools = []shutdown.Step{{Name: "MCP pool", Run: mcp.pool.Close}}
	}
	closeAllPools := func() {
		for _, p := range servicePools {
			p.Run()
		}
		closePools()
	}
	ms, err := models.Open(ctx, cfg.Models)
	if err != nil {
		closeAllPools()
		return fmt.Errorf("models: %w", err)
	}
	built, services, err := assembleWith(cfg, engineDB, appDB, ms, logger, mcp)
	if err != nil {
		closeAllPools()
		return err
	}
	services = append([]shutdown.Step{{Name: "profiler listener", Run: stopDiag}}, services...)
	stop := newEngineStop(cfg, built.StopProgress, services, pools)
	handedToStop = true // every return below runs stop.run, or leaves everything open for a hung pass
	// The interpreter runs in the gateway: it is told what this engine offers. It is orientation only, so the engine works without it.
	if err := engine.PublishOffer(ctx, engineDB, built.Catalog); err != nil {
		logger.Warn("the gateway is not told what the engine offers", "error", err)
	}
	stop.servicePools = servicePools
	health := &engineHealth{
		pass: built.Engine, limit: cfg.PassLimit, engineDB: engineDB, appDB: appDB,
		schema: func(ctx context.Context) error { return checkSchema(ctx, appDB) }, log: logger,
		stopping: ctx.Done(),
	}
	healthAddr, stopHealth, err := startEngineHealth(cfg.HTTPAddr, health, nonZero(cfg.ShutdownHealth, defaultEngineShutdownHealth))
	if err != nil {
		return errors.Join(err, stop.run(logger))
	}
	if healthAddr != "" {
		logger.Info("engine health listening", "address", healthAddr)
	}
	logger.Info("engine started", "owner", cfg.Owner, "zone", cfg.Zone, "capabilities", built.Capabilities)
	done := make(chan error, 1)
	go func() { done <- built.Run(ctx) }()
	runBound := nonZero(cfg.ShutdownRun, defaultEngineShutdownRun) + nonZero(cfg.ShutdownRelease, defaultEngineShutdownRelease)
	hung, err := waitRun(ctx, done, runBound, logger)
	health.stopped.Store(true)
	stopHealth()
	if hung {
		// The pass may still use the databases, the bus, the store and the providers: none of them is closed.
		leftBehind = true
		return fmt.Errorf("engine shutdown: the engine run did not end within %s", runBound)
	}
	closeErr := stop.run(logger)
	if err != nil && ctx.Err() == nil {
		return errors.Join(fmt.Errorf("engine: %w", err), closeErr)
	}
	if closeErr != nil {
		return fmt.Errorf("engine shutdown: %w", closeErr)
	}
	return nil
}

// usageStep closes the usage of model calls: it stops the gate's loader (nil when it never started), which reads through the usage
// pool, and then closes that pool. It runs with the other pools, after the engine and its model calls, the usage writers, ended.
func usageStep(stopGate func(), pool *pgxpool.Pool) shutdown.Step {
	return shutdown.Step{Name: "usage gate and usage database", Run: func() {
		if stopGate != nil {
			stopGate()
		}
		pool.Close()
	}}
}

// checkSchema refuses to run on a database that is older than the code needs.
func checkSchema(ctx context.Context, db *sql.DB) error {
	var recorded bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM robotelos_schema_migrations WHERE version = $1)`, gateway.RequiredSchemaVersion).Scan(&recorded); err != nil {
		return fmt.Errorf("the database has no migration record (%w): run the migration command first (cmd/robotelos-migrate)", err)
	}
	if !recorded {
		return fmt.Errorf("the database has not recorded the engine migration %s that the engine needs: run the migration command first", gateway.RequiredSchemaVersion)
	}
	return nil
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

// assemble builds the engine from its parts. It opens nothing itself: the databases and the
// models are given, and what it creates (the conversation store, the bus, the providers) is
// released by the steps it returns, after the progress lines of the engine have stopped.
func assemble(cfg EngineConfig, engineDB, appDB *sql.DB, ms *models.Models, logger *slog.Logger) (*compose.Built, []shutdown.Step, error) {
	return assembleWith(cfg, engineDB, appDB, ms, logger, nil)
}

// assembleWith is assemble with the MCP tool calls, when mcp is not nil: the provider under steps.ToolKindMCP, the release
// checker and the environment. Without it no MCP provider and no checker exist, as before #470.
func assembleWith(cfg EngineConfig, engineDB, appDB *sql.DB, ms *models.Models, logger *slog.Logger, mcp *engineMCP) (*compose.Built, []shutdown.Step, error) {
	reminders, err := capabilities.NewReminders(engineDB, cfg.Zone)
	if err != nil {
		return nil, nil, fmt.Errorf("reminders: %w", err)
	}
	schedules, err := capabilities.NewSchedules(engineDB)
	if err != nil {
		return nil, nil, fmt.Errorf("schedules: %w", err)
	}
	researchers, err := researchProviders(cfg, engineDB, logger)
	if err != nil {
		return nil, nil, err
	}
	catalog, providers, closeProviders, err := catalogAndProviders(cfg, reminders, schedules, researchers)
	if err != nil {
		return nil, nil, err
	}
	var known *terms.Graph
	if cfg.Terms {
		known = terms.Release()
		if err := capabilities.CheckTerms(catalog, known); err != nil {
			closeProviders()
			return nil, nil, err
		}
	}
	var releases engine.ReleaseChecker
	if mcp != nil {
		providers[steps.ToolKindMCP] = mcp.provider
		releases = mcp.releases
	}
	closeAll := func() { closeProviders() }
	// The report into the conversation must reach the clients that are connected to a gateway: a
	// commit of this process is announced with NOTIFY, as a commit of the gateway is.
	store := postgres.New(appDB, postgres.WithNotify(cfg.AppDatabaseURL))
	bus := postgres.NewBus(engineDB, "") // publish only: the gateways listen
	// Nothing is resumed in a conversation that the person has left (robotelos/robotelos#597).
	schedules.WithPeople(capabilities.ConversationPeople(store))
	// A photo is read only from the conversation it was shared in, by the person who shared it (ADR 0057 decision 2).
	if photos, ok := researchers[capabilities.PhotosRead].(*research.Photos); ok {
		photos.WithPhotos(capabilities.ConversationPhotos(store))
	} else if researchers[capabilities.PhotosRead] != nil {
		logger.Warn("photos.read cannot find the photos of a conversation: every read fails")
	}
	presence := postgres.NewPresence(engineDB)
	notifier := engineNotifier(cfg, engineDB, store, presence, logger)
	var afterReport func(ctx context.Context, account, conversation, eventID string, people []string) error
	if notifier != nil {
		afterReport = notifier.Plan
	}
	allowed, err := knownCapabilities(cfg)
	if err != nil {
		_ = bus.Close()
		_ = store.Close()
		return nil, nil, fmt.Errorf("the capabilities of the engine: %w", err)
	}
	built, err := compose.Engine(compose.EngineConfig{
		DB: engineDB, Owner: cfg.Owner, Lease: cfg.Lease, Poll: cfg.Poll, Zone: cfg.Zone,
		Conversations: store, Models: compose.Models{Narrator: ms.Narrator(), Contacts: ms.Contacts(), Planner: ms.Planner()},
		Catalog: catalog, Known: allowed, Policy: capabilityrules.New(engineDB),
		Providers: providers,
		Presence:  presence, Bus: bus, Origin: "engine:" + cfg.Owner, AfterReport: afterReport,
		Logger: logger, InputTTL: cfg.InputTTL, MaxModelCalls: cfg.MaxModelCalls, Workers: cfg.Workers,
		ReleaseTimeout: nonZero(cfg.ShutdownRelease, defaultEngineShutdownRelease), AnswerGrace: answerGrace(cfg.ShutdownRun),
		Releases: releases, Environment: cfg.Environment,
		KeepThings: cfg.KeepThings, TrustReferences: cfg.TrustReferences, Terms: known,
		WatchJitter: engine.DefaultWatchJitter, // watches that began together must not read together (epic #592, R1)
	})
	if err != nil {
		_ = bus.Close()
		_ = store.Close()
		closeAll()
		return nil, nil, fmt.Errorf("build the engine: %w", err)
	}
	// The notifier reads the conversation store: one step stops it and then closes the store, because the steps of a stop run at once.
	closeStore := func() { _ = store.Close() }
	storeStep := "conversation store"
	if notifier != nil {
		stopNotifier := startNotifier(notifier, cfg.NotifyInterval, logger)
		closeStore = func() { stopNotifier(); _ = store.Close() }
		storeStep = "notifier and conversation store"
	}
	steps := []shutdown.Step{
		{Name: "progress bus", Run: func() { _ = bus.Close() }},
		{Name: storeStep, Run: closeStore},
		{Name: "providers", Run: closeAll},
	}
	return built, steps, nil
}

// engineNotifier is the sending of notifications to people who are not connected (robotelos/robotelos#595): every report of a run is
// planned for the people it concerns, and the loop of startNotifier decides and sends what is due. Nil when no channel is configured.
func engineNotifier(cfg EngineConfig, engineDB *sql.DB, conversations convstore.Store, presence convstore.Presence, logger *slog.Logger) *notify.Notifications {
	channels := notifyChannels(cfg.NotifyChannels, logger)
	if len(channels) == 0 {
		return nil
	}
	names := slices.Sorted(maps.Keys(channels))
	logger.Info("notifier: serving channels; a destination of any other channel is refused", "channels", names)
	return &notify.Notifications{
		DB: engineDB, Presence: presence, Channels: channels,
		// What the person read on any device, and a question that is no longer open, are not notified (ADR 0053).
		Reads: notify.ConversationReads{Store: conversations}, Questions: engine.Questions{DB: engineDB},
	}
}

// notifyChannels builds the adapter of each configured channel by its kind. It is where the adapters of the channel harmonisation
// layer (robotelos/robotelos#862) are added: a new kind here and in loadEngineNotify, and nothing else changes.
func notifyChannels(kinds map[string]string, logger *slog.Logger) map[string]notify.Channel {
	channels := make(map[string]notify.Channel, len(kinds))
	for name, kind := range kinds {
		if kind == notifyKindSimulated {
			channels[name] = &notify.Simulated{Name: name, Log: logger}
		}
	}
	return channels
}

// startNotifier runs the notifier every interval until the returned stop is called. A notification it has claimed is finished: stop
// lets the tick in flight end, and the shutdown's close deadline bounds the wait. After a tick that failed it waits twice as long, up
// to maxNotifyBackoff, and logs once until a tick succeeds again: every notification it did not finish is still in the ledger. A full
// batch is followed at once by the next.
func startNotifier(n *notify.Notifications, interval time.Duration, logger *slog.Logger) (stop func()) {
	interval = nonZero(interval, defaultNotifyInterval)
	stopping := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		wait, failing := interval, false
		for {
			res, err := n.Tick(context.Background())
			switch {
			case err != nil:
				if !failing {
					logger.Warn("notifier: tick failed; retrying with backoff", "err", err)
				}
				failing, wait = true, min(2*wait, maxNotifyBackoff)
			case failing:
				logger.Info("notifier: ticks succeed again")
				failing, wait = false, interval
			}
			if err == nil && res.Processed() >= n.BatchSize() {
				wait = 0
			}
			select {
			case <-stopping:
				return
			case <-time.After(wait):
			}
			if err == nil {
				wait = interval
			}
		}
	}()
	return sync.OnceFunc(func() {
		close(stopping)
		<-done
	})
}

// knownCapabilities are the capabilities that the operator allows, whether they can be run now or not.
func knownCapabilities(cfg EngineConfig) (*taskplanner.Registry, error) {
	known := capabilities.Registry()
	if cfg.TestCapabilities {
		known = capabilities.RegistryWithTest()
	}
	return taskplanner.NewRegistry(append(known.List(), capabilities.TaxiCancelDef())...)
}

// catalogAndProviders is what the engine can plan with and run: the product's capabilities, and the
// ones that exist for tests when the operator asked for them. more holds further providers, by capability.
func catalogAndProviders(cfg EngineConfig, reminders, schedules engine.Provider, more ...map[string]engine.Provider) (*taskplanner.Registry, map[string]engine.Provider, func(), error) {
	providers := map[string]engine.Provider{capabilities.ReminderCreate: reminders}
	// What a service answered the person is theirs to bring back, and needs no source (ADR 0057 decision 6).
	quotes, err := capabilities.NewQuotes(cfg.Zone)
	if err != nil {
		return nil, nil, func() {}, fmt.Errorf("quotes: %w", err)
	}
	providers[capabilities.QuotesRecord] = quotes
	if schedules != nil {
		for _, id := range []string{capabilities.ScheduleList, capabilities.SchedulePause, capabilities.ScheduleResume, capabilities.ScheduleEnd} {
			providers[id] = schedules
		}
	}
	for _, m := range more {
		maps.Copy(providers, m)
	}
	closer := func() {}
	remotes := []struct{ capability, url, what string }{
		{capabilities.RestaurantReserve, cfg.RestaurantURL, "restaurant reservation"},
		{capabilities.TaxiBook, cfg.TaxiURL, "taxi"},
	}
	if cfg.TestCapabilities && cfg.KeepThings {
		// The cancel is served by the same restaurant as the table it ends, which it can find only when the engine keeps things. It exists
		// for tests only: the product catalog does not offer it.
		remotes = append(remotes, struct{ capability, url, what string }{capabilities.RestaurantCancel, cfg.RestaurantURL, "restaurant cancel"})
	}
	if cfg.KeepThings {
		// The taxi service cancels a ride it booked, which it can find only when the engine keeps things.
		remotes = append(remotes, struct{ capability, url, what string }{capabilities.TaxiCancel, cfg.TaxiURL, "taxi cancel"})
	}
	for _, remote := range remotes {
		if remote.url == "" {
			continue
		}
		provider, err := reservation.NewFor(remote.capability, remote.url, nil)
		if err != nil {
			return nil, nil, closer, fmt.Errorf("%s provider: %w", remote.what, err)
		}
		providers[remote.capability] = provider
	}
	if cfg.TestCapabilities {
		providers[capabilities.TestHold] = capabilities.Hold{}
		providers[capabilities.TestRide] = capabilities.Trip{}
		providers[capabilities.TestWalk] = capabilities.Trip{}
	}
	// What is offered is what can be run: a capability without a provider is left out of the catalog.
	full, err := knownCapabilities(cfg)
	if err != nil {
		return nil, nil, closer, fmt.Errorf("the capabilities of the engine: %w", err)
	}
	var offered []taskplanner.CapabilityDef
	for _, d := range full.List() {
		if _, has := providers[d.ID]; has {
			offered = append(offered, d)
		}
	}
	catalog, err := taskplanner.NewRegistry(offered...)
	if err != nil {
		return nil, nil, closer, fmt.Errorf("the catalog of the engine: %w", err)
	}
	if cfg.AuthoringEnabled() {
		provider, closeConn, err := agentauthoring.Connect(cfg.ControlAPIAddr, cfg.DelegationKey, keyIDOptions(cfg)...)
		if err != nil {
			return nil, nil, closer, err
		}
		providers[capabilities.AgentCreateDraft] = provider
		offered := append(catalog.List(), capabilities.AgentCreateDraftDef())
		// The reads of the platform (models, prompts, skills, MCP servers, agents, deployments) act for the person of the run through the
		// same Control API, so they are offered exactly when authoring is.
		reads, closeReads, err := platform.Connect(cfg.ControlAPIAddr, cfg.DelegationKey, keyIDOptions(cfg)...)
		if err != nil {
			closeConn()
			return nil, nil, func() {}, err
		}
		defs, err := platform.Defs()
		if err != nil {
			closeReads()
			closeConn()
			return nil, nil, func() {}, fmt.Errorf("the platform capabilities: %w", err)
		}
		for _, d := range defs {
			providers[d.ID] = reads
		}
		offered = append(offered, defs...)
		closer = func() { closeReads(); closeConn() }
		if catalog, err = taskplanner.NewRegistry(offered...); err != nil {
			closer()
			return nil, nil, func() {}, fmt.Errorf("add agent authoring to the catalog: %w", err)
		}
	}
	return catalog, providers, closer, nil
}

// AuthoringEnabled reports whether the engine may create agent drafts for the person of a run.
func (c EngineConfig) AuthoringEnabled() bool {
	return c.ControlAPIAddr != "" && len(c.DelegationKey) != 0
}

// keyIDOptions names the engine's key at the Control API when one is configured.
func keyIDOptions(cfg EngineConfig) []delegation.Option {
	if cfg.DelegationKeyID == "" {
		return nil
	}
	return []delegation.Option{delegation.WithKeyID(cfg.DelegationKeyID)}
}

// RunEngine runs the engine role of a configuration until ctx ends. The roles of a process are started by the role list; a local stack
// (robotelos dev up) starts the engine in its own process this way.
func RunEngine(ctx context.Context, cfg EngineConfig, logger *slog.Logger) error {
	return runEngine(ctx, cfg, logger)
}
