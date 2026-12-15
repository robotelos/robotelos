// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"testing"
)

// brokenDB is a database that fails where the test says: at the connection, or at the first statement of a transaction it began.
type brokenDB struct{ connect, prepare error }

func (b brokenDB) Connect(context.Context) (driver.Conn, error) {
	if b.connect != nil {
		return nil, b.connect
	}
	return brokenConn(b), nil
}

func (brokenDB) Driver() driver.Driver { return nil }

type brokenConn brokenDB

func (c brokenConn) Prepare(string) (driver.Stmt, error) { return nil, c.prepare }
func (brokenConn) Close() error                          { return nil }
func (brokenConn) Begin() (driver.Tx, error)             { return brokenTx{}, nil }
func (brokenConn) BeginTx(context.Context, driver.TxOptions) (driver.Tx, error) {
	return brokenTx{}, nil
}

type brokenTx struct{}

func (brokenTx) Commit() error   { return nil }
func (brokenTx) Rollback() error { return nil }

// Who started the work cannot be told when the database cannot be read: the caller gets the cause, never ErrNotYourWork, so that a person
// is not refused for a fault of the platform.
func TestWhoStartedTheWorkIsAnErrorWhenTheDatabaseFails(t *testing.T) {
	down, refused := errors.New("the database is down"), errors.New("the statement was refused")
	for name, tc := range map[string]struct {
		db   brokenDB
		want error
	}{
		"no connection":             {brokenDB{connect: down}, down},
		"the account cannot be set": {brokenDB{prepare: refused}, refused},
	} {
		t.Run(name, func(t *testing.T) {
			db := sql.OpenDB(tc.db)
			defer func() { _ = db.Close() }()
			err := RequireStarter(t.Context(), db, "acct_1", "run_1", "par_owner")
			if !errors.Is(err, tc.want) || errors.Is(err, ErrNotYourWork) {
				t.Fatalf("RequireStarter = %v, want %v and not ErrNotYourWork", err, tc.want)
			}
		})
	}
}
