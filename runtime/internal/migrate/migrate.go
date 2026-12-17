// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package migrate applies the SQL files in db/migrations with version tracking.
//
// PostgreSQL has transactional DDL but no migration system of its own: it does
// not remember which scripts ran. This package adds the minimum: a version table,
// a checksum per applied file (an edit of an applied migration is an error), one
// transaction per migration together with its version row, and an advisory lock
// so that two migrators started at once take turns.
//
// A file whose first line is "-- robotelos:online" runs outside a transaction (for
// CREATE INDEX CONCURRENTLY, which cannot run inside one); it must be safe to
// run again, because a crash can leave it half done, and its version row is
// written afterwards.
package migrate

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// Migration is one SQL file.
type Migration struct {
	Version  string // the timestamp prefix of the file name, for example "20261113120100"
	Name     string // the file name
	SQL      string
	Checksum string
	Online   bool
}

// The version is a UTC timestamp, YYYYMMDDHHMMSS, as Supabase uses. Timestamps
// make two branches that each add a migration pick different versions.
var fileRe = regexp.MustCompile(`^(\d{14})_[a-z0-9_]+\.sql$`)

// LoadDir reads the migrations of a directory in version order.
func LoadDir(dir string) ([]Migration, error) {
	return LoadFS(os.DirFS(dir), ".")
}

// LoadDirs reads several chains as one: every file of every directory, ordered by version. A version
// may appear in one chain only. A single installation that keeps the engine's and the control plane's
// tables in one database applies both this way; separate databases apply one chain each.
func LoadDirs(dirs ...string) ([]Migration, error) {
	var all []Migration
	for _, d := range dirs {
		ms, err := LoadDir(d)
		if err != nil {
			return nil, err
		}
		all = append(all, ms...)
	}
	return mergeChains(all)
}

// LoadInstance reads the engine chain in dir and, when it exists, the control chain next to it
// (../control/migrations): what one installation with a single database applies.
func LoadInstance(dir string) ([]Migration, error) {
	control := filepath.Join(dir, "..", "control", "migrations")
	if st, err := os.Stat(control); err == nil && st.IsDir() {
		return LoadDirs(dir, control)
	}
	return LoadDir(dir)
}

// LoadInstanceFS is LoadInstance over an embedded file system, where dir is the engine chain's directory.
func LoadInstanceFS(fsys fs.FS, dir string) ([]Migration, error) {
	engine, err := LoadFS(fsys, dir)
	if err != nil {
		return nil, err
	}
	control, err := LoadFS(fsys, path.Join(dir, "..", "control", "migrations"))
	if err != nil {
		return engine, nil //nolint:nilerr // an engine chain with no control chain beside it is complete
	}
	return mergeChains(append(engine, control...))
}

func mergeChains(all []Migration) ([]Migration, error) {
	sort.Slice(all, func(i, j int) bool { return all[i].Version < all[j].Version })
	for i := 1; i < len(all); i++ {
		if all[i].Version == all[i-1].Version {
			return nil, fmt.Errorf("migrations %q and %q share the version %s", all[i-1].Name, all[i].Name, all[i].Version)
		}
	}
	return all, nil
}

// LoadFS reads the migrations under dir of fsys in version order. The robotelos CLI
// uses it with the migrations embedded in the binary; LoadDir uses it for a directory.
func LoadFS(fsys fs.FS, dir string) ([]Migration, error) {
	entries, err := fs.Glob(fsys, path.Join(dir, "*.sql"))
	if err != nil {
		return nil, fmt.Errorf("list migrations: %w", err)
	}
	sort.Strings(entries)
	var out []Migration
	seen := map[string]string{}
	for _, p := range entries {
		name := path.Base(p)
		m := fileRe.FindStringSubmatch(name)
		if m == nil {
			return nil, fmt.Errorf("migration %q: the name must look like 20261113120000_what_it_does.sql", name)
		}
		if other, dup := seen[m[1]]; dup {
			return nil, fmt.Errorf("migrations %q and %q share the version %s", other, name, m[1])
		}
		seen[m[1]] = name
		raw, err := fs.ReadFile(fsys, p)
		if err != nil {
			return nil, fmt.Errorf("read migration %s: %w", name, err)
		}
		sum := sha256.Sum256(raw)
		text := string(raw)
		out = append(out, Migration{
			Version: m[1], Name: name, SQL: text, Checksum: hex.EncodeToString(sum[:]),
			Online: strings.HasPrefix(strings.TrimSpace(text), "-- robotelos:online"),
		})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no SQL migrations found in %q", dir)
	}
	return out, nil
}

// ErrChecksum means an applied migration file was edited afterwards.
var ErrChecksum = errors.New("migrate: an applied migration was changed")

// Apply runs every migration that has not run yet. It is safe to call from
// several processes at once and safe to call again. It waits for the migration lock as long as ctx allows; a
// statement that then waits longer than the lock timeout (WithLockTimeout) fails with pglock.ErrLockTimeout and its
// migration is not recorded.
func Apply(ctx context.Context, db *sql.DB, migrations []Migration, opts ...Option) error {
	o, err := resolve(opts)
	if err != nil {
		return err
	}
	// One connection for the whole run: the advisory lock belongs to the session.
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

	for _, m := range migrations {
		if sum, ok := applied[m.Version]; ok {
			if sum != m.Checksum {
				return fmt.Errorf("%w: %s (applied checksum %s, file checksum %s); add a new migration instead", ErrChecksum, m.Name, sum[:12], m.Checksum[:12])
			}
			continue
		}
		if err := applyOne(ctx, conn, m); err != nil {
			return err
		}
	}
	return nil
}

// querier is what readApplied needs; *sql.DB and *sql.Conn both satisfy it.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// readApplied returns the checksum of every version recorded as applied.
func readApplied(ctx context.Context, q querier) (map[string]string, error) {
	return readAppliedTable(ctx, q, "robotelos_schema_migrations")
}

func readAppliedTable(ctx context.Context, q querier, table string) (map[string]string, error) {
	applied := map[string]string{}
	rows, err := q.QueryContext(ctx, `SELECT version, checksum FROM `+table)
	if err != nil {
		return nil, fmt.Errorf("migrate: read applied versions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var v, sum string
		if err := rows.Scan(&v, &sum); err != nil {
			return nil, fmt.Errorf("migrate: scan applied versions: %w", err)
		}
		applied[v] = sum
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("migrate: read applied versions: %w", err)
	}
	return applied, nil
}

// State says how a migration file compares with what the database has recorded.
type State string

const (
	// StatePending means the file has not been applied yet.
	StatePending State = "pending"
	// StateApplied means the file was applied and has not changed since.
	StateApplied State = "applied"
	// StateChanged means the file was applied, but its contents differ now. Apply refuses it.
	StateChanged State = "changed"
)

// Entry is one migration file and its state.
type Entry struct {
	Migration
	State State
}

// Report compares the migration files with the recorded versions.
type Report struct {
	Entries []Entry
	// Orphans are recorded versions that have no file in the directory.
	Orphans []string
	// Recorded is every recorded version with its checksum, also those of other chains. Two chains can use the same
	// version number, so only the checksum tells which file a recorded version is.
	Recorded map[string]string
}

// Compare classifies each file against the applied checksums. It is pure, so
// the rules can be tested without a database.
func Compare(migrations []Migration, applied map[string]string) Report {
	r := Report{Recorded: make(map[string]string, len(applied))}
	for v, sum := range applied {
		r.Recorded[v] = sum
	}
	known := map[string]bool{}
	for _, m := range migrations {
		known[m.Version] = true
		state := StatePending
		if sum, ok := applied[m.Version]; ok {
			state = StateApplied
			if sum != m.Checksum {
				state = StateChanged
			}
		}
		r.Entries = append(r.Entries, Entry{Migration: m, State: state})
	}
	for v := range applied {
		if !known[v] {
			r.Orphans = append(r.Orphans, v)
		}
	}
	sort.Strings(r.Orphans)
	return r
}

// Inspect reads the recorded versions without changing the database. A database
// that has no version table yet has nothing applied.
func Inspect(ctx context.Context, db *sql.DB, migrations []Migration) (Report, error) {
	var exists bool
	if err := db.QueryRowContext(ctx, `SELECT to_regclass('robotelos_schema_migrations') IS NOT NULL`).Scan(&exists); err != nil {
		return Report{}, fmt.Errorf("migrate: look for the version table: %w", err)
	}
	applied := map[string]string{}
	if exists {
		var err error
		if applied, err = readApplied(ctx, db); err != nil {
			return Report{}, err
		}
	}
	return Compare(migrations, applied), nil
}

// createdNameRe is the rule for the name part of a new migration file.
var createdNameRe = regexp.MustCompile(`^[a-z0-9]+(_[a-z0-9]+)*$`)

// CheckName reports whether name may be the name part of a new migration file. A command calls it before Create
// to tell a usage mistake from a failure to write the file.
func CheckName(name string) error {
	if !createdNameRe.MatchString(name) {
		return fmt.Errorf("migration name %q: use lowercase letters, digits and single underscores, for example create_employees", name)
	}
	return nil
}

// Create writes an empty migration file named after now (UTC) and returns its path.
// It never overwrites an existing file, and it refuses a name that CheckName refuses.
func Create(dir, name string, now time.Time) (string, error) {
	if err := CheckName(name); err != nil {
		return "", err
	}
	path := filepath.Join(dir, now.UTC().Format("20060102150405")+"_"+name+".sql")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return "", fmt.Errorf("create migration: %w", err)
	}
	if _, err := f.WriteString("-- Write DDL that can run twice (IF NOT EXISTS, DROP POLICY IF EXISTS before CREATE POLICY).\n"); err != nil {
		_ = f.Close()
		return "", fmt.Errorf("write migration: %w", err)
	}
	if err := f.Close(); err != nil {
		return "", fmt.Errorf("write migration: %w", err)
	}
	return path, nil
}

func applyOne(ctx context.Context, conn *sql.Conn, m Migration) error {
	record := `INSERT INTO robotelos_schema_migrations (version, name, checksum) VALUES ($1, $2, $3)`
	if m.Online {
		if _, err := conn.ExecContext(ctx, m.SQL); err != nil {
			return wrapExec("migrate: apply "+m.Name+" (online)", err)
		}
		if _, err := conn.ExecContext(ctx, record, m.Version, m.Name, m.Checksum); err != nil {
			return fmt.Errorf("migrate: record %s: %w", m.Name, err)
		}
		return nil
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("migrate: begin %s: %w", m.Name, err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, m.SQL); err != nil {
		return wrapExec("migrate: apply "+m.Name, err)
	}
	if _, err := tx.ExecContext(ctx, record, m.Version, m.Name, m.Checksum); err != nil {
		return fmt.Errorf("migrate: record %s: %w", m.Name, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("migrate: commit %s: %w", m.Name, err)
	}
	return nil
}

// discardMigrationConn prevents a session-level migration lock from surviving
// in database/sql's pool when its ownership cannot be confirmed or released.
func discardMigrationConn(conn *sql.Conn) {
	_ = conn.Raw(func(any) error { return driver.ErrBadConn })
}

// DryRun runs the pending migrations inside one transaction and always rolls it back, so
// that the SQL is checked against the real database without changing it. It records no
// versions. Online migrations cannot run in a transaction, so they are refused up front.
func DryRun(ctx context.Context, db *sql.DB, pending []Migration, opts ...Option) error {
	o, err := resolve(opts)
	if err != nil {
		return err
	}
	for _, m := range pending {
		if m.Online {
			return fmt.Errorf("migrate: %s is an online migration (for example CREATE INDEX CONCURRENTLY), which cannot run in a transaction, so it cannot be dry-run", m.Name)
		}
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("migrate: begin dry run: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := pglock.SetLockTimeoutSQL(ctx, tx, o.lockTimeout); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	for _, m := range pending {
		if _, err := tx.ExecContext(ctx, m.SQL); err != nil {
			return wrapExec("migrate: dry run of "+m.Name+" failed (nothing was changed)", err)
		}
	}
	return nil
}
