//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migrate

import (
	"context"
	"database/sql"
	"time"
)

// TakeMigrationLockWithForTest exposes the lock-attempt seam to external-package
// integration tests without exporting it from the production package.
func TakeMigrationLockWithForTest(ctx context.Context, conn *sql.Conn, attempt func(context.Context, *sql.Conn) (bool, error)) error {
	return takeMigrationLockWith(ctx, conn, attempt)
}

// LockAndBoundForTest exposes lockAndBound to external-package integration tests (pgtest imports migrate, so an
// internal test cannot open a database).
func LockAndBoundForTest(ctx context.Context, conn *sql.Conn, bound time.Duration) (release func(), err error) {
	return lockAndBound(ctx, conn, bound)
}
