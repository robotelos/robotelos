//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"database/sql"
	"testing"
)

// opStatus is a named string type, as a typed state would be.
type opStatus string

// A driver-contract test for a later step (R1): no red exists, because no production code is
// involved. It pins that a named string type scans from the real state column, binds as a query
// argument through the pgx stdlib driver (as recordTx binds state), and that NULL goes through a
// nullable form.
func TestANamedStringTypeScansBindsAndHandlesNull(t *testing.T) {
	r := newStaleRig(t)
	r.seed("capability", staleEffect, "DISPATCHING", 1)

	var state opStatus
	if err := r.admin.QueryRowContext(r.ctx, `SELECT state FROM robotelos_engine_operations WHERE run_id = $1`, r.runID).Scan(&state); err != nil {
		t.Fatalf("scan the state: %v", err)
	}
	if state != "DISPATCHING" {
		t.Errorf("state = %q, want DISPATCHING", state)
	}

	// Bound as an argument, as recordTx binds state.
	next := opStatus("UNKNOWN")
	res, err := r.admin.ExecContext(r.ctx, `UPDATE robotelos_engine_operations SET state = $2 WHERE run_id = $1 AND state = $3`, r.runID, next, state)
	if err != nil {
		t.Fatalf("bind the state: %v", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		t.Errorf("the update changed %d rows, want 1", n)
	}
	if got := r.str(opState); got != "UNKNOWN/1" {
		t.Errorf("the operation is %s, want UNKNOWN/1", got)
	}

	// NULL: the result column of an unrecorded operation is NULL.
	var result sql.Null[opStatus]
	if err := r.admin.QueryRowContext(r.ctx, `SELECT result::text FROM robotelos_engine_operations WHERE run_id = $1`, r.runID).Scan(&result); err != nil {
		t.Fatalf("scan NULL: %v", err)
	}
	if result.Valid {
		t.Errorf("result = %q, want NULL", result.V)
	}
	var isNull bool
	if err := r.admin.QueryRowContext(r.ctx, `SELECT $1::text IS NULL`, sql.Null[opStatus]{}).Scan(&isNull); err != nil || !isNull {
		t.Errorf("a NULL named string bound as %v (err %v), want NULL", isNull, err)
	}
	if err := r.admin.QueryRowContext(r.ctx, `SELECT $1::text = 'UNKNOWN'`, sql.Null[opStatus]{V: "UNKNOWN", Valid: true}).Scan(&isNull); err != nil || !isNull {
		t.Errorf("a valid nullable named string bound wrongly: %v (err %v)", isNull, err)
	}
}
