// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package oracle holds the integrity rules of the control database (stress-test-plan.md, section 8, "Control database").
// Each rule has an id, a sentence and a query that returns one line per offending row. Load tests, race tests and the
// fault tests call the same rules instead of keeping private checks.
//
// The package imports no control plane service and no test SDK: it needs only a way to run a query, so it can later
// run against a database the run itself started, with a read-only role.
//
// The tests of the package need a superuser database URL (ROBOTELOS_TEST_DATABASE_URL, or the Testcontainers default):
// they write corrupt rows with session_replication_role = replica. The rules themselves need only to read.
package oracle

import (
	"context"
	"database/sql"
)

// Querier is the one thing a rule needs from a database. *sql.DB satisfies it.
type Querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// Scope narrows the rules to one run.
type Scope struct {
	// Account limits the rules to one account (a uuid). Empty means every account.
	Account string
	// Counts is the generator's accounting for CP-A1. Empty means CP-A1 has nothing to check.
	Counts []Count
	// Skip names rules that cannot hold in this run, for example CP-O1 when no reconciler runs. Say why where it is set.
	Skip []string
}

// Count is what the client knows about one table: how many rows were there before, how many creations were
// acknowledged, and how many failed in a way that leaves it unknown whether the row was stored.
type Count struct {
	Table        string
	Before       int64
	Acknowledged int64
	Ambiguous    int64
}

// Rule is one invariant of the control database.
type Rule struct {
	ID       string
	Sentence string
	Find     func(ctx context.Context, q Querier, s Scope) ([]string, error)
}
