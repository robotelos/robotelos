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
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robotelos/robotelos/cli/internal/cliconfig"
	"github.com/robotelos/robotelos/internal/version"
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

	// IssuerURL is the OIDC identity provider of the control plane's accounts role. dev up refuses to start without it.
	IssuerURL string
	// OIDCClientID is the client of the accounts role at the issuer; default robotelos-web.
	OIDCClientID string
	// OIDCClientSecret is that client's secret. It reaches the control plane only through its environment and its config file
	// (both owner-only), never through a command line, a log or the output.
	OIDCClientSecret string
	WebAddr          string   // accounts role HTTP: sign-in, web API, /healthz; 127.0.0.1 or localhost only
	FleetGRPCAddr    string   // fleet coordinator gRPC without TLS; loopback only
	ControlAPIAddr   string   // native Control API gRPC without TLS; loopback only; "off" disables it
	PlatformAdmins   []string // Robotelos user ids (UUIDs) that administer the platform; none: a random id no user has, so no administrator

	// ControlDatabaseURL is an existing PostgreSQL for the control plane (owner URL, from --control-database-url-file or
	// ROBOTELOS_DEV_CONTROL_DATABASE_URL). It must be another server than the data database. Empty means the control container.
	ControlDatabaseURL   string
	ControlPostgresPort  int    // host port of the control container on 127.0.0.1; default 5434
	ControlContainerName string // Docker container of the control database; default robotelos-dev-control-postgres
	ControlVolumeName    string // its volume; default robotelos-dev-control-pgdata

	// NoControlPlane runs the data plane alone, as before the control plane joined dev up.
	NoControlPlane bool
	// KeycloakPort is the host port of the built-in Keycloak on 127.0.0.1 (default 8081); only without IssuerURL.
	KeycloakPort          int
	KeycloakContainerName string        // default robotelos-dev-keycloak
	KeycloakImage         string        // default the pinned Keycloak release
	KeycloakReadyTimeout  time.Duration // how long up waits for its discovery document; default 3 minutes

	// waitDatabase waits until PostgreSQL accepts connections at addr; a test replaces it.
	waitDatabase func(ctx context.Context, addr string) error
	// probeIssuer checks that the issuer answers with its discovery document; a test replaces it.
	probeIssuer func(ctx context.Context, issuer string) error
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
	if o.OIDCClientID == "" {
		o.OIDCClientID = defaultOIDCClientID
	}
	if o.WebAddr == "" {
		o.WebAddr = defaultWebAddr
	}
	if o.FleetGRPCAddr == "" {
		o.FleetGRPCAddr = defaultFleetGRPCAddr
	}
	if o.ControlAPIAddr == "" {
		o.ControlAPIAddr = defaultControlAPIAddr
	}
	if o.ControlPostgresPort == 0 {
		o.ControlPostgresPort = 5434
	}
	if o.ControlContainerName == "" {
		o.ControlContainerName = "robotelos-dev-control-postgres"
	}
	if o.ControlVolumeName == "" {
		o.ControlVolumeName = "robotelos-dev-control-pgdata"
	}
	if o.KeycloakPort == 0 {
		o.KeycloakPort = defaultKeycloakPort
	}
	if o.KeycloakContainerName == "" {
		o.KeycloakContainerName = defaultKeycloakContainer
	}
	if o.KeycloakImage == "" {
		o.KeycloakImage = defaultKeycloakImage
	}
	if o.KeycloakReadyTimeout == 0 {
		o.KeycloakReadyTimeout = defaultKeycloakReady
	}
	if o.probeIssuer == nil {
		o.probeIssuer = fetchIssuer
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

// controlRoleDir holds the password files of the control plane's logins: the control server's roles call reads only these.
func (o Options) controlRoleDir() string {
	return filepath.Join(o.StateDir, "credentials", "control-roles")
}

// controlDBName is the database in the control plane's own container.
const controlDBName = "robotelos_control"

// pgContainer is one PostgreSQL container of the stack: the data database's, or the control plane's own.
type pgContainer struct {
	name, volume, envFile, image, db string
	port                             int
	control                          bool // its owner password is State.ControlPostgresPassword
}

func (o Options) dataContainer() pgContainer {
	return pgContainer{name: o.ContainerName, volume: o.VolumeName, envFile: o.envFile(), image: o.Image, db: dbName, port: o.PostgresPort}
}

func (o Options) controlContainer() pgContainer {
	return pgContainer{
		name: o.ControlContainerName, volume: o.ControlVolumeName, envFile: filepath.Join(o.StateDir, "control-postgres.env"),
		image: o.Image, db: controlDBName, port: o.ControlPostgresPort, control: true,
	}
}

func (c pgContainer) password(st State) string {
	if c.control {
		return st.ControlPostgresPassword
	}
	return st.PostgresPassword
}

// ownerURL is the owner's URL of the container on the loopback interface. Passwords are lowercase hex, so no escaping is needed.
func (c pgContainer) ownerURL(st State) string {
	return fmt.Sprintf("postgres://postgres:%s@127.0.0.1:%d/%s?sslmode=disable", c.password(st), c.port, c.db)
}

func (c pgContainer) addr() string { return fmt.Sprintf("127.0.0.1:%d", c.port) }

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

// Up checks the settings, the server binaries and the identity provider, starts PostgreSQL in Docker (or uses Options.DatabaseURL),
// applies the migrations and creates the login roles with robotelos-migrate, registers the context, and supervises the data plane
// and the control plane until ctx is cancelled or a child stops with an error. The CLI links no server code: every server part is a
// released binary that must match its version. Cancelling stops only the processes: the database keeps running for the next start.
func Up(ctx context.Context, o Options, logger *slog.Logger, stdout io.Writer) error {
	// Before the defaults: a control plane setting the person gave without an issuer is refused, not silently ignored.
	if err := refuseControlWithoutIssuer(o); err != nil {
		return err
	}
	o = o.withDefaults()
	if err := requireSandboxBuild(); err != nil {
		return err
	}
	names := []string{migrateBinary, dataPlaneBinary}
	if o.controlPlane() {
		if err := validateControlPlane(o); err != nil {
			return err
		}
		names = append(names, controlPlaneBinary)
	}
	bins, err := resolveBinaries(ctx, o, names...)
	if err != nil {
		return err
	}
	if o.builtinKeycloak() {
		if err := requireDocker(ctx); err != nil {
			return errNoDockerForKeycloak(err)
		}
	} else if o.controlPlane() {
		if err := checkIssuer(ctx, o.IssuerURL, o.probeIssuer); err != nil {
			return err
		}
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
		probes := DefaultProbes()
		probes.Issuer = o.probeIssuer // the one probe of these options, so that a test replaces it here too
		if err := preflight(ctx, o, probes); err != nil {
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
	var controlOwner, controlAddr string
	if o.controlPlane() {
		// Before any migration: a foreign container or volume of the control name is refused before the record is written.
		if controlOwner, controlAddr, err = ensureControlDatabase(ctx, o, &st, logger); err != nil {
			return err
		}
	}
	if o.builtinKeycloak() {
		// Early, so that Keycloak starts while the migrations run.
		if err := startKeycloak(ctx, o, &st, logger); err != nil {
			return err
		}
	}
	logger.Info("waiting for PostgreSQL", "address", dbAddr)
	if err := o.waitDatabase(ctx, dbAddr); err != nil {
		return err
	}
	logins, err := prepareRoles(o.roleDir(), dataLogins(st))
	if err != nil {
		return err
	}
	if err := migrateServer(ctx, sup, bins[migrateBinary], "", owner, o.roleDir(), logins); err != nil {
		return err
	}
	if o.controlPlane() {
		logger.Info("waiting for the control plane's PostgreSQL", "address", controlAddr)
		if err := o.waitDatabase(ctx, controlAddr); err != nil {
			return err
		}
		controlLogins, err := prepareRoles(o.controlRoleDir(), controlLogins(st))
		if err != nil {
			return err
		}
		if err := migrateServer(ctx, sup, bins[migrateBinary], "control", controlOwner, o.controlRoleDir(), controlLogins); err != nil {
			return err
		}
	}
	builtin := o.builtinKeycloak()
	if builtin {
		if err := seedDevIdentity(ctx, sup, bins[migrateBinary], controlOwner, o, st); err != nil {
			return err
		}
		if err := writeSecret(o.devUserPasswordFile(), []byte(st.DevUserPassword+"\n")); err != nil {
			return err
		}
		logger.Info("waiting for Keycloak", "issuer", o.keycloakIssuer())
		if err := waitKeycloak(ctx, o); err != nil {
			return err
		}
		o.IssuerURL, o.OIDCClientSecret = o.keycloakIssuer(), st.KeycloakClientSecret
		o.PlatformAdmins = append([]string{st.DevUserID}, o.PlatformAdmins...)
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
	if err := secureDir(o.configDir()); err != nil {
		return err
	}
	confPath := filepath.Join(o.configDir(), "data-plane.env")
	if err := writeSecret(confPath, envFileBody(env)); err != nil {
		return err
	}
	specs := []Spec{{Name: "data-plane", Path: bins[dataPlaneBinary], Env: env, LogPath: filepath.Join(o.logDir(), "data-plane.log")}}

	_, _ = fmt.Fprintf(stdout, "\nRobotelos local stack is starting.\n")
	_, _ = fmt.Fprintf(stdout, "  HTTP (SSE, WebSocket) http://%s\n", o.HTTPAddr)
	if !strings.EqualFold(o.GRPCAddr, "off") {
		_, _ = fmt.Fprintf(stdout, "  gRPC                  %s\n", o.GRPCAddr)
	}
	_, _ = fmt.Fprintf(stdout, "  PostgreSQL            %s\n", dbAddr)
	_, _ = fmt.Fprintf(stdout, "  data plane            %s (config %s, log %s)\n", specs[0].Path, confPath, specs[0].LogPath)
	if o.controlPlane() {
		admins := o.PlatformAdmins
		if len(admins) == 0 {
			// The two settings go together, so without an administrator the control plane gets an id that no user can have.
			id, err := randomUUID()
			if err != nil {
				return err
			}
			admins = []string{id}
		}
		cpSpec, cpConf, err := prepareControlPlane(o, bins[controlPlaneBinary], controlOwner, st, admins)
		if err != nil {
			return err
		}
		specs = append(specs, cpSpec)
		_, _ = fmt.Fprintf(stdout, "  control plane         %s (config %s, log %s)\n", cpSpec.Path, cpConf, cpSpec.LogPath)
		_, _ = fmt.Fprintf(stdout, "  control PostgreSQL    %s\n", controlAddr)
		_, _ = fmt.Fprintf(stdout, "  web (sign-in, API)    http://%s\n", o.WebAddr)
		_, _ = fmt.Fprintf(stdout, "  fleet gRPC            %s\n", o.FleetGRPCAddr)
		if !off(o.ControlAPIAddr) {
			_, _ = fmt.Fprintf(stdout, "  Control API gRPC      %s\n", o.ControlAPIAddr)
		}
		_, _ = fmt.Fprintf(stdout, "  identity provider     %s\n", o.IssuerURL)
		if builtin {
			_, _ = fmt.Fprintf(stdout, "  Keycloak              container %s (recreated at each start: sign in again after a restart)\n", o.KeycloakContainerName)
			_, _ = fmt.Fprintf(stdout, "  dev user              %s (%s), password in %s\n", devUserName, devUserEmail, o.devUserPasswordFile())
			_, _ = fmt.Fprintf(stdout, "  sign in (CLI)         robotelos context set dev-admin --api %s --issuer %s --web http://%s --login --use, then robotelos login\n",
				o.ControlAPIAddr, o.IssuerURL, o.WebAddr)
		}
		if len(o.PlatformAdmins) == 0 {
			_, _ = fmt.Fprintf(stdout, "  platform admin        none (name one with --platform-admin <Robotelos user id>)\n")
		} else {
			_, _ = fmt.Fprintf(stdout, "  platform admin        %s\n", strings.Join(o.PlatformAdmins, ","))
		}
	}
	if !o.controlPlane() && !o.NoControlPlane {
		_, _ = fmt.Fprintf(stdout, "  control plane         not started: the data database is external and neither --issuer-url nor --control-database-url-file is given\n")
	}
	_, _ = fmt.Fprintf(stdout, "  context               %s (current; token in %s)\n", o.ContextName, o.tokenFile())
	_, _ = fmt.Fprintf(stdout, "\nTry it:  robotelos context current   (then any client with the token)\n")
	_, _ = fmt.Fprintf(stdout, "Stop the stack with Ctrl-C or, from another terminal, robotelos dev down. The database keeps running until dev down.\n\n")
	return sup.run(ctx, specs)
}

// migrateServer applies a chain ("" is the chain set of one database: engine and control) as the owner and creates the logins.
func migrateServer(ctx context.Context, sup *supervisor, migrate, chain, owner, roleDir string, logins []loginRole) error {
	env := map[string]string{"ROBOTELOS_DATABASE_URL": owner}
	name, upArgs := "migrate", []string{"up"}
	if chain != "" {
		name, upArgs = "migrate-"+chain, append(upArgs, chain)
	}
	if err := sup.runOnce(ctx, name, migrate, upArgs, env); err != nil {
		return err
	}
	roleArgs := []string{"roles", "--password-dir", roleDir, "--wait", "90s"}
	for _, l := range logins {
		roleArgs = append(roleArgs, "--role", l.login+"="+l.group)
	}
	rolesName := "roles"
	if chain != "" {
		rolesName = "roles-" + chain
	}
	return sup.runOnce(ctx, rolesName, migrate, roleArgs, env)
}

// externalURL checks an owner URL of an existing PostgreSQL and returns the address to wait for.
func externalURL(raw, source string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return "", fmt.Errorf("the database URL (%s) must be a postgres:// URL with a host", source)
	}
	if u.Port() == "" {
		return net.JoinHostPort(u.Hostname(), "5432"), nil
	}
	return u.Host, nil
}

const (
	dataURLSource    = "--database-url-file or ROBOTELOS_DEV_DATABASE_URL"
	controlURLSource = "--control-database-url-file or ROBOTELOS_DEV_CONTROL_DATABASE_URL"
)

// ensureDatabase returns the owner's URL and the address to wait for: the given database, or the container's.
func ensureDatabase(ctx context.Context, o Options, st State, logger *slog.Logger) (owner, addr string, err error) {
	if o.DatabaseURL != "" {
		addr, err := externalURL(o.DatabaseURL, dataURLSource)
		if err != nil {
			return "", "", err
		}
		return o.DatabaseURL, addr, nil
	}
	c := o.dataContainer()
	if err := writeEnvFile(c, st); err != nil {
		return "", "", err
	}
	if err := ensureContainer(ctx, c, "--postgres-port"); err != nil {
		return "", "", err
	}
	logger.Info("PostgreSQL container ready", "container", c.name)
	return c.ownerURL(st), c.addr(), nil
}

// ensureControlDatabase returns the owner's URL and address of the control plane's own PostgreSQL. With an external one it writes no
// record (an earlier record stays for dev down). With the container it refuses a container or volume of that name that the state does not
// record, then records the names in the state, and only then creates the container.
func ensureControlDatabase(ctx context.Context, o Options, st *State, logger *slog.Logger) (owner, addr string, err error) {
	if o.ControlDatabaseURL != "" {
		addr, err := externalURL(o.ControlDatabaseURL, controlURLSource)
		if err != nil {
			return "", "", err
		}
		return o.ControlDatabaseURL, addr, nil
	}
	c := o.controlContainer()
	want := ContainerRecord{Container: c.name, Volume: c.volume}
	if st.ControlContainer != want {
		if !st.ControlContainer.zero() {
			return "", "", fmt.Errorf("the state records the control database container %s (volume %s) of an earlier start; remove them with robotelos dev down --volumes first",
				st.ControlContainer.Container, st.ControlContainer.Volume)
		}
		status, err := containerStatus(ctx, c.name)
		if err != nil {
			return "", "", err
		}
		if status != "" {
			return "", "", fmt.Errorf("a container named %s exists that this stack did not create; remove or rename it, or give the control plane another PostgreSQL with %s", c.name, controlURLSource)
		}
		exists, err := volumeExists(ctx, c.volume)
		if err != nil {
			return "", "", err
		}
		if exists {
			return "", "", fmt.Errorf("a volume named %s exists that this stack did not create; dev down --volumes would delete it, so it is not used", c.volume)
		}
		st.ControlContainer = want
		if err := saveState(o.StateDir, *st); err != nil {
			return "", "", err
		}
	}
	if err := writeEnvFile(c, *st); err != nil {
		return "", "", err
	}
	if err := ensureContainer(ctx, c, "--control-postgres-port"); err != nil {
		return "", "", err
	}
	logger.Info("PostgreSQL container of the control plane ready", "container", c.name)
	return c.ownerURL(*st), c.addr(), nil
}

type loginRole struct{ login, group, password string }

func dataLogins(st State) []loginRole {
	return []loginRole{
		{appRole, "robotelos_app", st.AppPassword},
		{workerRole, "robotelos_worker", st.WorkerPassword},
		{engineRole, "robotelos_engine", st.EnginePassword},
	}
}

func controlLogins(st State) []loginRole {
	return []loginRole{
		{webRole, "robotelos_app", st.WebPassword},
		{controlRole, "robotelos_control", st.ControlPassword},
		{fleetRole, "robotelos_fleet", st.FleetPassword},
	}
}

// prepareRoles writes the password of each login role to dir (owner-only), where robotelos-migrate reads it, so that the passwords stay
// out of the command line and the environment of the process list.
func prepareRoles(dir string, logins []loginRole) ([]loginRole, error) {
	for _, l := range logins {
		if err := writeSecret(filepath.Join(dir, l.login), []byte(l.password+"\n")); err != nil {
			return nil, err
		}
	}
	return logins, nil
}

// passthrough are the variables of the operator that reach the data plane, as the in-process gateway took them.
var passthrough = []string{
	"ROBOTELOS_GATEWAY_AGENT", "ROBOTELOS_MODELS_OLLAMA_URL", "ROBOTELOS_MODELS_INTERPRETER", "ROBOTELOS_MODELS_NARRATOR",
	"ROBOTELOS_MODELS_PLANNER", "ROBOTELOS_MODELS_TIMEOUT", "ROBOTELOS_MODELS_NUM_CTX", "ROBOTELOS_MODELS_PROVIDER",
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
	deadline := time.Now().Add(90 * time.Second)
	var d net.Dialer
	for {
		c, err := d.DialContext(ctx, "tcp", addr)
		if err == nil {
			return c.Close()
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("PostgreSQL at %s did not become ready within 90s: %w", addr, err)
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

// Down stops the processes and then stops and removes the PostgreSQL containers. With removeData their volumes are removed too. For
// the control plane's container it uses only the names the state records (it needs no issuer, so it works from a second terminal), and
// it reads the state without creating it. The state directory and the context stay, so the next Up reuses them.
func Down(ctx context.Context, o Options, removeData bool, stdout io.Writer) error {
	o = o.withDefaults()
	external := o.externalDatabase()
	if err := stopFromPidFile(ctx, o, stdout); err != nil {
		return err
	}
	st, hasState, err := readState(o.StateDir)
	if err != nil {
		return fmt.Errorf("read the state to find the control database container: %w", err)
	}
	rec := st.ControlContainer
	if hasState && st.KeycloakContainer != "" {
		// The built-in Keycloak is removed whatever the databases are; without a record no Docker call is made for it.
		if err := requireDocker(ctx); err != nil {
			return err
		}
		removed, err := removeIfExists(ctx, st.KeycloakContainer)
		if err != nil {
			return err
		}
		if removed {
			_, _ = fmt.Fprintf(stdout, "removed container %s\n", st.KeycloakContainer)
		} else {
			_, _ = fmt.Fprintf(stdout, "container %s does not exist\n", st.KeycloakContainer)
		}
		st.KeycloakContainer, st.KeycloakPort = "", 0
		if err := saveState(o.StateDir, st); err != nil {
			return err
		}
	}
	if external {
		// An external data database implies an external control database, so nothing here is ours to remove: no Docker at all.
		_, _ = fmt.Fprintln(stdout, "the database is external (--database-url-file or ROBOTELOS_DEV_DATABASE_URL): nothing to remove")
		if !rec.zero() {
			_, _ = fmt.Fprintf(stdout, "the control database container %s and volume %s of an earlier start remain; remove them with docker rm -f %s and docker volume rm %s\n",
				rec.Container, rec.Volume, rec.Container, rec.Volume)
		}
		return nil
	}
	if err := requireDocker(ctx); err != nil {
		return err
	}
	if err := removeContainer(ctx, o.ContainerName, o.VolumeName, removeData, stdout); err != nil {
		return err
	}
	if !hasState || rec.zero() {
		return nil
	}
	if err := removeContainer(ctx, rec.Container, rec.Volume, removeData, stdout); err != nil {
		return err
	}
	if removeData {
		st.ControlContainer = ContainerRecord{}
		return saveState(o.StateDir, st)
	}
	return nil
}

// removeContainer removes a container and, with removeData, its volume.
func removeContainer(ctx context.Context, name, volume string, removeData bool, stdout io.Writer) error {
	status, err := containerStatus(ctx, name)
	if err != nil {
		return err
	}
	if status != "" {
		if _, err := docker(ctx, "rm", "-f", name); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(stdout, "removed container %s\n", name)
	} else {
		_, _ = fmt.Fprintf(stdout, "container %s does not exist\n", name)
	}
	if removeData {
		if _, err := docker(ctx, "volume", "rm", "-f", volume); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(stdout, "removed volume %s\n", volume)
	}
	return nil
}

// Status reports the container states, the processes and the addresses of the stack.
func Status(ctx context.Context, o Options, stdout io.Writer) error {
	o = o.withDefaults()
	st, _, err := readState(o.StateDir)
	if err != nil {
		return err
	}
	if o.externalDatabase() {
		_, _ = fmt.Fprintln(stdout, "PostgreSQL: external (--database-url-file or ROBOTELOS_DEV_DATABASE_URL), not managed by dev")
	} else {
		if err := requireDocker(ctx); err != nil {
			return err
		}
		for _, c := range []struct{ label, name string }{{"PostgreSQL container", o.ContainerName}, {"control plane PostgreSQL container", st.ControlContainer.Container}} {
			if c.name == "" {
				continue
			}
			status, err := containerStatus(ctx, c.name)
			if err != nil {
				return err
			}
			if status == "" {
				status = "not created (run robotelos dev up)"
			}
			_, _ = fmt.Fprintf(stdout, "%s %s: %s\n", c.label, c.name, status)
		}
	}
	if st.KeycloakContainer != "" {
		if err := requireDocker(ctx); err != nil {
			return err
		}
		status, err := containerStatus(ctx, st.KeycloakContainer)
		if err != nil {
			return err
		}
		if status == "" {
			status = "not created"
		}
		// The port is the one up published, from the state; a state from before it was recorded has none, and no URL is guessed.
		if st.KeycloakPort != 0 {
			_, _ = fmt.Fprintf(stdout, "Keycloak container %s: %s (http://127.0.0.1:%d/realms/%s)\n", st.KeycloakContainer, status, st.KeycloakPort, keycloakRealm)
		} else {
			_, _ = fmt.Fprintf(stdout, "Keycloak container %s: %s\n", st.KeycloakContainer, status)
		}
	}
	lines := processLines(o)
	for _, line := range lines {
		_, _ = fmt.Fprintln(stdout, line)
	}
	_, _ = fmt.Fprintf(stdout, "gateway HTTP %s, gRPC %s (only while robotelos dev up is running)\n", o.HTTPAddr, o.GRPCAddr)
	if o.controlPlane() || slices.ContainsFunc(lines, func(l string) bool { return strings.HasPrefix(l, "process control-plane ") }) {
		_, _ = fmt.Fprintf(stdout, "control plane web http://%s, fleet gRPC %s, Control API %s (only while robotelos dev up is running)\n",
			o.WebAddr, o.FleetGRPCAddr, o.ControlAPIAddr)
	}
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

// volumeExists reports whether a Docker volume of this name exists.
func volumeExists(ctx context.Context, name string) (bool, error) {
	if _, err := docker(ctx, "volume", "inspect", "--format", "{{.Name}}", name); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "no such") {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// ensureContainer makes sure the PostgreSQL container runs on the requested port.
func ensureContainer(ctx context.Context, c pgContainer, portFlag string) error {
	status, err := containerStatus(ctx, c.name)
	if err != nil {
		return err
	}
	switch status {
	case "":
		_, err := docker(ctx, dockerRunArgs(c)...)
		return err
	case "running":
		port, err := publishedPort(ctx, c.name)
		if err != nil {
			return err
		}
		if port != c.port {
			return fmt.Errorf("container %s already publishes port %d, not %d; run robotelos dev down, or pass %s %d",
				c.name, port, c.port, portFlag, port)
		}
		return nil
	default: // exited, created, paused: start it again
		_, err := docker(ctx, "start", c.name)
		return err
	}
}

// dockerRunArgs builds the command that creates the container. The password is read from
// the env file, so it does not appear in the process list or in the Docker command history.
func dockerRunArgs(c pgContainer) []string {
	return []string{
		"run", "-d",
		"--name", c.name,
		"--env-file", c.envFile,
		"-p", fmt.Sprintf("127.0.0.1:%d:5432", c.port),
		"-v", c.volume + ":/var/lib/postgresql/data",
		c.image,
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

func writeEnvFile(c pgContainer, st State) error {
	body := fmt.Sprintf("POSTGRES_PASSWORD=%s\nPOSTGRES_DB=%s\n", c.password(st), c.db)
	return writeSecret(c.envFile, []byte(body))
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

// docker runs every Docker command of the package; a test replaces it, for all calls at once.
var docker = runDocker

// runDocker runs the Docker CLI and returns its trimmed stdout. A failure includes stderr.
func runDocker(ctx context.Context, args ...string) (string, error) {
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
