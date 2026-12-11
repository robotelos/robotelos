// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package pgfixtures

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// fakeRow answers one QueryRow: the values to scan, or an error.
type fakeRow struct {
	vals []any
	err  error
}

func (r fakeRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	if len(dest) != len(r.vals) {
		return fmt.Errorf("fake: scan of %d values into %d destinations", len(r.vals), len(dest))
	}
	for i, v := range r.vals {
		d := reflect.ValueOf(dest[i]).Elem()
		if v == nil {
			d.Set(reflect.Zero(d.Type()))
			continue
		}
		d.Set(reflect.ValueOf(v))
	}
	return nil
}

// statement is one statement the fake saw.
type statement struct {
	ctx  context.Context
	sql  string
	args []any
}

// fakeDB answers statements by the first rule whose substring the SQL contains. A rule's answer function is called
// with the statement, so a rule can change its answer over calls.
type fakeDB struct {
	mu    sync.Mutex
	rows  []rowRule
	execs []execRule
	seen  []statement
}

type rowRule struct {
	match  string
	answer func(statement) fakeRow
}

type execRule struct {
	match  string
	answer func(statement) error
}

func (f *fakeDB) onRow(match string, answer func(statement) fakeRow) {
	f.rows = append(f.rows, rowRule{match, answer})
}

func (f *fakeDB) onExec(match string, answer func(statement) error) {
	f.execs = append(f.execs, execRule{match, answer})
}

func (f *fakeDB) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	st := statement{ctx, sql, args}
	f.mu.Lock()
	f.seen = append(f.seen, st)
	rules := f.rows
	f.mu.Unlock()
	for _, r := range rules {
		if strings.Contains(sql, r.match) {
			return r.answer(st)
		}
	}
	return fakeRow{err: fmt.Errorf("fake: no rule for %q", sql)}
}

func (f *fakeDB) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	st := statement{ctx, sql, args}
	f.mu.Lock()
	f.seen = append(f.seen, st)
	rules := f.execs
	f.mu.Unlock()
	for _, r := range rules {
		if strings.Contains(sql, r.match) {
			return pgconn.NewCommandTag("UPDATE 1"), r.answer(st)
		}
	}
	return pgconn.CommandTag{}, fmt.Errorf("fake: no rule for %q", sql)
}

func (f *fakeDB) count(match string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, s := range f.seen {
		if strings.Contains(s.sql, match) {
			n++
		}
	}
	return n
}

func (f *fakeDB) last(match string) statement {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, s := range slices.Backward(f.seen) {
		if strings.Contains(s.sql, match) {
			return s
		}
	}
	return statement{}
}

func always(r fakeRow) func(statement) fakeRow { return func(statement) fakeRow { return r } }

const testAccount = "00000000-0000-0000-0000-0000000000b1"

// scopedDB is a fake whose connection is scoped to testAccount and whose account has the events given (JSON).
func scopedDB(events string) *fakeDB {
	f := &fakeDB{}
	f.onRow("robotelos_account_id()", always(fakeRow{vals: []any{true}}))
	f.onRow("'to_is_error', to_is_error", always(fakeRow{vals: []any{[]byte(events)}}))
	return f
}
