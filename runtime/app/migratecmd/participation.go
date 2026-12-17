// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migratecmd

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/robotelos/robotelos/internal/clikit"
)

const rotateParticipationUsage = "usage: robotelos-migrate rotate-participation-epoch --yes"

const rotateParticipationLong = `Start a new epoch for the assistants in phone calls, after the database lost something. A row can then be older than
an assistant that is live. Calls of the older epoch can only be cleaned up after this. A new assistant waits until
the owner lease or the command deadline (the longer one) and the settle time have passed.

After a restore to an earlier point:
  1. Stop all participation controllers.
  2. Restore the database.
  3. Run the migrations of that database: robotelos-migrate up engine and robotelos-migrate up data on the data
     database of a Helm install (robotelos_data); robotelos-migrate up on a database with the engine chain and the
     control chain.
  4. Run this command.
  5. Start the controllers.

After a failover that can have lost a confirmed write:
  1. Stop all participation controllers, and make sure that the old primary takes no more writes.
  2. Run this command on the new primary.
  3. Start the controllers.

The wait counts from this command. It does not cover a controller that still writes to the old database, and not
what controllers did on the new primary before this command.

Use the database of the participation controllers. In a Helm install this is the data database of the data chart,
robotelos_data (the key owner-url of the secret gateway.databaseSecret), which the gateway, the engine and the fleet
agent share. A release database of a fleet agent that holds only the data chain has no participation tables. The control
database is not it either: that one can have the tables too, but a new epoch there has no effect on calls. The output
names the server and the database. Check both: the control database is called robotelos. With a port-forward the server
is 127.0.0.1, so check which service you forward. The epoch of the control database is another one:
robotelos-control-plane rotate-epoch.

While the controllers are stopped it is always safe to run the command again: it sets another epoch and starts the wait
again. Beside running controllers a new epoch ends the assistants that are live. Neither the URL nor its password is
ever printed.

Environment:
  ROBOTELOS_DATABASE_URL     PostgreSQL connection string of the owner (read from the environment only)`

// rotateEpochSQL is one statement. rotated_at can be a little older than the commit, and that is enough: a command that begins
// beside the rotation is stored in this same database, so its own row protects the call. rotated_at covers only the commands whose
// row was lost, and those began before the restore. A missing row gets a new epoch too.
const rotateEpochSQL = `INSERT INTO robotelos_participation_store (epoch, rotated_at) VALUES (gen_random_uuid(), clock_timestamp())
	ON CONFLICT (singleton) DO UPDATE SET epoch = EXCLUDED.epoch, rotated_at = clock_timestamp()
	RETURNING epoch::text, current_database()`

func runRotateParticipationEpoch(ctx context.Context, env Env, confirmed bool) error {
	if !confirmed {
		return clikit.Usagef("a new participation epoch means that calls of the older one can only be cleaned up, and that new assistants have to wait: do it after a restore or a failover that can have lost a write, with the participation controllers stopped, and re-run with --yes to confirm")
	}
	url, err := ownerURL(env)
	if err != nil {
		return err
	}
	return redact(url, rotateParticipationEpoch(ctx, env, url))
}

func rotateParticipationEpoch(ctx context.Context, env Env, url string) error {
	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		return errors.New("ROBOTELOS_DATABASE_URL is not a valid PostgreSQL connection string")
	}
	ctx, cancel := context.WithTimeout(ctx, migrationTimeout)
	defer cancel()
	d, err := openDatabase(ctx, url)
	if err != nil {
		return err
	}
	defer func() { _ = d.Close() }()
	var epoch, name string
	if err := d.db.QueryRowContext(ctx, rotateEpochSQL).Scan(&epoch, &name); err != nil {
		return rotateError(err)
	}
	_, err = fmt.Fprintf(env.Stdout, `new participation epoch %s in database %s on server %s:%d
calls of the older epoch can now only be cleaned up; a new assistant waits until the owner lease or the command deadline (the longer one) and the settle time have passed
`, epoch, name, cfg.Host, cfg.Port)
	return err
}

// rotateError says whether the new epoch can be set although the statement failed. Only an error of PostgreSQL proves that it is
// not. The classes 08 (connection) and 57 (the session or the statement was ended) prove nothing.
func rotateError(err error) error {
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || strings.HasPrefix(pg.Code, "08") || strings.HasPrefix(pg.Code, "57") {
		return fmt.Errorf("it is unknown whether the new participation epoch is set; run the command again while the controllers are stopped: %w", err)
	}
	if pg.Code == "42P01" {
		return fmt.Errorf("this database has no participation tables, nothing was changed; use the database of the participation controllers, after robotelos-migrate up with the engine chain: %w", err)
	}
	return fmt.Errorf("PostgreSQL refused the new participation epoch, nothing was changed: %w", err)
}
