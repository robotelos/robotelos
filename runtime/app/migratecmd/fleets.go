// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migratecmd

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/robotelos/robotelos/internal/clikit"
)

const (
	fleetsUsage    = "usage: robotelos-migrate fleets --fleet name=NAME,class=CLASS,hash=HASH[,id=UUID] [--fleet ...]"
	devGrantsUsage = "usage: robotelos-migrate dev-grants (with ROBOTELOS_ENVIRONMENT=development)"
	fleetFormat    = "use name=NAME,class=CLASS,hash=HASH[,id=UUID]"
)

// uuidRe is the lower-case UUID the charts accept for a fleet id.
var uuidRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// fleetSpec is one fleet the installation knows: its name, class, the SHA-256 of its enrollment credential (never the
// credential) and, optionally, the id its gateway names.
type fleetSpec struct{ Name, Class, Hash, ID string }

// parseFleets reads each --fleet value. Every field but id is required; an unknown or repeated field, an empty name,
// class or hash and an id that is not a lower-case UUID are usage errors.
func parseFleets(specs []string) ([]fleetSpec, error) {
	if len(specs) == 0 {
		return nil, clikit.Usage(errors.New("fleets needs at least one --fleet: " + fleetsUsage))
	}
	out := make([]fleetSpec, 0, len(specs))
	for _, s := range specs {
		fields := map[string]string{}
		for _, part := range strings.Split(s, ",") {
			k, v, ok := strings.Cut(part, "=")
			if _, seen := fields[k]; !ok || seen || (k != "name" && k != "class" && k != "hash" && k != "id") {
				return nil, clikit.Usagef("--fleet %q: %s", s, fleetFormat)
			}
			fields[k] = v
		}
		f := fleetSpec{Name: fields["name"], Class: fields["class"], Hash: fields["hash"], ID: fields["id"]}
		if f.Name == "" || f.Class == "" || f.Hash == "" {
			return nil, clikit.Usagef("--fleet %q: %s", s, fleetFormat)
		}
		if f.ID != "" && !uuidRe.MatchString(f.ID) {
			return nil, clikit.Usagef("--fleet %q: the id is not a lower-case UUID", s)
		}
		out = append(out, f)
	}
	return out, nil
}

// ownerURL returns ROBOTELOS_DATABASE_URL after checking that it parses. The parser's message may quote the URL, so
// none of it is printed.
func ownerURL(env Env) (string, error) {
	url, err := databaseURL(env)
	if err != nil {
		return "", err
	}
	if _, err := pgx.ParseConfig(url); err != nil {
		return "", clikit.Usagef("ROBOTELOS_DATABASE_URL is not a valid PostgreSQL connection string")
	}
	return url, nil
}

func runFleets(ctx context.Context, env Env, specs []string) error {
	fleets, err := parseFleets(specs)
	if err != nil {
		return err
	}
	url, err := ownerURL(env)
	if err != nil {
		return err
	}
	return redact(url, registerFleets(ctx, env, url, fleets))
}

// registerFleets registers every fleet in one transaction, so that a refused fleet leaves all of them as they were. It
// is the SQL of the chart's former fleet.sql: it can run again and changes nothing then.
func registerFleets(ctx context.Context, env Env, url string, fleets []fleetSpec) error {
	ctx, cancel := context.WithTimeout(ctx, migrationTimeout)
	defer cancel()
	d, err := openDatabase(ctx, url)
	if err != nil {
		return err
	}
	defer func() { _ = d.Close() }()
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin the fleet registration: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, f := range fleets {
		if _, err := tx.ExecContext(ctx, `INSERT INTO fleets (id, name, fleet_class)
			VALUES (COALESCE(NULLIF($1::text, '')::uuid, gen_random_uuid()), $2, $3) ON CONFLICT (name) DO NOTHING`, f.ID, f.Name, f.Class); err != nil {
			return fmt.Errorf("register the fleet %s: %w", f.Name, err)
		}
		var id string
		if err := tx.QueryRowContext(ctx, `SELECT id::text FROM fleets WHERE name = $1`, f.Name).Scan(&id); err != nil {
			return fmt.Errorf("read the fleet %s: %w", f.Name, err)
		}
		if f.ID != "" && id != f.ID {
			return fmt.Errorf("the fleet %s exists with another id than the one configured", f.Name)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO fleet_revisions (fleet_id) VALUES ($1::uuid) ON CONFLICT DO NOTHING`, id); err != nil {
			return fmt.Errorf("add the revision of the fleet %s: %w", f.Name, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO fleet_registrations (fleet_id, credential_hash) VALUES ($1::uuid, $2)
			ON CONFLICT (credential_hash) DO NOTHING`, id, f.Hash); err != nil {
			return fmt.Errorf("register the credential of the fleet %s: %w", f.Name, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit the fleet registration: %w", err)
	}
	for _, f := range fleets {
		if _, err := fmt.Fprintf(env.Stdout, "fleet %s registered (class %s)\n", f.Name, f.Class); err != nil {
			return err
		}
	}
	return nil
}

// runDevGrants grants every fleet to every account. It is for a development installation only and refuses unless
// ROBOTELOS_ENVIRONMENT is development, before it reads the URL.
func runDevGrants(ctx context.Context, env Env) error {
	if env.Getenv("ROBOTELOS_ENVIRONMENT") != "development" {
		return clikit.Usagef("dev-grants gives every account every fleet and runs only with ROBOTELOS_ENVIRONMENT=development")
	}
	url, err := ownerURL(env)
	if err != nil {
		return err
	}
	return redact(url, grantAllFleets(ctx, env, url))
}

func grantAllFleets(ctx context.Context, env Env, url string) error {
	ctx, cancel := context.WithTimeout(ctx, migrationTimeout)
	defer cancel()
	d, err := openDatabase(ctx, url)
	if err != nil {
		return err
	}
	defer func() { _ = d.Close() }()
	res, err := d.db.ExecContext(ctx, `INSERT INTO fleet_account_grants (fleet_id, account_id)
		SELECT f.id, a.id FROM fleets f CROSS JOIN accounts a ON CONFLICT DO NOTHING`)
	if err != nil {
		return fmt.Errorf("grant the fleets to the accounts: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("count the fleet grants: %w", err)
	}
	_, err = fmt.Fprintf(env.Stdout, "%d new fleet grants\n", n)
	return err
}
