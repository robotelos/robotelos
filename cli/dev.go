// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"

	"github.com/robotelos/robotelos/cli/internal/cliconfig"
	"github.com/robotelos/robotelos/cli/internal/devstack"

	"github.com/spf13/cobra"
)

const devUsage = `robotelos dev runs a complete Robotelos instance on this machine, for testing. It needs Docker for PostgreSQL (or an existing PostgreSQL, see below) and the released server binaries.

Usage:
  robotelos dev up [flags]     start PostgreSQL in Docker, run robotelos-migrate, supervise robotelos-data-plane and, with
                               --issuer-url, robotelos-control-plane (Ctrl-C stops them)
  robotelos dev down [--volumes]  stop the processes (works from another terminal), remove the containers; --volumes also deletes the volumes that
                               this installation created (an adopted one stays)
  robotelos dev status         show the container state, the processes and the addresses
  robotelos dev doctor         check Docker, the ports, the identity provider and the config before starting; exits 1 on a failure

Flags for up:
  --postgres-port N   host port for PostgreSQL on 127.0.0.1 (default 5433)
  --adopt-database    take over, once, an existing container robotelos-dev-postgres and volume robotelos-dev-pgdata that this
                      installation did not create, for example of an earlier version. up refuses them without the flag. An
                      adopted volume is never deleted by dev down --volumes, which prints the command for it.
  --http ADDR         gateway HTTP with SSE and WebSocket (default 127.0.0.1:8787)
  --grpc ADDR         gateway gRPC (default 127.0.0.1:8788; "off" disables it)
  --context-name NAME context to register and make current (default dev)
  --database-url-file FILE
                      an existing PostgreSQL instead of the container: FILE holds its owner URL. The other way is
                      ROBOTELOS_DEV_DATABASE_URL in the environment; the file takes precedence. ROBOTELOS_DATABASE_URL is
                      never used: other tools set it. The URL is never passed to a child on a command line, and the data
                      plane never receives it. A URL given as a flag value is refused: it would be visible in process lists.
  --sandbox ADDR      devtools build only: the sandbox of the table and the taxi, a loopback address (default 127.0.0.1:8793; "off" starts none)

Control plane (accounts, reconciler and fleets roles, all on loopback). By default up also starts a Keycloak container
(robotelos-dev-keycloak, 127.0.0.1 only) with a realm generated from the state directory and one user, dev
(dev@robotelos.localhost), whose password is in credentials/dev-user-password; the dev user is platform administrator.
The container is made again at each start, so sign in again after a restart.
  --no-control-plane  run the data plane alone (no control plane, no identity provider, no second database)
  --keycloak-port N   host port of the built-in Keycloak on 127.0.0.1 (default 8081)
  --issuer-url URL    an OIDC identity provider of your own instead of the built-in Keycloak (plain http only on
                      localhost, 127.0.0.1 or ::1); no container is started and no user is seeded
With an existing data database (--database-url-file) and neither --issuer-url nor --control-database-url-file, up runs the
data plane alone, as before. Where the control plane does not start, its flags are refused.
  --oidc-client-id ID the client of the accounts role at --issuer-url (default robotelos-web)
  --oidc-client-secret-file FILE  with --issuer-url: that client's secret; else ROBOTELOS_DEV_OIDC_CLIENT_SECRET. No flag takes the
                      value; it reaches the control plane only through its environment and config/control-plane.env (owner-only)
  --web ADDR          sign-in, web API and /healthz (default 127.0.0.1:8090; 127.0.0.1 or localhost only)
  --fleet-grpc ADDR   fleet coordinator gRPC without TLS (default 127.0.0.1:8443; loopback only)
  --control-api ADDR  native Control API gRPC without TLS (default 127.0.0.1:8444; loopback only; "off" disables it)
  --platform-admin ID[,ID...]  Robotelos user ids (UUIDs) that administer the platform (default: none)
  --control-postgres-port N  host port of the control plane's own PostgreSQL container on 127.0.0.1 (default 5434)
  --control-database-url-file FILE
                      an existing PostgreSQL for the control plane instead of its container (or ROBOTELOS_DEV_CONTROL_DATABASE_URL);
                      required with --database-url-file, and never the same server as the data database
With --issuer-url, up checks that <issuer>/.well-known/openid-configuration answers and names the same issuer before it starts anything.
The control plane has its own PostgreSQL (container robotelos-dev-control-postgres, volume robotelos-dev-control-pgdata,
database robotelos_control) with its own logins, a credential key in credentials/credential-key (made once, kept) and a file
secret store in secret-store/ (never deleted, also not by dev down --volumes).

up and down touch only containers and volumes that this installation created or adopted. What up creates carries the label
dev.robotelos.installation with the random id in state.json. up refuses any other container or volume of these names and changes
nothing; down removes nothing when one that state.json records is not the recorded one, and leaves an unrecorded database alone.

up writes the context into the config file and makes it current, and keeps the token in
the state directory next to the config file (~/.robotelos/dev).

up looks for robotelos-data-plane, robotelos-control-plane and robotelos-migrate next to this executable, then on PATH, and refuses a binary whose
--version differs from this robotelos. Missing binaries are named with the release archive to download.
Files of the stack (config/, logs/, run/, credentials/) are in the state directory. The data plane gets only the
NOBYPASSRLS login URLs, never the owner URL. This CLI links no server code.

The goal agent (ROBOTELOS_GATEWAY_AGENT=goal, with the models of ROBOTELOS_MODELS_*) and the sandbox providers it books into are
development tools: they need a binary built with "go build -tags devtools ./cmd/robotelos". A release build refuses the goal agent
and serves the mock agent only. With the goal agent, up runs the engine in the data plane and the sandbox in this process; every booking can be
read back at <sandbox>/v1/effects (robotelos-e2e --effects-url), and the gateway serves the inspection at the --http address (--inspect-url).
ROBOTELOS_GATEWAY_PERSONAL_AGENTS=concierge makes the goal agent personal: one conversation per person, whatever the connection. It is
refused unless ROBOTELOS_GATEWAY_AGENT=goal, and no other id is accepted; a refusal starts nothing.
Unset (the default), every new conversation with the goal agent is a separate one.
`

const (
	removedDatabaseURLFlag    = "database-url"
	removedDatabaseURLMessage = "--database-url was removed: a URL given on the command line is visible in process lists and shell history. " +
		"Give the owner URL with --database-url-file FILE or in ROBOTELOS_DEV_DATABASE_URL"
)

// devCommand runs "robotelos dev ..." and returns the error for the process to report.
func devCommand(cmd *cobra.Command, sub string, getenv func(string) string) commandAction {
	var o devstack.Options
	flags := cmd.Flags()
	flags.IntVar(&o.PostgresPort, "postgres-port", 5433, "host port for PostgreSQL on 127.0.0.1")
	flags.StringVar(&o.HTTPAddr, "http", "127.0.0.1:8787", "gateway HTTP address")
	flags.StringVar(&o.GRPCAddr, "grpc", "127.0.0.1:8788", "gateway gRPC address; off disables it")
	flags.StringVar(&o.ContextName, "context-name", "dev", "context to register and make current")
	flags.StringVar(&o.SandboxAddr, "sandbox", "127.0.0.1:8793", "devtools build: loopback address of the sandbox providers; off starts none")
	// --database-url is removed (issue 417): its value, an owner URL, was visible in process lists and shell history. It stays
	// registered, hidden, only so that a use of it is refused with a pointer to the safe ways instead of an unknown-flag error. It
	// stays a plain String flag: a Func or Var flag could echo the value in a parse error, and a bool flag would turn the value
	// into a positional argument that the usage error repeats.
	flags.String(removedDatabaseURLFlag, "", "removed; use --database-url-file or ROBOTELOS_DEV_DATABASE_URL")
	_ = flags.MarkHidden(removedDatabaseURLFlag) // the flag was registered on the line above, so this cannot fail
	databaseURLFile := flags.String("database-url-file", "", "file holding the owner URL of an existing PostgreSQL (or set ROBOTELOS_DEV_DATABASE_URL)")
	// The control plane flags have empty defaults here: devstack fills them in, and a flag given without --issuer-url is refused.
	flags.StringVar(&o.IssuerURL, "issuer-url", "", "OIDC issuer; with it up also supervises the control plane")
	flags.StringVar(&o.OIDCClientID, "oidc-client-id", "", "OIDC client of the control plane's accounts role (default robotelos-web)")
	secretFile := flags.String("oidc-client-secret-file", "", "file holding the OIDC client secret (or set ROBOTELOS_DEV_OIDC_CLIENT_SECRET)")
	flags.StringVar(&o.WebAddr, "web", "", "control plane web address (sign-in, web API); 127.0.0.1 or localhost (default 127.0.0.1:8090)")
	flags.StringVar(&o.FleetGRPCAddr, "fleet-grpc", "", "fleet coordinator gRPC address, loopback, no TLS (default 127.0.0.1:8443)")
	flags.StringVar(&o.ControlAPIAddr, "control-api", "", "native Control API gRPC address, loopback, no TLS; off disables it (default 127.0.0.1:8444)")
	flags.StringSliceVar(&o.PlatformAdmins, "platform-admin", nil, "Robotelos user ids (UUIDs) that administer the platform (default none)")
	flags.IntVar(&o.ControlPostgresPort, "control-postgres-port", 0, "host port of the control plane's PostgreSQL on 127.0.0.1 (default 5434)")
	controlURLFile := flags.String("control-database-url-file", "", "file holding the owner URL of an existing PostgreSQL for the control plane (or set ROBOTELOS_DEV_CONTROL_DATABASE_URL)")
	flags.BoolVar(&o.NoControlPlane, "no-control-plane", false, "run the data plane alone: no control plane, no identity provider")
	flags.IntVar(&o.KeycloakPort, "keycloak-port", 0, "host port of the built-in Keycloak on 127.0.0.1 (default 8081); not with --issuer-url")
	volumes := flags.Bool("volumes", false, "down: also delete the database volumes that this installation created")
	if sub == "up" {
		flags.BoolVar(&o.AdoptDatabase, "adopt-database", false, "take over, once, an existing data database container and volume that this installation did not create; down never deletes that volume")
	}
	var format *string
	if sub == "status" {
		format = outputFlag(flags)
	}
	return func(ctx context.Context, positional []string, stdout, stderr io.Writer) error {
		// First, before anything reads a file or starts: the refusal is decided by the presence of the flag, never by its
		// value, and the message never repeats the value.
		if flags.Changed(removedDatabaseURLFlag) {
			return &exitError{Code: 2, Msg: removedDatabaseURLMessage}
		}
		if len(positional) != 0 {
			// The arguments are counted, not quoted: after a mistyped flag one of them can be the owner URL (issue 417).
			return fmt.Errorf("robotelos dev %s takes no positional arguments, got %d", sub, len(positional))
		}

		configPath, err := cliconfig.DefaultPath(getenv)
		if err != nil {
			return err
		}
		o.ConfigPath = configPath
		if o.DatabaseURL, err = resolveDatabaseURL(*databaseURLFile, getenv); err != nil {
			return err
		}
		o.StateDir = devstack.DefaultStateDir(configPath)
		if sub == "up" || sub == "doctor" {
			// A file of the control plane is refused unread where it has no use: the client secret file belongs to --issuer-url,
			// the control database file to a control plane.
			if o.IssuerURL == "" && flags.Changed("oidc-client-secret-file") {
				return errors.New("--oidc-client-secret-file belongs to an identity provider given with --issuer-url; the built-in Keycloak makes its own client; nothing was started")
			}
			if o.NoControlPlane {
				if flags.Changed("control-database-url-file") {
					return errors.New("--control-database-url-file belongs to the control plane, which --no-control-plane does not start; nothing was started")
				}
			} else if o.ControlDatabaseURL, err = resolveControlDatabaseURL(*controlURLFile, getenv); err != nil {
				return err
			}
		}
		switch sub {
		case "up":
			// Only up reads the secret, and only for the control plane: status, down and doctor never need it.
			if o.IssuerURL != "" {
				if o.OIDCClientSecret, err = resolveClientSecret(*secretFile, getenv); err != nil {
					return err
				}
			}
			logger := slog.New(slog.NewTextHandler(stderr, nil))
			return devstack.Up(ctx, o, logger, stdout)
		case "down":
			return devstack.Down(ctx, o, *volumes, stdout)
		case "status":
			if err := validateOutput(*format); err != nil {
				return err
			}
			if *format == "json" {
				state, err := devstack.ContainerState(ctx, o)
				if err != nil {
					return err
				}
				return writeDevStatusJSON(stdout, state, o)
			}
			return devstack.Status(ctx, o, stdout)
		case "doctor":
			if err := devstack.CheckControlFlags(o); err != nil {
				return err
			}
			results := devstack.Doctor(ctx, o, devstack.DefaultProbes())
			writeDoctorText(stdout, results)
			for _, r := range results {
				if !r.OK {
					return errors.New("some checks failed; see above")
				}
			}
			return nil
		default:
			return errors.New("unknown command \"robotelos dev " + sub + "\"; run \"robotelos dev\" for usage")
		}
	}
}

// writeDoctorText prints one line per check: ok or FAIL, the name, and the detail.
func writeDoctorText(w io.Writer, results []devstack.CheckResult) {
	for _, r := range results {
		mark := "ok   "
		if !r.OK {
			mark = "FAIL "
		}
		_, _ = fmt.Fprintf(w, "%s %-20s %s\n", mark, r.Name, r.Detail)
	}
}

// resolveClientSecret returns the OIDC client secret of the control plane: the file, else ROBOTELOS_DEV_OIDC_CLIENT_SECRET. There is no
// flag with the value, so it never shows in a process list. An error never holds the secret.
func resolveClientSecret(file string, getenv func(string) string) (string, error) {
	return readFileOrEnv(file, "--oidc-client-secret-file", "ROBOTELOS_DEV_OIDC_CLIENT_SECRET", getenv)
}

// resolveDatabaseURL returns the owner URL of an external PostgreSQL: a file, or ROBOTELOS_DEV_DATABASE_URL, in that order of
// precedence. Empty means the PostgreSQL container.
func resolveDatabaseURL(file string, getenv func(string) string) (string, error) {
	return readFileOrEnv(file, "--database-url-file", "ROBOTELOS_DEV_DATABASE_URL", getenv)
}

// resolveControlDatabaseURL is resolveDatabaseURL for the control plane's own PostgreSQL: --control-database-url-file, or
// ROBOTELOS_DEV_CONTROL_DATABASE_URL. Empty means the control plane's container.
func resolveControlDatabaseURL(file string, getenv func(string) string) (string, error) {
	return readFileOrEnv(file, "--control-database-url-file", "ROBOTELOS_DEV_CONTROL_DATABASE_URL", getenv)
}

// readFileOrEnv returns the trimmed content of file, or else the variable. An error names the flag, never the content.
func readFileOrEnv(file, flag, variable string, getenv func(string) string) (string, error) {
	if file != "" {
		raw, err := os.ReadFile(file)
		if err != nil {
			return "", fmt.Errorf("read %s: %w", flag, err)
		}
		return strings.TrimSpace(string(raw)), nil
	}
	return strings.TrimSpace(getenv(variable)), nil
}
