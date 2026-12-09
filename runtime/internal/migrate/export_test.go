//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migrate

import (
	"context"
	"database/sql"
)

// TakeMigrationLockWithForTest exposes the lock-attempt seam to external-package
// integration tests without exporting it from the production package.
func TakeMigrationLockWithForTest(ctx context.Context, conn *sql.Conn, attempt func(context.Context, *sql.Conn) (bool, error)) error {
	return takeMigrationLockWith(ctx, conn, attempt)
}
