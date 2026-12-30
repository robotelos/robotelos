// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migratecmd

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"time"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/internal/clikit"
	"github.com/robotelos/robotelos/runtime/internal/migrate"
)

const rootLong = `robotelos-migrate applies the SQL migrations to PostgreSQL.

  robotelos-migrate up [CHAIN] [--dry-run] [--lock-timeout DURATION]
  robotelos-migrate status [CHAIN] [-o text|json]
  robotelos-migrate repair [CHAIN] --status applied|reverted --yes VERSION [--lock-timeout DURATION]
  robotelos-migrate new (CHAIN | --dir DIR) NAME
  robotelos-migrate roles [--wait DURATION] --role LOGIN=GROUP ...
  robotelos-migrate wait [--wait DURATION] [--member-of GROUP] [--relation TABLE] [--column TABLE.COLUMN] ...
  robotelos-migrate fleets --fleet name=NAME,class=CLASS,hash=HASH[,id=UUID] ...
  robotelos-migrate dev-grants
  robotelos-migrate dev-identity --issuer URL --subject SUBJECT --user-id UUID --email EMAIL
  robotelos-migrate rotate-participation-epoch --yes
  robotelos-migrate stuck-participations [--limit N]
  robotelos-migrate write-off-participation --account A --call C --generation G --activation ID --operator NAME --reason TEXT [--yes]
  robotelos-migrate --version

CHAIN is engine, control or data; all three are embedded in the binary, so the command works from any
directory. Without a CHAIN, up, status and repair use the engine chain and the control chain together (one
database). The data chain shares version numbers with the control chain, so the two never share a database: the
data database holds the engine chain and the data chain, and takes "up engine" and "up data" (any order). A command
that would bring the control chain and the data chain into one ledger is refused and names the shared versions.
With no subcommand the command is "up", and it takes the flags of up.

roles waits until PostgreSQL accepts connections, then creates each LOGIN role (NOLOGIN groups come from the
migrations) with LOGIN NOSUPERUSER NOBYPASSRLS and makes it a member of GROUP. A password is never read from
the command line: it comes from ROBOTELOS_ROLE_PASSWORD_<LOGIN in upper case>, or from the file named LOGIN in the
directory --password-dir. All logins of one call change in one transaction, or none does.

wait retries until every condition holds: the connecting user is a member of GROUP, TABLE exists, and the
column exists. A failed connection or query counts as not yet; after --wait it exits 1. It never prints the URL.

fleets registers each fleet (its revision and the SHA-256 of its credential) in one transaction; it can run again.
dev-grants gives every account every fleet, only with ROBOTELOS_ENVIRONMENT=development. Neither prints the URL.
dev-identity inserts what the first sign-in of one identity would (user, identity, personal account, membership), only
with ROBOTELOS_ENVIRONMENT=development; robotelos dev up uses it for the dev user of its built-in Keycloak.

rotate-participation-epoch starts a new epoch for the assistants in phone calls. It is for the database of the
participation controllers, after every restore and after every failover that can have lost a confirmed write. Stop the
controllers first; the help of the command has the two orders. It is not for the control database
(robotelos-control-plane rotate-epoch is).

stuck-participations lists the assistants in phone calls that nobody could prove gone (the activations that stay in the
state closing). write-off-participation writes one of them off, with a name and a reason. Use it only when the media
server is gone for good and not only down. There is no undo, the call stays blocked for a new assistant, and if the
server comes back the search for leftovers removes the assistant once a process runs that search, which none does yet.
Both read ROBOTELOS_PARTICIPATION_OPERATOR_DATABASE_URL and no other URL: one login per person, made with
robotelos-migrate roles --role jane_op=robotelos_participation_operator. Put no phone numbers or customer data into the
reason.

Environment:
  ROBOTELOS_DATABASE_URL     PostgreSQL connection string (read from the environment only)
  ROBOTELOS_MIGRATIONS_DIR   read the migrations from this directory or path list on disk instead of the embedded
                             chains (the Helm charts set it); not allowed together with a CHAIN
  ROBOTELOS_ROLE_PASSWORD_<LOGIN>
                             the password of the login role LOGIN (upper case) for roles
  ROBOTELOS_ENVIRONMENT      development, required by dev-grants and dev-identity
  ROBOTELOS_PARTICIPATION_OPERATOR_DATABASE_URL
                             the URL of an operator login, for stuck-participations and write-off-participation

Exit status: 0 on success and for help, 1 when a migration or the database failed (reported as one JSON line on
standard output), 2 for a usage or configuration mistake (one line on standard error).`

// chainEnvironment is the part of the help of up, status and repair that names the chains and their variables.
const chainEnvironment = `CHAIN is engine, control or data, embedded in the binary. Without a CHAIN the command uses the engine chain and
the control chain together (one database). The data database holds the engine chain and the data chain: use "engine"
and "data" there. The control chain and the data chain share versions and never share a database.

Environment:
  ROBOTELOS_DATABASE_URL     PostgreSQL connection string (read from the environment only)
  ROBOTELOS_MIGRATIONS_DIR   read the migrations from this directory or path list on disk instead of the embedded
                             chains; not allowed together with a CHAIN`

const (
	upUsage     = "usage: robotelos-migrate up [engine|control|data] [--dry-run]"
	statusUsage = "usage: robotelos-migrate status [engine|control|data] [-o text|json]"
	repairUsage = "usage: robotelos-migrate repair [engine|control|data] --status applied|reverted --yes VERSION"
	newUsage    = "usage: robotelos-migrate new (engine|control|data | --dir DIR) NAME, for example create_employees"
	rolesUsage  = "usage: robotelos-migrate roles --role LOGIN=GROUP [--role ...] [--password-dir DIR] [--wait 30s]"
	waitUsage   = "usage: robotelos-migrate wait [--wait 5m] [--member-of GROUP ...] [--relation [SCHEMA.]TABLE ...] [--column [SCHEMA.]TABLE.COLUMN ...]"
)

// migrationTimeout bounds one migrate command, as the earlier migrate command did.
const migrationTimeout = 2 * time.Minute

// Env is what the command reads from its surroundings, so that tests can replace it.
type Env struct {
	Getenv func(string) string
	Stdout io.Writer
	Stderr io.Writer
	FS     fs.FS // the embedded chains: db.Migrations
	Now    func() time.Time
}

// Run executes one robotelos-migrate command line (without the program name and without --version, which the entry
// point handles) and returns the exit status: 0 on success and for help; 1 when a migration or the database failed,
// reported as one JSON line on Stdout; 2 for a usage or configuration mistake, reported as one line on Stderr with a
// hint to run --help.
func Run(ctx context.Context, args []string, env Env) int {
	return clikit.Run(ctx, newCommand(env), args, env.Stdout, env.Stderr)
}

// newCommand builds the command tree. The root runs up, so the Helm init containers and the scripts that pass no
// argument keep working. Its Args stays nil: Cobra then refuses a positional argument on the root as an unknown
// command, so a typo of a subcommand never reaches up.
func newCommand(env Env) *cobra.Command {
	root := clikit.New("robotelos-migrate", "Apply, inspect, repair and create the SQL migrations")
	root.Long = rootLong
	rootDryRun := dryRunFlag(root)
	rootLock := lockTimeoutFlag(root)
	root.RunE = failing(env, func(cmd *cobra.Command, _ []string) error {
		return runUp(cmd.Context(), env, "", *rootDryRun, *rootLock)
	})

	up := &cobra.Command{
		Use:   "up [engine|control|data] [--dry-run]",
		Short: "Apply the pending migrations",
		Long:  "Apply the pending migrations. It refuses before applying anything when an applied file changed or the database holds another chain.\n\n" + chainEnvironment,
		Args:  chainOnly(upUsage, 0),
	}
	dryRun := dryRunFlag(up)
	upLock := lockTimeoutFlag(up)
	up.RunE = failing(env, func(cmd *cobra.Command, args []string) error {
		chain, _ := chainArg(args)
		return runUp(cmd.Context(), env, chain, *dryRun, *upLock)
	})

	status := &cobra.Command{
		Use:   "status [engine|control|data] [-o text|json]",
		Short: "List each migration as applied, pending or changed",
		Long:  "List each migration file as applied, pending or changed, and the recorded versions without a file.\n\n" + chainEnvironment,
		Args:  chainOnly(statusUsage, 0),
	}
	format := status.Flags().StringP("output", "o", "text", "output format: text or json")
	status.RunE = failing(env, func(cmd *cobra.Command, args []string) error {
		chain, _ := chainArg(args)
		return runStatus(cmd.Context(), env, chain, *format)
	})

	repair := &cobra.Command{
		Use:   "repair [engine|control|data] --status applied|reverted --yes VERSION",
		Short: "Record or forget a migration without running its SQL",
		Long:  "Record a migration as applied, or forget its record, without running its SQL or checking the schema. It never rewrites a checksum.\n\n" + chainEnvironment,
		Args:  chainOnly(repairUsage, 1),
	}
	repairStatus := repair.Flags().String("status", "", "applied (record a migration that the schema already has) or reverted (forget a record, so up applies it again)")
	confirmed := repair.Flags().Bool("yes", false, "confirm: repair records or forgets a migration without running its SQL or checking the schema")
	repairLock := lockTimeoutFlag(repair)
	repair.RunE = failing(env, func(cmd *cobra.Command, args []string) error {
		chain, rest := chainArg(args)
		return runRepair(cmd.Context(), env, chain, rest[0], *repairStatus, *confirmed, *repairLock)
	})

	create := &cobra.Command{
		Use:   "new (engine|control|data | --dir DIR) NAME",
		Short: "Create an empty, timestamped migration file",
		Long: `Create an empty, timestamped migration file. It works on the source tree: the chain name means its directory
relative to the working directory (the repository root), and --dir names another one.

Environment:
  ROBOTELOS_MIGRATIONS_DIR   the directory of the new file when neither a chain nor --dir is given; not allowed
                             together with a chain name`,
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) < 1 || len(args) > 2 {
				return clikit.Usage(errors.New(newUsage))
			}
			return nil
		},
	}
	dir := create.Flags().String("dir", "", "migrations directory of the chain")
	create.RunE = failing(env, func(_ *cobra.Command, args []string) error {
		return runNew(env, *dir, args)
	})

	roles := &cobra.Command{
		Use:   "roles [--wait DURATION] [--password-dir DIR] --role LOGIN=GROUP ...",
		Short: "Create the NOBYPASSRLS login roles",
		Long: `Wait until PostgreSQL accepts connections, then create each LOGIN role (NOLOGIN groups come from the migrations)
with LOGIN NOSUPERUSER NOBYPASSRLS and make it a member of GROUP. A password is never read from the command line.

Environment:
  ROBOTELOS_DATABASE_URL     PostgreSQL connection string (read from the environment only)
  ROBOTELOS_ROLE_PASSWORD_<LOGIN>
                             the password of LOGIN (upper case); without it the file named LOGIN in --password-dir`,
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) != 0 {
				return clikit.Usage(errors.New(rolesUsage))
			}
			return nil
		},
	}
	specs := roles.Flags().StringArray("role", nil, "LOGIN=GROUP: a login role and the group it joins (repeatable)")
	passwordDir := roles.Flags().String("password-dir", "", "directory with one password file per login role")
	wait := roles.Flags().Duration("wait", 30*time.Second, "how long to wait for PostgreSQL to accept connections")
	roles.RunE = failing(env, func(cmd *cobra.Command, _ []string) error {
		return runRoles(cmd.Context(), env, *specs, *passwordDir, *wait)
	})

	waitCmd := &cobra.Command{
		Use:   "wait [--wait DURATION] [--member-of GROUP] [--relation TABLE] [--column TABLE.COLUMN] ...",
		Short: "Wait until a login can use the database",
		Long: `Retry until every condition holds, as the connecting user: --member-of GROUP (pg_has_role), --relation TABLE
(to_regclass) and --column TABLE.COLUMN (a column that is not dropped). Each is repeatable; the names are
arguments of fixed SQL. A failed connection, a failed query (a group that does not exist yet) and an unmet
condition are all retried once a second until --wait passes; then the command exits 1. Neither the URL nor its
password is ever printed.

Environment:
  ROBOTELOS_DATABASE_URL     PostgreSQL connection string (read from the environment only)`,
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) != 0 {
				return clikit.Usage(errors.New(waitUsage))
			}
			return nil
		},
	}
	memberOf := waitCmd.Flags().StringArray("member-of", nil, "GROUP: the connecting user must be a member of it (repeatable)")
	relations := waitCmd.Flags().StringArray("relation", nil, "[SCHEMA.]TABLE: it must exist (repeatable)")
	columns := waitCmd.Flags().StringArray("column", nil, "[SCHEMA.]TABLE.COLUMN: it must exist (repeatable)")
	waitDur := waitCmd.Flags().Duration("wait", 5*time.Minute, "how long to retry before exiting 1")
	waitCmd.RunE = failing(env, func(cmd *cobra.Command, _ []string) error {
		return runWait(cmd.Context(), env, *memberOf, *relations, *columns, *waitDur)
	})

	fleets := &cobra.Command{
		Use:   "fleets --fleet name=NAME,class=CLASS,hash=HASH[,id=UUID] ...",
		Short: "Register the fleets of this installation",
		Long: `Register each fleet: its row (with the id given, or one the database chooses), its revision and the SHA-256 of
its enrollment credential (never the credential). All fleets of one call are registered in one transaction, or
none is; a fleet that exists with another id than the one given is refused. It can run again and changes nothing
then. Neither the URL nor its password is ever printed.

Environment:
  ROBOTELOS_DATABASE_URL     PostgreSQL connection string of the owner (read from the environment only)`,
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) != 0 {
				return clikit.Usage(errors.New(fleetsUsage))
			}
			return nil
		},
	}
	fleetSpecs := fleets.Flags().StringArray("fleet", nil, "name=NAME,class=CLASS,hash=HASH[,id=UUID]: a fleet to register (repeatable)")
	fleets.RunE = failing(env, func(cmd *cobra.Command, _ []string) error {
		return runFleets(cmd.Context(), env, *fleetSpecs)
	})

	devGrants := &cobra.Command{
		Use:   "dev-grants",
		Short: "Development only: grant every fleet to every account",
		Long: `Grant every fleet to every account. A real installation grants a fleet only to the accounts that may use it, so
the command refuses unless ROBOTELOS_ENVIRONMENT is development. It can run again. Neither the URL nor its password
is ever printed.

Environment:
  ROBOTELOS_DATABASE_URL     PostgreSQL connection string of the owner (read from the environment only)
  ROBOTELOS_ENVIRONMENT      must be development`,
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) != 0 {
				return clikit.Usage(errors.New(devGrantsUsage))
			}
			return nil
		},
	}
	devGrants.RunE = failing(env, func(cmd *cobra.Command, _ []string) error {
		return runDevGrants(cmd.Context(), env)
	})

	devIdentityCmd := &cobra.Command{
		Use:   "dev-identity --issuer URL --subject SUBJECT --user-id UUID --email EMAIL",
		Short: "Development only: seed the sign-in identity of a user",
		Long:  devIdentityLong,
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) != 0 {
				return clikit.Usage(errors.New(devIdentityUsage))
			}
			return nil
		},
	}
	var ident devIdentity
	devIdentityCmd.Flags().StringVar(&ident.Issuer, "issuer", "", "OIDC issuer URL of the identity")
	devIdentityCmd.Flags().StringVar(&ident.Subject, "subject", "", "subject (sub claim) of the identity at the issuer")
	devIdentityCmd.Flags().StringVar(&ident.UserID, "user-id", "", "Robotelos user id (a lower-case UUID) the identity belongs to")
	devIdentityCmd.Flags().StringVar(&ident.Email, "email", "", "verified email of the identity")
	devIdentityCmd.RunE = failing(env, func(cmd *cobra.Command, _ []string) error {
		return runDevIdentity(cmd.Context(), env, ident)
	})

	rotate := &cobra.Command{
		Use:   "rotate-participation-epoch --yes",
		Short: "Start a new participation epoch after a restore or a failover",
		Long:  rotateParticipationLong,
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) != 0 {
				return clikit.Usage(errors.New(rotateParticipationUsage))
			}
			return nil
		},
	}
	rotateConfirmed := rotate.Flags().Bool("yes", false, "confirm the new epoch")
	rotate.RunE = failing(env, func(cmd *cobra.Command, _ []string) error {
		return runRotateParticipationEpoch(cmd.Context(), env, *rotateConfirmed)
	})

	stuck, writeOff := newWriteOffCommands(env)
	root.AddCommand(up, status, repair, create, roles, waitCmd, fleets, devGrants, devIdentityCmd, rotate, stuck, writeOff)
	return root
}

func dryRunFlag(cmd *cobra.Command) *bool {
	return cmd.Flags().Bool("dry-run", false, "run the pending migrations in a transaction and roll back, to check them against the database")
}

// chainOnly accepts an optional chain name followed by exactly n more arguments (a version for repair).
func chainOnly(usage string, n int) cobra.PositionalArgs {
	return func(_ *cobra.Command, args []string) error {
		if _, rest := chainArg(args); len(rest) != n {
			return clikit.Usage(errors.New(usage))
		}
		return nil
	}
}

// failing reports a failure of a command once, as the JSON line on Stdout that the entry point has always written
// (init containers and scripts read it), and then ends the command with exit status 1 and nothing more on stderr. A
// usage error passes through: clikit prints it with the hint and exits 2.
func failing(env Env, run func(*cobra.Command, []string) error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		err := run(cmd, args)
		var exit *clikit.ExitError
		if err == nil || errors.As(err, &exit) {
			return err
		}
		slog.New(slog.NewJSONHandler(env.Stdout, nil)).Error("database migration failed", "error", err)
		return &clikit.ExitError{Code: clikit.ExitFailure}
	}
}

// lockTimeoutFlag registers --lock-timeout, the bound on every lock wait of the migration SQL. Waiting for the
// migration lock itself, behind another migrator, is bounded only by the command timeout.
func lockTimeoutFlag(cmd *cobra.Command) *time.Duration {
	return cmd.Flags().Duration("lock-timeout", migrate.DefaultLockTimeout, "longest a migration statement waits for a lock held by another session; waiting for the migration lock itself is bounded by the 2 minute command timeout")
}
