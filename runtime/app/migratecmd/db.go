// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migratecmd

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/robotelos/robotelos/runtime/internal/migrate"
	"github.com/robotelos/robotelos/runtime/internal/obs"
)

// database is the one pool of a migrate command. It calls the migrate package directly so that the command
// can pass the lock bound (migrate.WithLockTimeout) to each operation.
type database struct{ db *sql.DB }

func openDatabase(ctx context.Context, url string) (*database, error) {
	db := obs.OpenSQL(url, obs.Providers{})
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping PostgreSQL: %w", err)
	}
	return &database{db: db}, nil
}

func (d *database) Close() error { return d.db.Close() }

func (d *database) InspectMigrations(ctx context.Context, ms []migrate.Migration) (migrate.Report, error) {
	return migrate.Inspect(ctx, d.db, ms)
}

func (d *database) ApplyMigrations(ctx context.Context, ms []migrate.Migration, opts ...migrate.Option) error {
	return migrate.Apply(ctx, d.db, ms, opts...)
}

func (d *database) DryRunMigrations(ctx context.Context, ms []migrate.Migration, opts ...migrate.Option) error {
	return migrate.DryRun(ctx, d.db, ms, opts...)
}

func (d *database) Repair(ctx context.Context, ms []migrate.Migration, version string, status migrate.RepairStatus, opts ...migrate.Option) error {
	return migrate.Repair(ctx, d.db, ms, version, status, opts...)
}
