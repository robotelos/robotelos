// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migrate

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"
)

// RepairStatus is what a repair records for a version.
type RepairStatus string

const (
	// RepairApplied records a version as applied without running its SQL. It is for a
	// schema that already has the migration's changes, made by hand.
	RepairApplied RepairStatus = "applied"
	// RepairReverted deletes the record, so the next up applies the migration again.
	// It does not undo the SQL that was run.
	RepairReverted RepairStatus = "reverted"
)

// ParseRepairStatus accepts the two repair statuses and nothing else.
func ParseRepairStatus(s string) (RepairStatus, error) {
	switch RepairStatus(s) {
	case RepairApplied, RepairReverted:
		return RepairStatus(s), nil
	}
	return "", fmt.Errorf("repair status %q: use applied or reverted", s)
}

// RepairAction is the single change a repair makes to the version table.
type RepairAction struct {
	Insert *Migration // record this file as applied, with its own checksum
	Delete string     // forget the record of this version
}

// PlanRepair decides what a repair of version does, from the current report. It is pure,
// so the rules can be tested without a database. A repair never rewrites the checksum of a
// recorded version: a changed file is refused, and the way out is a new migration.
func PlanRepair(r Report, version string, status RepairStatus) (RepairAction, error) {
	var entry *Entry
	for i := range r.Entries {
		if r.Entries[i].Version == version {
			entry = &r.Entries[i]
			break
		}
	}
	switch status {
	case RepairApplied:
		if entry == nil {
			return RepairAction{}, fmt.Errorf("no migration file with version %s", version)
		}
		switch entry.State {
		case StatePending:
			m := entry.Migration
			return RepairAction{Insert: &m}, nil
		case StateApplied:
			return RepairAction{}, fmt.Errorf("migration %s is already recorded as applied", version)
		default:
			return RepairAction{}, fmt.Errorf("migration %s was applied, but its file has changed since; repair never rewrites a checksum, add a new migration instead", version)
		}
	case RepairReverted:
		if entry != nil && entry.State == StateChanged {
			return RepairAction{}, fmt.Errorf("migration %s was applied, but its file has changed since; forgetting it would run the edited SQL again, add a new migration instead", version)
		}
		if entry != nil && entry.State == StateApplied {
			return RepairAction{Delete: version}, nil
		}
		if entry == nil {
			if slices.Contains(r.Orphans, version) {
				return RepairAction{Delete: version}, nil
			}
			return RepairAction{}, fmt.Errorf("no record of version %s to forget", version)
		}
		return RepairAction{}, fmt.Errorf("migration %s is pending: nothing is recorded to forget", version)
	}
	return RepairAction{}, fmt.Errorf("unknown repair status %q", status)
}

// Repair records or forgets one version, after checking it with PlanRepair against the
// database. It holds the same lock as Apply, so a repair and an up cannot interleave.
// It runs no migration SQL.
func Repair(ctx context.Context, db *sql.DB, migrations []Migration, version string, status RepairStatus, opts ...Option) error {
	o, err := resolve(opts)
	if err != nil {
		return err
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("migrate: get connection: %w", err)
	}
	defer func() { _ = conn.Close() }()
	release, err := lockAndBound(ctx, conn, o.lockTimeout)
	if err != nil {
		return err
	}
	defer release()
	if err := createVersionTable(ctx, conn); err != nil {
		return err
	}
	applied, err := readApplied(ctx, conn)
	if err != nil {
		return err
	}
	act, err := PlanRepair(Compare(migrations, applied), version, status)
	if err != nil {
		return err
	}
	switch {
	case act.Insert != nil:
		if _, err := conn.ExecContext(ctx, `INSERT INTO robotelos_schema_migrations (version, name, checksum) VALUES ($1, $2, $3)`,
			act.Insert.Version, act.Insert.Name, act.Insert.Checksum); err != nil {
			return wrapExec("migrate: record "+act.Insert.Name, err)
		}
	case act.Delete != "":
		res, err := conn.ExecContext(ctx, `DELETE FROM robotelos_schema_migrations WHERE version = $1`, act.Delete)
		if err != nil {
			return wrapExec("migrate: forget "+act.Delete, err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return errors.New("migrate: the record to forget is already gone")
		}
	}
	return nil
}

// takeMigrationLock waits for the migration lock without making PostgreSQL
// track this wait in its deadlock graph. Several migrators can arrive together;
// a blocking advisory lock can be selected as a deadlock victim when another
// migration lock holder is itself waiting on DDL. Backoff bounds query traffic
// while still respecting cancellation.
func takeMigrationLock(ctx context.Context, conn *sql.Conn) error {
	return takeMigrationLockWith(ctx, conn, tryMigrationLock)
}

func tryMigrationLock(ctx context.Context, conn *sql.Conn) (bool, error) {
	var acquired bool
	err := conn.QueryRowContext(ctx, `SELECT pg_try_advisory_lock(hashtextextended('robotelos.migrate', 0))`).Scan(&acquired)
	return acquired, err
}

func takeMigrationLockWith(ctx context.Context, conn *sql.Conn, attempt func(context.Context, *sql.Conn) (bool, error)) error {
	delay := 10 * time.Millisecond
	for {
		acquired, err := attempt(ctx, conn)
		if err != nil {
			// Query cancellation can race with the server granting the lock and
			// sending its result. Resolve ownership on this session before pooling
			// it again; if that cannot be confirmed, discard the backend.
			releaseMigrationLock(conn)
			return err
		}
		if acquired {
			return nil
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			return ctx.Err()
		case <-timer.C:
		}
		if delay < 500*time.Millisecond {
			delay *= 2
			if delay > 500*time.Millisecond {
				delay = 500 * time.Millisecond
			}
		}
	}
}

// releaseMigrationLock uses a detached, bounded context so caller cancellation
// cannot skip cleanup. A failed or contradictory unlock makes the session
// unsafe to return to the pool.
func releaseMigrationLock(conn *sql.Conn) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var released bool
	if err := conn.QueryRowContext(ctx, `SELECT pg_advisory_unlock(hashtextextended('robotelos.migrate', 0))`).Scan(&released); err != nil || !released {
		discardMigrationConn(conn)
	}
}

// createVersionTable makes the version table if it does not exist yet. Apply and Repair share it.
func createVersionTable(ctx context.Context, conn *sql.Conn) error {
	if _, err := conn.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS robotelos_schema_migrations (
		version text PRIMARY KEY,
		name text NOT NULL,
		checksum text NOT NULL,
		applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		return wrapExec("migrate: create the version table", err)
	}
	return nil
}
