// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package devstack

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/robotelos/robotelos/db"
	"github.com/robotelos/robotelos/runtime/internal/cliconfig"
	"github.com/robotelos/robotelos/runtime/internal/dataplane"
	"github.com/robotelos/robotelos/runtime/internal/gateway"
	"github.com/robotelos/robotelos/runtime/internal/persistence/postgres"
)

// Options configures the local stack. Zero values take the defaults from withDefaults.
type Options struct {
	// ConfigPath is the robotelos config file the new context is written to.
	ConfigPath string
	// StateDir keeps the generated secrets, the gateway token file and the env file for Docker.
	StateDir string
	// ContextName is the context the stack registers and makes current.
	ContextName string

	PostgresPort  int    // host port on 127.0.0.1; 5433 avoids a local PostgreSQL on 5432
	ContainerName string // Docker container running PostgreSQL
	VolumeName    string // Docker volume with the data, kept across restarts
	Image         string
	HTTPAddr      string // gateway HTTP with SSE and WebSocket
	GRPCAddr      string // gateway gRPC; "off" disables it
	// SandboxAddr is where the sandbox of the table and the taxi listens (loopback only); "off" starts none. It is started with the goal agent.
	SandboxAddr string
}

func (o Options) withDefaults() Options {
	if o.PostgresPort == 0 {
		o.PostgresPort = 5433
	}
	if o.ContainerName == "" {
		o.ContainerName = "robotelos-dev-postgres"
	}
	if o.VolumeName == "" {
		o.VolumeName = "robotelos-dev-pgdata"
	}
	if o.Image == "" {
		o.Image = "postgres:16-alpine"
	}
	if o.HTTPAddr == "" {
		o.HTTPAddr = "127.0.0.1:8787"
	}
	if o.GRPCAddr == "" {
		o.GRPCAddr = "127.0.0.1:8788"
	}
	if o.SandboxAddr == "" {
		o.SandboxAddr = "127.0.0.1:8793"
	}
	if o.ContextName == "" {
		o.ContextName = "dev"
	}
	return o
}

const (
	appRole    = "robotelos_dev_app"    // login role of the gateway; member of robotelos_app (row level security applies)
	workerRole = "robotelos_dev_worker" // login role of the turn worker; member of robotelos_worker
	engineRole = "robotelos_dev_engine" // login role of the engine; member of robotelos_engine
	dbName     = "robotelos"
)

func (o Options) envFile() string           { return filepath.Join(o.StateDir, "postgres.env") }
func (o Options) tokensFile() string        { return filepath.Join(o.StateDir, "gateway-tokens.json") }
func (o Options) tokenFile() string         { return filepath.Join(o.StateDir, "token") }
func (o Options) usersFile() string         { return filepath.Join(o.StateDir, "users.json") }
func (o Options) superURL(pw string) string { return roleURL(o.PostgresPort, "postgres", pw) }

// roleURL builds a connection URL on the loopback interface. Passwords are lowercase hex, so no escaping is needed.
func roleURL(port int, user, pw string) string {
	return fmt.Sprintf("postgres://%s:%s@127.0.0.1:%d/%s?sslmode=disable", user, pw, port, dbName)
}

// Up starts PostgreSQL in Docker, applies the migrations, sets up the local roles,
// registers the context, and runs the gateway until ctx is cancelled. Cancelling
// stops only the gateway: the database keeps running for the next start.
func Up(ctx context.Context, o Options, logger *slog.Logger, stdout io.Writer) error {
	o = o.withDefaults()
	if err := requireSandboxBuild(); err != nil {
		return err
	}
	if err := preflight(ctx, o, DefaultProbes()); err != nil {
		return err
	}
	st, err := LoadOrCreateState(o.StateDir)
	if err != nil {
		return err
	}
	if err := writeEnvFile(o, st); err != nil {
		return err
	}
	if err := ensureContainer(ctx, o); err != nil {
		return err
	}
	logger.Info("waiting for PostgreSQL", "port", o.PostgresPort)
	if err := waitForPostgres(ctx, o.superURL(st.PostgresPassword), 90*time.Second); err != nil {
		return err
	}

	if err := prepareDatabase(ctx, o, st); err != nil {
		return err
	}
	if err := writeSecret(o.tokensFile(), tokensDocument(st.Token)); err != nil {
		return err
	}
	if err := writeSecret(o.tokenFile(), []byte(st.Token+"\n")); err != nil {
		return err
	}
	if err := writeSecret(o.usersFile(), usersDocument(st.Token)); err != nil {
		return err
	}
	if err := registerContext(o); err != nil {
		return err
	}

	cfg, err := gatewayConfig(o, st)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "\nRobotelos local stack is starting.\n")
	_, _ = fmt.Fprintf(stdout, "  HTTP (SSE, WebSocket) http://%s\n", o.HTTPAddr)
	if cfg.GRPCAddr != "" {
		_, _ = fmt.Fprintf(stdout, "  gRPC                  %s\n", cfg.GRPCAddr)
	}
	_, _ = fmt.Fprintf(stdout, "  PostgreSQL            127.0.0.1:%d (container %s)\n", o.PostgresPort, o.ContainerName)
	_, _ = fmt.Fprintf(stdout, "  context               %s (current; token in %s)\n", o.ContextName, o.tokenFile())
	_, _ = fmt.Fprintf(stdout, "\nTry it:  robotelos context current   (then any client with the token)\n")
	_, _ = fmt.Fprintf(stdout, "Stop the stack with Ctrl-C. The database keeps running; stop it with: robotelos dev down\n\n")
	if cfg.Agent != gateway.AgentGoal {
		return gateway.Run(ctx, cfg, logger)
	}
	return runWithEngine(ctx, o, st, cfg, logger, stdout)
}

// Down stops and removes the PostgreSQL container. With removeData the volume with the
// data is removed too. The state directory and the context stay, so the next Up reuses them.
func Down(ctx context.Context, o Options, removeData bool, stdout io.Writer) error {
	o = o.withDefaults()
	if err := requireDocker(ctx); err != nil {
		return err
	}
	status, err := containerStatus(ctx, o.ContainerName)
	if err != nil {
		return err
	}
	if status != "" {
		if _, err := docker(ctx, "rm", "-f", o.ContainerName); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(stdout, "removed container %s\n", o.ContainerName)
	} else {
		_, _ = fmt.Fprintf(stdout, "container %s does not exist\n", o.ContainerName)
	}
	if removeData {
		if _, err := docker(ctx, "volume", "rm", "-f", o.VolumeName); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(stdout, "removed volume %s\n", o.VolumeName)
	}
	return nil
}

// Status reports the container state and the context the stack registers.
func Status(ctx context.Context, o Options, stdout io.Writer) error {
	o = o.withDefaults()
	if err := requireDocker(ctx); err != nil {
		return err
	}
	status, err := containerStatus(ctx, o.ContainerName)
	if err != nil {
		return err
	}
	if status == "" {
		status = "not created (run robotelos dev up)"
	}
	_, _ = fmt.Fprintf(stdout, "PostgreSQL container %s: %s\n", o.ContainerName, status)
	_, _ = fmt.Fprintf(stdout, "gateway HTTP %s, gRPC %s (only while robotelos dev up is running)\n", o.HTTPAddr, o.GRPCAddr)
	return nil
}

func requireDocker(ctx context.Context) error {
	if _, err := docker(ctx, "version", "--format", "{{.Server.Version}}"); err != nil {
		return fmt.Errorf("the local stack needs Docker, which is not running or not installed: %w", err)
	}
	return nil
}

// containerStatus returns the Docker state of the container, or "" when it does not exist.
func containerStatus(ctx context.Context, name string) (string, error) {
	out, err := docker(ctx, "inspect", "-f", "{{.State.Status}}", name)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "no such") {
			return "", nil
		}
		return "", err
	}
	return out, nil
}

// ensureContainer makes sure the PostgreSQL container runs on the requested port.
func ensureContainer(ctx context.Context, o Options) error {
	status, err := containerStatus(ctx, o.ContainerName)
	if err != nil {
		return err
	}
	switch status {
	case "":
		_, err := docker(ctx, dockerRunArgs(o)...)
		return err
	case "running":
		port, err := publishedPort(ctx, o.ContainerName)
		if err != nil {
			return err
		}
		if port != o.PostgresPort {
			return fmt.Errorf("container %s already publishes port %d, not %d; run robotelos dev down, or pass --postgres-port %d",
				o.ContainerName, port, o.PostgresPort, port)
		}
		return nil
	default: // exited, created, paused: start it again
		_, err := docker(ctx, "start", o.ContainerName)
		return err
	}
}

// dockerRunArgs builds the command that creates the container. The password is read from
// the env file, so it does not appear in the process list or in the Docker command history.
func dockerRunArgs(o Options) []string {
	return []string{
		"run", "-d",
		"--name", o.ContainerName,
		"--env-file", o.envFile(),
		"-p", fmt.Sprintf("127.0.0.1:%d:5432", o.PostgresPort),
		"-v", o.VolumeName + ":/var/lib/postgresql/data",
		o.Image,
	}
}

// publishedPort returns the host port a running container publishes for PostgreSQL.
func publishedPort(ctx context.Context, name string) (int, error) {
	out, err := docker(ctx, "port", name, "5432")
	if err != nil {
		return 0, err
	}
	port, err := parsePublishedPort(out)
	if err != nil {
		return 0, fmt.Errorf("container %s: %w", name, err)
	}
	return port, nil
}

// parsePublishedPort reads the host port from the output of "docker port", such as "127.0.0.1:5433" or "[::1]:5433".
func parsePublishedPort(out string) (int, error) {
	first, _, _ := strings.Cut(out, "\n")
	_, after, ok := strings.CutLast(first, ":")
	if !ok {
		return 0, fmt.Errorf("cannot read the published port from %q", out)
	}
	port, err := strconv.Atoi(strings.TrimSpace(after))
	if err != nil {
		return 0, fmt.Errorf("cannot read the published port from %q", out)
	}
	return port, nil
}

func writeEnvFile(o Options, st State) error {
	body := fmt.Sprintf("POSTGRES_PASSWORD=%s\nPOSTGRES_DB=%s\n", st.PostgresPassword, dbName)
	return writeSecret(o.envFile(), []byte(body))
}

// waitForPostgres retries until the database accepts a connection or the timeout passes.
func waitForPostgres(ctx context.Context, url string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		store, err := postgres.Open(ctx, url)
		if err == nil {
			_ = store.Close()
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("PostgreSQL did not become ready within %s: %w", timeout, err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

// prepareDatabase applies the embedded migrations as the database owner, then creates the
// two login roles the gateway uses. The migrations create the group roles robotelos_app and
// robotelos_worker; the login roles are members of them, so row level security applies to the gateway.
func prepareDatabase(ctx context.Context, o Options, st State) error {
	store, err := postgres.Open(ctx, o.superURL(st.PostgresPassword))
	if err != nil {
		return err
	}
	defer func() { _ = store.Close() }()
	if err := store.MigrateFS(ctx, db.Migrations, "migrations"); err != nil {
		return err
	}
	for _, stmt := range roleStatements(st) {
		if err := store.Exec(ctx, stmt); err != nil {
			return fmt.Errorf("set up local roles: %w", err)
		}
	}
	return nil
}

// roleStatements creates the login roles if needed and sets their passwords from the state,
// so a restart with the same state finds the same passwords. Passwords are hex, checked by validate.
func roleStatements(st State) []string {
	var out []string
	for _, r := range []struct{ login, group, pw string }{
		{appRole, "robotelos_app", st.AppPassword},
		{workerRole, "robotelos_worker", st.WorkerPassword},
		{engineRole, "robotelos_engine", st.EnginePassword},
	} {
		out = append(out,
			fmt.Sprintf("DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = '%s') THEN CREATE ROLE %s; END IF; END $$", r.login, r.login),
			fmt.Sprintf("ALTER ROLE %s LOGIN NOSUPERUSER NOBYPASSRLS PASSWORD '%s'", r.login, r.pw),
			fmt.Sprintf("GRANT %s TO %s", r.group, r.login),
		)
	}
	return out
}

// DevUser is a development identity besides the developer: a person with an account of their own,
// so that a console can show that one person does not see another one's conversations.
type DevUser struct {
	Name    string `json:"name"`
	Token   string `json:"token"`
	ID      string `json:"-"`
	Account string `json:"-"`
}

// devUsers are Alice and Bob. Their tokens come from the stack's secret, so they are the same on
// every start and differ between stacks.
func devUsers(secret string) []DevUser {
	mk := func(name, id, account string) DevUser {
		sum := sha256.Sum256([]byte(secret + ":" + id))
		return DevUser{Name: name, Token: hex.EncodeToString(sum[:16]), ID: id, Account: account}
	}
	return []DevUser{mk("Alice", "par_alice", "acct_alice"), mk("Bob", "par_bob", "acct_bob")}
}

// usersDocument is the file the console reads to sign in as Alice or Bob.
func usersDocument(secret string) []byte {
	raw, _ := json.MarshalIndent(devUsers(secret), "", "  ")
	return raw
}

// tokensDocument is the gateway's token file: the development principal and Alice and Bob.
func tokensDocument(token string) []byte {
	tokens := map[string]any{
		token: map[string]string{"id": devPrincipalID, "account": devAccount, "display": devDisplay},
	}
	for _, u := range devUsers(token) {
		tokens[u.Token] = map[string]string{"id": u.ID, "account": u.Account, "display": u.Name}
	}
	doc := map[string]any{"tokens": tokens}
	raw, _ := json.MarshalIndent(doc, "", "  ")
	return raw
}

// registerContext adds the local instance to the config file and makes it current, like kubectl does.
func registerContext(o Options) error {
	f, err := cliconfig.Load(o.ConfigPath)
	if err != nil {
		return err
	}
	abs, err := filepath.Abs(o.tokenFile())
	if err != nil {
		return fmt.Errorf("resolve token file: %w", err)
	}
	if err := f.SetContext(o.ContextName, cliconfig.Cluster{Server: "http://" + o.HTTPAddr}, cliconfig.User{TokenFile: abs}, ""); err != nil {
		return err
	}
	if err := f.UseContext(o.ContextName); err != nil {
		return err
	}
	return cliconfig.Save(o.ConfigPath, f)
}

// lookupEnv reads the process environment; a test replaces it.
var lookupEnv = os.Getenv

// gatewayConfig builds the gateway configuration through its own loader, so the local
// stack gets the same defaults and validation as a deployed gateway. The development stack
// serves the mock agent unless ROBOTELOS_GATEWAY_AGENT says goal, in which case the models of the
// goal agent (ROBOTELOS_MODELS_*) must be given, exactly as for a deployed gateway.
func gatewayConfig(o Options, st State) (gateway.Config, error) {
	env := map[string]string{
		"ROBOTELOS_GATEWAY_DATABASE_URL":        roleURL(o.PostgresPort, appRole, st.AppPassword),
		"ROBOTELOS_GATEWAY_WORKER_DATABASE_URL": roleURL(o.PostgresPort, workerRole, st.WorkerPassword),
		"ROBOTELOS_GATEWAY_TOKENS_FILE":         o.tokensFile(),
		"ROBOTELOS_GATEWAY_HTTP_ADDR":           o.HTTPAddr,
		"ROBOTELOS_GATEWAY_GRPC_ADDR":           o.GRPCAddr,
		"ROBOTELOS_GATEWAY_INSPECT":             "true",    // the evaluation judges the state of the system through it
		"ROBOTELOS_GATEWAY_ENVIRONMENT":         "local",   // the local stack says what it is
		"ROBOTELOS_GATEWAY_EFFECTS":             "sandbox", // its effects are simulated
	}
	env["ROBOTELOS_GATEWAY_AGENT"] = gateway.AgentMock
	for _, k := range []string{"ROBOTELOS_GATEWAY_AGENT", "ROBOTELOS_MODELS_OLLAMA_URL", "ROBOTELOS_MODELS_INTERPRETER", "ROBOTELOS_MODELS_NARRATOR", "ROBOTELOS_MODELS_PLANNER", "ROBOTELOS_MODELS_TIMEOUT"} {
		if v := lookupEnv(k); v != "" {
			env[k] = v
		}
	}
	return gateway.LoadConfig(func(k string) string { return env[k] })
}

// docker runs the Docker CLI and returns its trimmed stdout. A failure includes stderr.
func docker(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	var out, errOut bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	if err := cmd.Run(); err != nil {
		if _, ok := errors.AsType[*exec.ExitError](err); ok {
			return "", fmt.Errorf("docker %s: %s", args[0], strings.TrimSpace(errOut.String()))
		}
		return "", fmt.Errorf("docker %s: %w", args[0], err)
	}
	return strings.TrimSpace(out.String()), nil
}

// DefaultStateDir is the directory next to the config file: ~/.robotelos/dev.
func DefaultStateDir(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), "dev")
}

// ContainerState returns the Docker state of the PostgreSQL container, or "" when it does not exist.
func ContainerState(ctx context.Context, o Options) (string, error) {
	if err := requireDocker(ctx); err != nil {
		return "", err
	}
	return containerStatus(ctx, o.withDefaults().ContainerName)
}

// engineConfig is the configuration of the engine of the local stack, built by the engine's own loader from what the gateway runs with:
// the same database as the engine's login role, the sandbox as the provider of the table and the taxi, the capabilities that exist for
// tests (the ride that waits for a yes) only when the operator asks (ROBOTELOS_ENGINE_TEST_CAPABILITIES=true), and the operator's models (ROBOTELOS_MODELS_*). The zone is ROBOTELOS_ENGINE_ZONE, else UTC.
func engineConfig(o Options, st State, sandboxURL string) (dataplane.EngineConfig, error) {
	env := map[string]string{
		"ROBOTELOS_ENGINE_DATABASE_URL":     roleURL(o.PostgresPort, engineRole, st.EnginePassword),
		"ROBOTELOS_ENGINE_APP_DATABASE_URL": roleURL(o.PostgresPort, appRole, st.AppPassword),
		"ROBOTELOS_ENGINE_OWNER":            fmt.Sprintf("dev-%d", os.Getpid()),
	}
	if sandboxURL != "" {
		env["ROBOTELOS_ENGINE_RESTAURANT_URL"] = sandboxURL
		env["ROBOTELOS_ENGINE_TAXI_URL"] = sandboxURL
	}
	for _, k := range []string{"ROBOTELOS_ENGINE_ZONE", "ROBOTELOS_ENGINE_INPUT_TTL", "ROBOTELOS_MODELS_OLLAMA_URL", "ROBOTELOS_MODELS_INTERPRETER", "ROBOTELOS_MODELS_NARRATOR", "ROBOTELOS_MODELS_PLANNER", "ROBOTELOS_MODELS_TIMEOUT", "ROBOTELOS_MODELS_PROVIDER", "ROBOTELOS_ENGINE_TEST_CAPABILITIES"} {
		if v := lookupEnv(k); v != "" {
			env[k] = v
		}
	}
	return dataplane.LoadEngineConfig(func(k string) string { return env[k] })
}

// runWithEngine runs the gateway of a goal agent together with what its work needs: the sandbox for the table and the taxi, and the
// engine that plans and sends. The goal agent answers at once and hands the work to the engine, so a gateway alone would take requests and
// never do them. If one of the parts stops, the others stop and the first error is returned: a local stack never runs half.
func runWithEngine(ctx context.Context, o Options, st State, cfg gateway.Config, logger *slog.Logger, stdout io.Writer) error {
	sandboxURL, stopSandbox, err := startSandbox(o.SandboxAddr)
	if err != nil {
		return err
	}
	defer stopSandbox()
	ecfg, err := engineConfig(o, st, sandboxURL)
	if err != nil {
		return err
	}
	if sandboxURL != "" {
		_, _ = fmt.Fprintf(stdout, "  sandbox providers     %s (the table and the taxi; effects at %s/v1/effects)\n", sandboxURL, sandboxURL)
	}
	_, _ = fmt.Fprintf(stdout, "  engine                %s, zone %s, models %s\n\n", ecfg.Owner, ecfg.Zone, ecfg.Models.Planner.Name)

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	errs := make(chan error, 2)
	go func() { errs <- dataplane.RunEngine(ctx, ecfg, logger) }()
	go func() { errs <- gateway.Run(ctx, cfg, logger) }()
	first := <-errs
	cancel()
	<-errs //nolint:errcheck // the value is the error of a goroutine that was already reported
	return first
}
