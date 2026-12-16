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
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/robotelos/robotelos/internal/version"
	"github.com/robotelos/robotelos/runtime/internal/cliconfig"
)

// Options configures the local stack. Zero values take the defaults from withDefaults.
type Options struct {
	// ConfigPath is the robotelos config file the new context is written to.
	ConfigPath string
	// StateDir keeps the generated secrets, the gateway token file, the env file for Docker and the files of the processes:
	// config/, logs/, run/ (pid file) and credentials/.
	StateDir string
	// ContextName is the context the stack registers and makes current.
	ContextName string

	PostgresPort  int    // host port on 127.0.0.1; 5433 avoids a local PostgreSQL on 5432
	ContainerName string // Docker container running PostgreSQL
	VolumeName    string // Docker volume with the data, kept across restarts
	Image         string
	HTTPAddr      string // gateway HTTP with SSE and WebSocket
	GRPCAddr      string // gateway gRPC; "off" disables it
	// DatabaseURL is an existing PostgreSQL, given as the owner's URL (the CLI reads it from --database-url-file or
	// ROBOTELOS_DEV_DATABASE_URL, never from a flag value). With it no container is created. The login URLs of the
	// processes are derived from it (same host and database, the login roles of the stack).
	DatabaseURL string
	// SandboxAddr is where the sandbox of the table and the taxi listens (loopback only); "off" starts none. Only a devtools build has
	// the sandbox; it runs in the CLI process, next to the supervised data plane, and only with the goal agent.
	SandboxAddr string

	// ExeDir is where the server binaries are looked for first; default: next to the running executable.
	ExeDir string
	// LookPath finds a binary on PATH; default exec.LookPath.
	LookPath func(string) (string, error)
	// Own is the version of this CLI that the server binaries must match; default version.Get().
	Own version.Info
	// Grace is how long a child gets to stop after the stop signal before it is killed; default 10s.
	Grace time.Duration

	// waitDatabase waits until PostgreSQL accepts connections at addr; a test replaces it.
	waitDatabase func(ctx context.Context, addr string) error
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
	if o.LookPath == nil {
		o.LookPath = exec.LookPath
	}
	if o.Own.Version == "" {
		o.Own = version.Get()
	}
	if o.Grace == 0 {
		o.Grace = 10 * time.Second
	}
	if o.ExeDir == "" {
		if exe, err := os.Executable(); err == nil {
			o.ExeDir = filepath.Dir(exe)
		}
	}
	if o.waitDatabase == nil {
		o.waitDatabase = waitForTCP
	}
	return o
}

const (
	appRole    = "robotelos_dev_app"    // login role of the gateway; member of robotelos_app (row level security applies)
	workerRole = "robotelos_dev_worker" // login role of the turn worker; member of robotelos_worker
	engineRole = "robotelos_dev_engine" // login role of the engine; member of robotelos_engine
	dbName     = "robotelos"
)

func (o Options) envFile() string    { return filepath.Join(o.StateDir, "postgres.env") }
func (o Options) tokensFile() string { return filepath.Join(o.StateDir, "gateway-tokens.json") }
func (o Options) tokenFile() string  { return filepath.Join(o.StateDir, "token") }
func (o Options) usersFile() string  { return filepath.Join(o.StateDir, "users.json") }
func (o Options) configDir() string  { return filepath.Join(o.StateDir, "config") }
func (o Options) logDir() string     { return filepath.Join(o.StateDir, "logs") }
func (o Options) runDir() string     { return filepath.Join(o.StateDir, "run") }
func (o Options) pidFile() string    { return filepath.Join(o.runDir(), "dev.json") }
func (o Options) stopFile() string   { return filepath.Join(o.runDir(), "stop") }

// roleDir holds one password file per login role, for "robotelos-migrate roles --password-dir".
func (o Options) roleDir() string { return filepath.Join(o.StateDir, "credentials", "roles") }

// roleURL builds a connection URL on the loopback interface. Passwords are lowercase hex, so no escaping is needed.
func roleURL(port int, user, pw string) string {
	return fmt.Sprintf("postgres://%s:%s@127.0.0.1:%d/%s?sslmode=disable", user, pw, port, dbName)
}

// loginURL derives the URL of a login role from the owner's URL: same host, database and options, other user.
func loginURL(owner, user, pw string) (string, error) {
	u, err := url.Parse(owner)
	if err != nil {
		return "", errors.New("the database URL cannot be parsed")
	}
	u.User = url.UserPassword(user, pw)
	return u.String(), nil
}

// binaries are the server binaries that dev up runs.
const (
	migrateBinary   = "robotelos-migrate"
	dataPlaneBinary = "robotelos-data-plane"
)

// Up checks the server binaries, starts PostgreSQL in Docker (or uses Options.DatabaseURL), applies the migrations and creates
// the login roles with robotelos-migrate, registers the context, and supervises the data plane until ctx is cancelled or a
// child stops with an error. The CLI links no server code: every server part is a released binary that must match its version.
// Cancelling stops only the processes: the database keeps running for the next start.
func Up(ctx context.Context, o Options, logger *slog.Logger, stdout io.Writer) error {
	o = o.withDefaults()
	if err := requireSandboxBuild(); err != nil {
		return err
	}
	bins, err := resolveBinaries(ctx, o, migrateBinary, dataPlaneBinary)
	if err != nil {
		return err
	}
	// The claim comes first and is atomic: a second dev up is refused before it touches anything of the first one.
	sup := newSupervisor(o, logger)
	if err := sup.claim(ctx, o.DatabaseURL != ""); err != nil {
		return err
	}
	defer sup.release()
	// A stop marker for this claim ends the whole startup, not only the supervision: migrations and roles are children of this context.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	sup.watchStop(ctx, cancel)
	if err := upClaimed(ctx, o, bins, sup, logger, stdout); err != nil && !sup.stopSeen.Load() {
		return err
	}
	return nil
}

// upClaimed is the rest of Up, after the claim.
func upClaimed(ctx context.Context, o Options, bins map[string]string, sup *supervisor, logger *slog.Logger, stdout io.Writer) error {
	if o.DatabaseURL == "" {
		if err := preflight(ctx, o, DefaultProbes()); err != nil {
			return err
		}
	}
	st, err := LoadOrCreateState(o.StateDir)
	if err != nil {
		return err
	}
	owner, dbAddr, err := ensureDatabase(ctx, o, st, logger)
	if err != nil {
		return err
	}
	logger.Info("waiting for PostgreSQL", "address", dbAddr)
	if err := o.waitDatabase(ctx, dbAddr); err != nil {
		return err
	}

	logins, err := prepareRoles(o, st)
	if err != nil {
		return err
	}
	migrateEnv := map[string]string{"ROBOTELOS_DATABASE_URL": owner}
	if err := sup.runOnce(ctx, "migrate", bins[migrateBinary], []string{"up"}, migrateEnv); err != nil {
		return err
	}
	roleArgs := []string{"roles", "--password-dir", o.roleDir(), "--wait", "90s"}
	for _, l := range logins {
		roleArgs = append(roleArgs, "--role", l.login+"="+l.group)
	}
	if err := sup.runOnce(ctx, "roles", bins[migrateBinary], roleArgs, migrateEnv); err != nil {
		return err
	}

	for _, w := range []struct {
		path string
		data []byte
	}{
		{o.tokensFile(), tokensDocument(st.Token)},
		{o.tokenFile(), []byte(st.Token + "\n")},
		{o.usersFile(), usersDocument(st.Token)},
	} {
		if err := writeSecret(w.path, w.data); err != nil {
			return err
		}
	}
	if err := registerContext(o); err != nil {
		return err
	}

	sandboxURL := ""
	if lookupEnv("ROBOTELOS_GATEWAY_AGENT") == "goal" {
		url, stop, err := startSandbox(o.SandboxAddr)
		if err != nil {
			return err
		}
		defer stop()
		sandboxURL = url
	}
	env, err := dataPlaneEnv(o, owner, logins, sandboxURL)
	if err != nil {
		return err
	}
	confPath := filepath.Join(o.configDir(), "data-plane.env")
	if err := writeSecret(confPath, envFileBody(env)); err != nil {
		return err
	}
	spec := Spec{Name: "data-plane", Path: bins[dataPlaneBinary], Env: env, LogPath: filepath.Join(o.logDir(), "data-plane.log")}

	_, _ = fmt.Fprintf(stdout, "\nRobotelos local stack is starting.\n")
	_, _ = fmt.Fprintf(stdout, "  HTTP (SSE, WebSocket) http://%s\n", o.HTTPAddr)
	if !strings.EqualFold(o.GRPCAddr, "off") {
		_, _ = fmt.Fprintf(stdout, "  gRPC                  %s\n", o.GRPCAddr)
	}
	_, _ = fmt.Fprintf(stdout, "  PostgreSQL            %s\n", dbAddr)
	_, _ = fmt.Fprintf(stdout, "  data plane            %s (config %s, log %s)\n", spec.Path, confPath, spec.LogPath)
	_, _ = fmt.Fprintf(stdout, "  context               %s (current; token in %s)\n", o.ContextName, o.tokenFile())
	_, _ = fmt.Fprintf(stdout, "\nTry it:  robotelos context current   (then any client with the token)\n")
	_, _ = fmt.Fprintf(stdout, "Stop the stack with Ctrl-C or, from another terminal, robotelos dev down. The database keeps running until dev down.\n\n")
	return sup.run(ctx, []Spec{spec})
}

// ensureDatabase returns the owner's URL and the address to wait for: the given database, or the container's.
func ensureDatabase(ctx context.Context, o Options, st State, logger *slog.Logger) (owner, addr string, err error) {
	if o.DatabaseURL != "" {
		u, err := url.Parse(o.DatabaseURL)
		if err != nil || u.Host == "" {
			return "", "", errors.New("the database URL (--database-url-file or ROBOTELOS_DEV_DATABASE_URL) must be a postgres:// URL with a host")
		}
		host := u.Host
		if u.Port() == "" {
			host = net.JoinHostPort(u.Hostname(), "5432")
		}
		return o.DatabaseURL, host, nil
	}
	if err := writeEnvFile(o, st); err != nil {
		return "", "", err
	}
	if err := ensureContainer(ctx, o); err != nil {
		return "", "", err
	}
	logger.Info("PostgreSQL container ready", "container", o.ContainerName)
	return roleURL(o.PostgresPort, "postgres", st.PostgresPassword), fmt.Sprintf("127.0.0.1:%d", o.PostgresPort), nil
}

type loginRole struct{ login, group, password string }

// prepareRoles writes the password of each login role to credentials/roles (mode 0600), where robotelos-migrate reads it, so that the
// passwords stay out of the command line and the environment of the process list.
func prepareRoles(o Options, st State) ([]loginRole, error) {
	logins := []loginRole{
		{appRole, "robotelos_app", st.AppPassword},
		{workerRole, "robotelos_worker", st.WorkerPassword},
		{engineRole, "robotelos_engine", st.EnginePassword},
	}
	for _, l := range logins {
		if err := writeSecret(filepath.Join(o.roleDir(), l.login), []byte(l.password+"\n")); err != nil {
			return nil, err
		}
	}
	return logins, nil
}

// passthrough are the variables of the operator that reach the data plane, as the in-process gateway took them.
var passthrough = []string{
	"ROBOTELOS_GATEWAY_AGENT", "ROBOTELOS_MODELS_OLLAMA_URL", "ROBOTELOS_MODELS_INTERPRETER", "ROBOTELOS_MODELS_NARRATOR",
	"ROBOTELOS_MODELS_PLANNER", "ROBOTELOS_MODELS_TIMEOUT", "ROBOTELOS_MODELS_PROVIDER",
	"ROBOTELOS_ENGINE_ZONE", "ROBOTELOS_ENGINE_INPUT_TTL", "ROBOTELOS_ENGINE_TEST_CAPABILITIES",
}

// lookupEnv reads the process environment; a test replaces it.
var lookupEnv = os.Getenv

// dataPlaneEnv is the whole configuration of the data plane. It holds the NOBYPASSRLS login URLs and never the owner's URL: the
// data plane has no business with the schema, and a bypass of row level security would defeat tenant isolation.
func dataPlaneEnv(o Options, owner string, logins []loginRole, sandboxURL string) (map[string]string, error) {
	urls := map[string]string{}
	for _, l := range logins {
		u, err := loginURL(owner, l.login, l.password)
		if err != nil {
			return nil, err
		}
		urls[l.login] = u
	}
	env := map[string]string{
		"ROBOTELOS_DATAPLANE_ROLES":             "gateway",
		"ROBOTELOS_GATEWAY_DATABASE_URL":        urls[appRole],
		"ROBOTELOS_GATEWAY_WORKER_DATABASE_URL": urls[workerRole],
		"ROBOTELOS_GATEWAY_TOKENS_FILE":         o.tokensFile(),
		"ROBOTELOS_GATEWAY_HTTP_ADDR":           o.HTTPAddr,
		"ROBOTELOS_GATEWAY_GRPC_ADDR":           o.GRPCAddr,
		"ROBOTELOS_GATEWAY_INSPECT":             "true",    // the evaluation judges the state of the system through it
		"ROBOTELOS_GATEWAY_ENVIRONMENT":         "local",   // the local stack says what it is
		"ROBOTELOS_GATEWAY_EFFECTS":             "sandbox", // its effects are simulated
		"ROBOTELOS_GATEWAY_AGENT":               "mock",
	}
	for _, k := range passthrough {
		if v := lookupEnv(k); v != "" {
			env[k] = v
		}
	}
	if env["ROBOTELOS_GATEWAY_AGENT"] == "goal" {
		// The goal agent hands its work to the engine, so the data plane runs both roles. The sandbox providers of the table and
		// the taxi (devtools build only) are started by the CLI; the engine books into them.
		env["ROBOTELOS_DATAPLANE_ROLES"] = "gateway,engine"
		env["ROBOTELOS_ENGINE_DATABASE_URL"] = urls[engineRole]
		env["ROBOTELOS_ENGINE_APP_DATABASE_URL"] = urls[appRole]
		env["ROBOTELOS_ENGINE_OWNER"] = fmt.Sprintf("dev-%d", os.Getpid())
		if sandboxURL != "" {
			env["ROBOTELOS_ENGINE_RESTAURANT_URL"] = sandboxURL
			env["ROBOTELOS_ENGINE_TAXI_URL"] = sandboxURL
		}
	}
	return env, nil
}

// envFileBody renders KEY=VALUE lines, sorted, the config file of one process.
func envFileBody(env map[string]string) []byte {
	var b bytes.Buffer
	for _, k := range sortedKeys(env) {
		_, _ = fmt.Fprintf(&b, "%s=%s\n", k, env[k])
	}
	return b.Bytes()
}

// waitForTCP retries until addr accepts a connection, ctx ends or 90 seconds pass. A PostgreSQL container listens
// only when its initialization is finished.
func waitForTCP(ctx context.Context, addr string) error {
	return waitForTCPWithin(ctx, addr, 90*time.Second)
}

// waitForTCPWithin is waitForTCP with the time limit of the caller.
func waitForTCPWithin(ctx context.Context, addr string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var d net.Dialer
	for {
		c, err := d.DialContext(ctx, "tcp", addr)
		if err == nil {
			return c.Close()
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("PostgreSQL at %s did not become ready within %s: %w", addr, timeout, err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

// StopProcesses stops the processes of a running stack, in reverse order, through the pid file, so it works from another
// terminal. It is idempotent: with nothing running it says so and succeeds.
func StopProcesses(ctx context.Context, o Options, stdout io.Writer) error {
	o = o.withDefaults()
	return stopFromPidFile(ctx, o, stdout)
}

// Down stops the processes and then stops and removes the PostgreSQL container. With removeData the volume with the
// data is removed too. The state directory and the context stay, so the next Up reuses them.
func Down(ctx context.Context, o Options, removeData bool, stdout io.Writer) error {
	o = o.withDefaults()
	external := o.externalDatabase()
	if err := stopFromPidFile(ctx, o, stdout); err != nil {
		return err
	}
	if external {
		_, _ = fmt.Fprintln(stdout, "the database is external (--database-url-file or ROBOTELOS_DEV_DATABASE_URL): nothing to remove")
		return nil
	}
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

// Status reports the container state, the processes and the context the stack registers.
func Status(ctx context.Context, o Options, stdout io.Writer) error {
	o = o.withDefaults()
	if o.externalDatabase() {
		_, _ = fmt.Fprintln(stdout, "PostgreSQL: external (--database-url-file or ROBOTELOS_DEV_DATABASE_URL), not managed by dev")
	} else {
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
	}
	for _, line := range processLines(o) {
		_, _ = fmt.Fprintln(stdout, line)
	}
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

// DefaultStateDir is the directory next to the config file: ~/.robotelos/dev.
func DefaultStateDir(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), "dev")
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

// ContainerState returns the Docker state of the PostgreSQL container, or "" when it does not exist.
func ContainerState(ctx context.Context, o Options) (string, error) {
	if err := requireDocker(ctx); err != nil {
		return "", err
	}
	return containerStatus(ctx, o.withDefaults().ContainerName)
}
