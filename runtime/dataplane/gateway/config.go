// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package gateway is the Robotelos gateway role: the process that clients and
// channels connect to. It serves the conversation protocol over HTTP with SSE,
// WebSocket and gRPC, keeps conversations in PostgreSQL, and runs the agent
// turns that those conversations queue. See docs/architecture/deployment-units.md.
package gateway

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/robotelos/robotelos/internal/pgdsn"
	"github.com/robotelos/robotelos/internal/serviceconfig"
	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/auth"
	"github.com/robotelos/robotelos/protocol/server/diag"
	"github.com/robotelos/robotelos/protocol/transport/websocket"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
)

// RequiredSchemaVersion is the newest engine migration the gateway and the engine need. They refuse to start on a
// database that has not recorded it and say to run the migration command. A test keeps it equal to the newest file in
// db/migrations. The check asks whether the ledger holds this version, not whether the newest recorded version is at
// least this one: the data database also holds the data chain, whose versions say nothing about the engine chain.
const RequiredSchemaVersion = "20270119110000"

// RequiredDataSchemaVersion is the newest data migration the gateway's data pool needs. A test keeps it equal to the
// newest file in db/data/migrations.
const RequiredDataSchemaVersion = "20270118100000"

// Config configures the gateway. LoadConfig reads it at startup.
type Config struct {
	// DatabaseURL connects as the application role (robotelos_app). The gateway
	// refuses a role that can bypass row level security.
	DatabaseURL string
	// WorkerDatabaseURL connects as the worker role (robotelos_worker), which claims
	// agent turns across accounts and can reach nothing else.
	WorkerDatabaseURL string
	// DataDatabaseURL is optional. It connects to robotelos_data as a login that is a member of robotelos_app;
	// with it the gateway also answers for released agents (an agent id that is a control-plane UUID). It is a
	// secret: it is never logged and never part of an error. It needs Environment and the goal agent. In the charts it
	// names the same database as DatabaseURL: robotelos_data holds the engine chain and the data chain (ADR 0013). A
	// database with the data chain alone is refused at start: the check of RequiredDataSchemaVersion reads the ledger
	// with the right that only the engine chain grants.
	DataDatabaseURL string

	HTTPAddr string // HTTP with SSE, WebSocket, /healthz and /readyz
	GRPCAddr string // gRPC; empty disables it
	// SSEOwner and SSEPeerDomain enable routing between pods on the gateway HTTP port.
	SSEOwner, SSEPeerDomain string

	// TokensFile lists development tokens (see LoadTokens). It is not meant for
	// production. At least one of TokensFile and a JWT key source is required;
	// with both, either kind of token is accepted.
	TokensFile string

	// JWT authentication: tokens signed by your identity provider. Give the key as
	// JWTSecretFile (a shared secret in a file, HS256) or JWTJWKSURL (the
	// provider's key set, RS256 or ES256). JWTIssuer and JWTAudience are required
	// with either, so a token meant for another service is not accepted here.
	// JWTLabelClaims names the claims of a verified token that a rollout's match may read, for example
	// "tier". When set, a request may also carry the end user's own token in X-Auth-Identity (for a
	// gateway in front that keeps Authorization for its own credential), and the claims of whichever
	// token identifies the user are recorded on the conversations it starts. Needs JWT authentication.
	JWTLabelClaims []string
	JWTSecretFile  string
	JWTJWKSURL     string
	JWTIssuer      string
	// JWTAudience is the base audience. The gateway accepts only tokens whose audience is
	// "<JWTAudience>:<Environment>:<FleetID>", so a token issued for another environment or fleet is refused here.
	JWTAudience string
	// FleetID is the id (UUID) of the fleet this gateway belongs to. JWT authentication needs it and an
	// Environment of dev, stg or prod.
	FleetID string

	Workers         int           // agent turns at once in this process
	TurnLease       time.Duration // how long a worker owns a turn without a heartbeat
	MaxTurnAttempts int
	MockAgentDelay  time.Duration // simulated thinking time of the mock agent

	// Agent selects the agent of the gateway: AgentGoal (the default of LoadConfig) interprets
	// turns and plans work with models, AgentMock is the development agent. The zero value
	// means the mock, for programs that build a Config by hand.
	Agent string
	// AuthoringCapability shows agent.create_draft to the interpreter and counts it in the inspection. Set it where the engine of
	// the deployment is configured to create agent drafts (ROBOTELOS_ENGINE_CONTROLAPI_ADDR), so the two roles agree.
	AuthoringCapability bool
	// Models configures the models of the goal agent.
	Models models.Config

	MaxConns int // application pool size
	// ProcessQueueBytes bounds estimated live-feed queue bytes across one gateway process.
	// Zero selects the RoboCoP server default; negative disables the aggregate bound.
	ProcessQueueBytes int
	// ShutdownTimeout is how long a stop signal waits for requests in flight before
	// the listeners are closed. Default 30 s.
	ShutdownTimeout time.Duration
	// ShutdownServer bounds the close of the listeners and the protocol server (its wait group of turn workers) after
	// the drain. Default 5 s, at least 100 ms.
	ShutdownServer time.Duration
	// ShutdownClose is the one deadline of the closes after the server: the bus, the store, the notifier and the pools.
	// Default 5 s, at least 100 ms.
	ShutdownClose time.Duration
	// ShutdownTelemetry is the command's telemetry flush (EnvTelemetryFlush); it counts in the budget.
	ShutdownTelemetry time.Duration
	// GracePeriod is the pod's terminationGracePeriodSeconds; drain, server, close, telemetry flush and a margin must fit it.
	GracePeriod time.Duration
	// PublicURL and PublicGRPCAddr are how clients reach this gateway from outside
	// (behind a proxy); they fill the discovery document. Both optional.
	PublicURL, PublicGRPCAddr string

	// AllowUnsafeDatabaseRole lets the gateway start on a role that bypasses row
	// level security. Only for local experiments.
	AllowUnsafeDatabaseRole bool

	// DiagAddr, when set, serves the Go profiler (pprof) on its own listener, for example
	// "127.0.0.1:6060". Profiles hold memory and stacks, so an address that is not loopback is
	// refused unless DiagAllowRemote is set. Empty switches the listener off.
	DiagAddr        string
	DiagAllowRemote bool
	// Inspect switches on GET /v1/inspect/conversations/{id} on the public listener: counts of what
	// a conversation set in motion (goals, runs, reminders, questions, commands), for a participant
	// of the bearer token's account who has joined the conversation, and 404 for anyone else. It is
	// off unless the operator asks for it, for a staging or
	// a synthetic account that an end-to-end suite checks.
	Inspect bool
	// A2A serves the public agents of the account behind the bearer token on /a2a/v1/agents/... (A2A 1.0,
	// ADR 0043): their cards, and the operations as they are built. It reads the released agents from the data
	// database, so it needs DataDatabaseURL, PublicURL (cards carry the address) and a released Environment.
	// Off unless the operator asks for it.
	A2A bool
	// PersonalAgents are the ids of the agents that are personal (ADR 0063): each person has one conversation with
	// such an agent in this Environment, and every direct conversation they start with it, from any device, is that
	// one. It needs Environment, so that staging and production assistants stay apart. Empty: none; conversations
	// that exist when an agent is added stay ordinary conversations.
	PersonalAgents []string
	// ObservationKeysFile switches on POST /v1/observations/{source}/{account}: the signed door through which a source tells
	// Robotelos that something changed (ADR 0052 decision 3). The file holds the secret of each source per account
	// (observeingress.FileKeys) and is read again when it changes. Empty switches the door off.
	ObservationKeysFile string

	// AllowedOrigins lists the origins whose web pages may open a WebSocket to this gateway, for
	// example "app.example.com" or "*.example.com". Empty allows only pages served from the
	// gateway's own host. A bare * is refused.
	AllowedOrigins []string

	// Environment (local, dev, stg or prod) and EffectsMode (sandbox or real) are stated in the
	// discovery document. Both are optional: empty says nothing, and a runner then treats the
	// gateway as production.
	Environment string
	EffectsMode string

	// GoalAdmissionsPerMinute is how many new goals one person may start with the goal agent within a minute (ADR 0065 decision 6), from
	// ROBOTELOS_GATEWAY_GOAL_ADMISSIONS_PER_MINUTE; zero selects engine.DefaultAdmissionsPerMinute. An agent's own setting, once the
	// gateway reads releases for goals (robotelos/robotelos#1071), takes its place.
	GoalAdmissionsPerMinute int

	// Limits per principal (see server.Config). Zero selects the server's defaults, 20 connections,
	// 100 subscriptions per connection, 20 commands per second with a burst of 40; -1 switches a
	// limit off. In the environment a limit is a positive number or "off".
	MaxConnectionsPerPrincipal    int
	MaxSubscriptionsPerConnection int
	CommandRate                   float64
	CommandBurst                  int

	devStore devStore // of a devtools build; see loadDevStore
}

// The agents a gateway can serve.
const (
	AgentGoal = "goal"
	AgentMock = "mock"
)

// LoadConfig resolves gateway settings from an optional YAML file and the environment.
// maxGoalAdmissionsPerMinute bounds the installation's rate of new goals: higher, a loop would start work faster than anyone asks for it.
const maxGoalAdmissionsPerMinute = 120

func LoadConfig(getenv func(string) string) (Config, error) {
	return serviceconfig.LoadFile("ROBOTELOS_GATEWAY_CONFIG_FILE", "ROBOTELOS_GATEWAY_", getenv, os.ReadFile, loadConfig)
}

// loadConfig parses and validates the effective gateway and model settings.
func loadConfig(getenv func(string) string) (Config, error) {
	var problems []string
	// ADR 0047, decision 4: the old names have no alias. One still set stops the start and names
	// the new one; its value is never repeated.
	for _, rename := range [...]struct{ old, renamed string }{
		{"ROBOCOP_SSE_OWNER", "ROBOTELOS_SSE_OWNER"},
		{"ROBOCOP_SSE_PEER_DOMAIN", "ROBOTELOS_SSE_PEER_DOMAIN"},
		{"ROBOCOP_GATEWAY_PROCESS_QUEUE_BYTES", "ROBOTELOS_GATEWAY_PROCESS_QUEUE_BYTES"},
	} {
		if getenv(rename.old) != "" {
			problems = append(problems, rename.old+" was renamed to "+rename.renamed+"; set "+rename.renamed+" and remove "+rename.old)
		}
	}
	str := func(key, def string) string {
		if v := getenv(key); v != "" {
			return v
		}
		return def
	}
	integer := func(key string, def int) int {
		v := getenv(key)
		if v == "" {
			return def
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			problems = append(problems, key+" must be a positive whole number")
			return def
		}
		return n
	}
	duration := func(key string, def time.Duration) time.Duration {
		v := getenv(key)
		if v == "" {
			return def
		}
		d, err := time.ParseDuration(v)
		if err != nil || d < 0 {
			problems = append(problems, key+" must be a duration such as 30s")
			return def
		}
		return d
	}

	// limit reads a limit: a positive whole number, or "off" for none (-1). Unset is zero, which
	// selects the server's default.
	limit := func(key string) int {
		v := strings.TrimSpace(getenv(key))
		if v == "" {
			return 0
		}
		if strings.EqualFold(v, "off") {
			return -1
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			problems = append(problems, key+" must be a positive whole number or off")
			return 0
		}
		return n
	}
	burst := func(key string) int {
		if strings.EqualFold(strings.TrimSpace(getenv(key)), "off") {
			problems = append(problems, key+" must be a positive whole number; switch the rate off with ROBOTELOS_GATEWAY_COMMAND_RATE=off")
			return 0
		}
		return limit(key)
	}
	rate := func(key string) float64 {
		v := strings.TrimSpace(getenv(key))
		if v == "" {
			return 0
		}
		if strings.EqualFold(v, "off") {
			return -1
		}
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || f <= 0 || math.IsInf(f, 0) || math.IsNaN(f) {
			problems = append(problems, key+" must be a positive number or off")
			return 0
		}
		return f
	}

	cfg := Config{
		DatabaseURL:       getenv("ROBOTELOS_GATEWAY_DATABASE_URL"),
		WorkerDatabaseURL: getenv("ROBOTELOS_GATEWAY_WORKER_DATABASE_URL"),
		DataDatabaseURL:   getenv("ROBOTELOS_GATEWAY_DATA_URL"),
		HTTPAddr:          str("ROBOTELOS_GATEWAY_HTTP_ADDR", ":8787"),
		GRPCAddr:          str("ROBOTELOS_GATEWAY_GRPC_ADDR", ":8788"),
		SSEOwner:          getenv("ROBOTELOS_SSE_OWNER"),
		SSEPeerDomain:     getenv("ROBOTELOS_SSE_PEER_DOMAIN"),
		TokensFile:        getenv("ROBOTELOS_GATEWAY_TOKENS_FILE"),
		JWTSecretFile:     getenv("ROBOTELOS_GATEWAY_JWT_SECRET_FILE"),
		JWTJWKSURL:        getenv("ROBOTELOS_GATEWAY_JWT_JWKS_URL"),
		JWTIssuer:         getenv("ROBOTELOS_GATEWAY_JWT_ISSUER"),
		JWTAudience:       getenv("ROBOTELOS_GATEWAY_JWT_AUDIENCE"),
		FleetID:           getenv("ROBOTELOS_GATEWAY_FLEET_ID"),
		Workers:           integer("ROBOTELOS_GATEWAY_WORKERS", 8),
		TurnLease:         duration("ROBOTELOS_GATEWAY_TURN_LEASE", 30*time.Second),
		MaxTurnAttempts:   integer("ROBOTELOS_GATEWAY_MAX_TURN_ATTEMPTS", 3),
		MockAgentDelay:    duration("ROBOTELOS_GATEWAY_MOCK_AGENT_DELAY", 0),
		MaxConns:          integer("ROBOTELOS_GATEWAY_MAX_CONNS", 20),
		ShutdownTimeout:   duration("ROBOTELOS_GATEWAY_SHUTDOWN_TIMEOUT", 30*time.Second),
		PublicURL:         getenv("ROBOTELOS_GATEWAY_PUBLIC_URL"),
		PublicGRPCAddr:    getenv("ROBOTELOS_GATEWAY_PUBLIC_GRPC_ADDR"),
		DiagAddr:          getenv("ROBOTELOS_GATEWAY_DIAG_ADDR"),
	}
	if strings.EqualFold(cfg.GRPCAddr, "off") {
		cfg.GRPCAddr = ""
	}
	// boolean reads a boolean setting (ADR 0047, decision 1): surrounding spaces are trimmed, unset or empty is off, and a
	// value strconv.ParseBool refuses is a problem named by the variable.
	boolean := func(key string) bool {
		v := strings.TrimSpace(getenv(key))
		if v == "" {
			return false
		}
		b, err := strconv.ParseBool(v)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s must be true or false, got %q", key, v))
		}
		return b
	}
	cfg.AllowUnsafeDatabaseRole = boolean("ROBOTELOS_GATEWAY_ALLOW_UNSAFE_DATABASE_ROLE")
	cfg.Inspect = boolean("ROBOTELOS_GATEWAY_INSPECT")
	cfg.A2A = boolean("ROBOTELOS_GATEWAY_A2A")
	cfg.ObservationKeysFile = getenv("ROBOTELOS_GATEWAY_OBSERVATION_KEYS_FILE")
	cfg.DiagAllowRemote = boolean("ROBOTELOS_GATEWAY_DIAG_ALLOW_REMOTE")
	cfg.MaxConnectionsPerPrincipal = limit("ROBOTELOS_GATEWAY_MAX_CONNECTIONS_PER_PRINCIPAL")
	cfg.MaxSubscriptionsPerConnection = limit("ROBOTELOS_GATEWAY_MAX_SUBSCRIPTIONS_PER_CONNECTION")
	if v := strings.TrimSpace(getenv("ROBOTELOS_GATEWAY_PROCESS_QUEUE_BYTES")); v != "" {
		if strings.EqualFold(v, "off") {
			cfg.ProcessQueueBytes = -1
		} else if n, err := strconv.Atoi(v); err != nil || n < 0 {
			problems = append(problems, "ROBOTELOS_GATEWAY_PROCESS_QUEUE_BYTES must be a non-negative whole number or off")
		} else {
			cfg.ProcessQueueBytes = n
		}
	}
	cfg.CommandRate = rate("ROBOTELOS_GATEWAY_COMMAND_RATE")
	cfg.CommandBurst = burst("ROBOTELOS_GATEWAY_COMMAND_BURST")
	if v := strings.TrimSpace(getenv("ROBOTELOS_GATEWAY_AUTHORING_CAPABILITY")); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			problems = append(problems, "ROBOTELOS_GATEWAY_AUTHORING_CAPABILITY must be true or false")
		}
		cfg.AuthoringCapability = b
	}
	switch cfg.Agent = str("ROBOTELOS_GATEWAY_AGENT", AgentGoal); cfg.Agent {
	case AgentGoal:
		m, err := models.LoadConfig(getenv, models.NeedInterpreter, models.NeedNarrator)
		if err != nil {
			problems = append(problems, "the goal agent needs its models: "+strings.TrimPrefix(err.Error(), "models: "))
		}
		cfg.Models = m
	case AgentMock:
	default:
		problems = append(problems, "ROBOTELOS_GATEWAY_AGENT must be goal or mock, not "+cfg.Agent)
	}
	if v := strings.TrimSpace(getenv("ROBOTELOS_GATEWAY_ALLOWED_ORIGINS")); v != "" {
		for p := range strings.SplitSeq(v, ",") {
			cfg.AllowedOrigins = append(cfg.AllowedOrigins, strings.TrimSpace(p))
		}
		if err := websocket.ValidateOriginPatterns(cfg.AllowedOrigins); err != nil {
			problems = append(problems, "ROBOTELOS_GATEWAY_ALLOWED_ORIGINS: "+err.Error())
		}
	}
	if v := strings.TrimSpace(getenv("ROBOTELOS_GATEWAY_ENVIRONMENT")); v != "" {
		if !protocol.ValidEnvironment(v) {
			problems = append(problems, "ROBOTELOS_GATEWAY_ENVIRONMENT must be local, dev, stg or prod, not "+v)
		}
		cfg.Environment = v
	}
	if v := strings.TrimSpace(getenv("ROBOTELOS_GATEWAY_GOAL_ADMISSIONS_PER_MINUTE")); v != "" {
		if n, err := strconv.Atoi(v); err != nil || n < 1 || n > maxGoalAdmissionsPerMinute {
			problems = append(problems, fmt.Sprintf("ROBOTELOS_GATEWAY_GOAL_ADMISSIONS_PER_MINUTE must be a whole number from 1 to %d, not %s", maxGoalAdmissionsPerMinute, v))
		} else {
			cfg.GoalAdmissionsPerMinute = n
		}
	}
	if v := strings.TrimSpace(getenv("ROBOTELOS_GATEWAY_PERSONAL_AGENTS")); v != "" {
		for id := range strings.SplitSeq(v, ",") {
			if id = strings.TrimSpace(id); id == "" {
				problems = append(problems, "ROBOTELOS_GATEWAY_PERSONAL_AGENTS: an agent id is empty")
				break
			}
			cfg.PersonalAgents = append(cfg.PersonalAgents, id)
		}
		if cfg.Environment == "" {
			problems = append(problems, "ROBOTELOS_GATEWAY_PERSONAL_AGENTS needs ROBOTELOS_GATEWAY_ENVIRONMENT: an assistant is one per environment")
		}
	}
	if v := strings.TrimSpace(getenv("ROBOTELOS_GATEWAY_EFFECTS")); v != "" {
		if !protocol.ValidEffectsMode(v) {
			problems = append(problems, "ROBOTELOS_GATEWAY_EFFECTS must be sandbox or real, not "+v)
		}
		cfg.EffectsMode = v
	}
	if v := strings.TrimSpace(getenv("ROBOTELOS_GATEWAY_JWT_LABEL_CLAIMS")); v != "" {
		for name := range strings.SplitSeq(v, ",") {
			name = strings.TrimSpace(name)
			if name == "" {
				problems = append(problems, "ROBOTELOS_GATEWAY_JWT_LABEL_CLAIMS: a claim name is empty")
				break
			}
			cfg.JWTLabelClaims = append(cfg.JWTLabelClaims, name)
		}
		if cfg.JWTSecretFile == "" && cfg.JWTJWKSURL == "" {
			problems = append(problems, "ROBOTELOS_GATEWAY_JWT_LABEL_CLAIMS needs JWT authentication (ROBOTELOS_GATEWAY_JWT_SECRET_FILE or ROBOTELOS_GATEWAY_JWT_JWKS_URL)")
		}
	}
	if cfg.DiagAddr != "" {
		if err := diag.CheckAddr(cfg.DiagAddr, cfg.DiagAllowRemote); err != nil {
			problems = append(problems, "ROBOTELOS_GATEWAY_DIAG_ADDR: "+err.Error())
		}
	}
	dev, err := loadDevStore(getenv)
	if err != nil {
		problems = append(problems, err.Error())
	}
	cfg.devStore = dev
	for _, u := range []*string{&cfg.DatabaseURL, &cfg.WorkerDatabaseURL, &cfg.DataDatabaseURL} {
		bounded, err := pgdsn.DSNFromEnv(getenv, *u)
		if err != nil {
			problems = append(problems, err.Error())
			break
		}
		*u = bounded
	}
	if cfg.DatabaseURL == "" {
		problems = append(problems, "ROBOTELOS_GATEWAY_DATABASE_URL is required (the robotelos_app role)")
	}
	if cfg.WorkerDatabaseURL == "" {
		problems = append(problems, "ROBOTELOS_GATEWAY_WORKER_DATABASE_URL is required (the robotelos_worker role)")
	}
	if cfg.DataDatabaseURL != "" {
		if cfg.Environment == "" {
			problems = append(problems, "ROBOTELOS_GATEWAY_DATA_URL needs ROBOTELOS_GATEWAY_ENVIRONMENT: a released agent runs in one environment")
		}
		if cfg.Agent != AgentGoal {
			problems = append(problems, "ROBOTELOS_GATEWAY_DATA_URL needs ROBOTELOS_GATEWAY_AGENT=goal: released agents answer with the models of the goal agent")
		}
	}
	if cfg.A2A {
		if cfg.DataDatabaseURL == "" {
			problems = append(problems, "ROBOTELOS_GATEWAY_A2A needs ROBOTELOS_GATEWAY_DATA_URL: public agents are read from the released agents")
		}
		if cfg.PublicURL == "" {
			problems = append(problems, "ROBOTELOS_GATEWAY_A2A needs ROBOTELOS_GATEWAY_PUBLIC_URL: a card carries the address of the agent")
		}
		if cfg.Environment != protocol.EnvironmentDev && cfg.Environment != protocol.EnvironmentStg && cfg.Environment != protocol.EnvironmentProd {
			problems = append(problems, "ROBOTELOS_GATEWAY_A2A needs ROBOTELOS_GATEWAY_ENVIRONMENT to be dev, stg or prod: released agents exist in those only")
		}
	}
	hasJWT := cfg.JWTSecretFile != "" || cfg.JWTJWKSURL != ""
	if cfg.TokensFile == "" && !hasJWT {
		problems = append(problems, "authentication is required, the gateway will not start open: set ROBOTELOS_GATEWAY_TOKENS_FILE (development) or ROBOTELOS_GATEWAY_JWT_SECRET_FILE / ROBOTELOS_GATEWAY_JWT_JWKS_URL")
	}
	if cfg.JWTSecretFile != "" && cfg.JWTJWKSURL != "" {
		problems = append(problems, "set only one of ROBOTELOS_GATEWAY_JWT_SECRET_FILE and ROBOTELOS_GATEWAY_JWT_JWKS_URL")
	}
	if hasJWT && (cfg.JWTIssuer == "" || cfg.JWTAudience == "") {
		problems = append(problems, "ROBOTELOS_GATEWAY_JWT_ISSUER and ROBOTELOS_GATEWAY_JWT_AUDIENCE are required with JWT authentication")
	}
	if cfg.FleetID != "" {
		id, err := canonicalFleetID(cfg.FleetID)
		if err != nil {
			problems = append(problems, "ROBOTELOS_GATEWAY_FLEET_ID must be the fleet's id (a UUID)")
		}
		cfg.FleetID = id
	}
	if hasJWT {
		// A token names the environment and the fleet it is for; a gateway without both could only accept every token.
		if !jwtEnvironment(cfg.Environment) {
			problems = append(problems, "JWT authentication needs ROBOTELOS_GATEWAY_ENVIRONMENT to be dev, stg or prod: a token names the environment it is for")
		}
		if cfg.FleetID == "" {
			problems = append(problems, "JWT authentication needs ROBOTELOS_GATEWAY_FLEET_ID: a token names the fleet it is for")
		}
	}
	if cfg.Environment == protocol.EnvironmentProd {
		if cfg.JWTSecretFile != "" {
			problems = append(problems, "a prod gateway verifies only published keys: set ROBOTELOS_GATEWAY_JWT_JWKS_URL, not ROBOTELOS_GATEWAY_JWT_SECRET_FILE")
		}
		if cfg.TokensFile != "" {
			problems = append(problems, "a prod gateway does not accept development tokens: unset ROBOTELOS_GATEWAY_TOKENS_FILE")
		}
	}
	problems = loadShutdown(getenv, &cfg, problems)
	if len(problems) > 0 {
		return Config{}, errors.New("gateway configuration: " + strings.Join(problems, "; "))
	}
	return cfg, nil
}

// LoadTokens reads the development tokens file:
//
//	{"tokens": {"a-long-random-token": {"id": "par_alice", "account": "acct_1", "display": "Alice"}}}
//
// Every principal needs an id and an account, because conversations belong to
// the account of the principal that creates them.
func LoadTokens(path string) (map[string]server.Principal, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read tokens file: %w", err)
	}
	var f struct {
		Tokens map[string]struct {
			ID      string `json:"id"`
			Account string `json:"account"`
			Display string `json:"display"`
		} `json:"tokens"`
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("parse tokens file %s: %w", path, err)
	}
	if len(f.Tokens) == 0 {
		return nil, fmt.Errorf("tokens file %s lists no tokens", path)
	}
	out := make(map[string]server.Principal, len(f.Tokens))
	for tok, p := range f.Tokens {
		switch {
		case len(tok) < 8:
			return nil, fmt.Errorf("tokens file %s: a token is shorter than 8 characters", path)
		case p.ID == "" || p.Account == "":
			return nil, fmt.Errorf("tokens file %s: every token needs an id and an account", path)
		}
		out[tok] = server.Principal{ID: p.ID, Account: p.Account, Display: p.Display}
	}
	return out, nil
}

// Authenticator builds the authentication the configuration asks for: the JWT
// provider and/or the development tokens, tried in that order.
func (c Config) Authenticator() (auth.Authenticator, error) {
	var providers []auth.Authenticator
	if c.JWTSecretFile != "" || c.JWTJWKSURL != "" {
		j, err := c.jwt()
		if err != nil {
			return nil, err
		}
		providers = append(providers, j)
	}
	if c.TokensFile != "" {
		tokens, err := LoadTokens(c.TokensFile)
		if err != nil {
			return nil, err
		}
		providers = append(providers, auth.Static(tokens))
	}
	if len(providers) == 0 {
		return nil, errors.New("gateway: no authentication configured")
	}
	return auth.Chain(providers...), nil
}

// jwt builds the JWT authenticator of the configuration. Its audience names the environment and the fleet of this
// gateway; without either it is not built, so no gateway falls back to the bare base audience.
func (c Config) jwt() (auth.Authenticator, error) {
	if !jwtEnvironment(c.Environment) {
		return nil, errors.New("gateway: JWT authentication needs the environment dev, stg or prod")
	}
	fleetID, err := canonicalFleetID(c.FleetID)
	if err != nil || fleetID != c.FleetID {
		return nil, errors.New("gateway: JWT authentication needs the fleet id (a UUID in canonical form)")
	}
	if c.Environment == protocol.EnvironmentProd && c.JWTSecretFile != "" {
		return nil, errors.New("gateway: a prod gateway verifies only published keys, not a shared secret")
	}
	audience := c.JWTAudience + ":" + c.Environment + ":" + fleetID
	jc := auth.JWTConfig{JWKSURL: c.JWTJWKSURL, Issuer: c.JWTIssuer, Audience: audience, LabelClaims: c.JWTLabelClaims}
	if c.JWTSecretFile != "" {
		secret, err := os.ReadFile(c.JWTSecretFile)
		if err != nil {
			return nil, fmt.Errorf("read the JWT secret: %w", err)
		}
		jc.Secret = bytes.TrimSpace(secret)
	}
	return auth.JWT(jc)
}

// IdentityAuthenticator verifies the end user's own token in X-Auth-Identity. It is nil, and the header is
// ignored, unless label claims are configured: without them the token would add nothing.
func (c Config) IdentityAuthenticator() (auth.Authenticator, error) {
	if len(c.JWTLabelClaims) == 0 {
		return nil, nil
	}
	return c.jwt()
}

// jwtEnvironment reports whether a token can be issued for the environment: local has no control plane environment.
func jwtEnvironment(environment string) bool {
	return environment == protocol.EnvironmentDev || environment == protocol.EnvironmentStg || environment == protocol.EnvironmentProd
}

// canonicalFleetID returns the fleet id in the lower-case form the control plane writes into a token's audience. Only the
// plain 36-character form is accepted.
func canonicalFleetID(id string) (string, error) {
	if len(id) != 36 {
		return "", errors.New("not a UUID")
	}
	parsed, err := uuid.Parse(id)
	if err != nil {
		return "", fmt.Errorf("not a UUID: %w", err)
	}
	return parsed.String(), nil
}
