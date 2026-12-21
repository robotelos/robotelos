//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"regexp"
	"sort"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/steps"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// Wait kinds: the values the CHECK on robotelos_engine_waits.kind allows. The engine names them
// only in SQL, so the constants live here and pin the list.
const (
	waitKindInput    = "INPUT"
	waitKindApproval = "APPROVAL"
	waitKindTimer    = "TIMER" // a watch between two reads (observe.go)
)

var checkItem = regexp.MustCompile(`'([^']*)'::text`)

// checkList returns the values of the one IN-list CHECK constraint on a column of a table
// in the test's own schema. It fails unless there is exactly one such constraint.
func checkList(ctx context.Context, t *testing.T, sch pgtest.Schema, table, column string) []string {
	t.Helper()
	db := pgtest.OpenDB(t, sch.Admin, 2)
	rows, err := db.QueryContext(ctx, `
		SELECT pg_get_constraintdef(c.oid)
		FROM pg_constraint c
		JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = ANY (c.conkey)
		WHERE c.contype = 'c'
		  AND c.connamespace = current_schema()::regnamespace
		  AND c.conrelid = $1::regclass
		  AND a.attname = $2
		  AND array_length(c.conkey, 1) = 1`, table, column)
	if err != nil {
		t.Fatalf("read the checks of %s.%s: %v", table, column, err)
	}
	defer func() { _ = rows.Close() }()
	var defs []string
	for rows.Next() {
		var def string
		if err := rows.Scan(&def); err != nil {
			t.Fatal(err)
		}
		defs = append(defs, def)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(defs) != 1 {
		t.Fatalf("%s.%s: want exactly one single-column CHECK, got %d: %v", table, column, len(defs), defs)
	}
	var values []string
	for _, m := range checkItem.FindAllStringSubmatch(defs[0], -1) {
		values = append(values, m[1])
	}
	if len(values) == 0 {
		t.Fatalf("%s.%s: no IN-list items in %q", table, column, defs[0])
	}
	return values
}

// TestStateConstantsMatchTheDatabaseChecks pins the Go constants for operation states, run
// statuses, wait kinds and wait statuses to the CHECK lists of the migrations, in both directions.
func TestStateConstantsMatchTheDatabaseChecks(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	sch := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	cases := []struct {
		table, column string
		goValues      []string
	}{
		{"robotelos_engine_operations", "state", []string{
			string(steps.StateAuthorized), string(steps.StateDispatching), string(steps.StateSucceeded),
			string(steps.StateFailed), string(steps.StateUnknown), string(steps.StateCancelled),
		}},
		{"robotelos_engine_runs", "status", []string{string(runRunning), string(runCompleted), string(runPaused), string(runCancelled)}},
		{"robotelos_engine_waits", "kind", []string{waitKindInput, waitKindApproval, waitKindTimer}},
		{"robotelos_engine_waits", "status", []string{
			waitOpen, waitResolved, waitExpired, waitCancelled, waitSuperseded,
		}},
	}
	for _, c := range cases {
		t.Run(c.table+"."+c.column, func(t *testing.T) {
			db := checkList(ctx, t, sch, c.table, c.column)
			want := append([]string(nil), db...)
			got := append([]string(nil), c.goValues...)
			sort.Strings(want)
			sort.Strings(got)
			inDB := map[string]bool{}
			for _, v := range want {
				inDB[v] = true
			}
			inGo := map[string]bool{}
			for _, v := range got {
				inGo[v] = true
			}
			for _, v := range got {
				if !inDB[v] {
					t.Errorf("Go value %q is not allowed by the database (%v)", v, want)
				}
			}
			for _, v := range want {
				if !inGo[v] {
					t.Errorf("database value %q has no Go constant (%v)", v, got)
				}
			}
		})
	}
}
