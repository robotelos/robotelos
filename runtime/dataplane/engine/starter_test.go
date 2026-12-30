// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"testing"
)

// A run that was started without a principal has nobody whose authority it acts with (ADR 0050, decisions 3 and 7): nobody may
// approve, change, stop, pause or resume it, and nobody may answer its questions. An empty caller is not admitted either.

func requestOf(t *testing.T, subject string) []byte {
	t.Helper()
	b, err := json.Marshal(Request{AccountID: "acct_1", ConversationID: "conv_1", TriggerEventID: "evt_1", Text: "book a table", Origin: Origin{Principal: subject}})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestNobodyCommandsARunWithoutAStarter(t *testing.T) {
	request := requestOf(t, "")
	for _, by := range []string{"", "par_bob", "par_alice"} {
		if err := requireStarter(request, by); !errors.Is(err, ErrNotYourWork) {
			t.Errorf("requireStarter(starterless, %q) = %v, want ErrNotYourWork", by, err)
		}
	}
}

func TestOnlyTheStarterCommandsARunWithAStarter(t *testing.T) {
	request := requestOf(t, "par_alice")
	if err := requireStarter(request, "par_alice"); err != nil {
		t.Errorf("the starter was refused: %v", err)
	}
	for _, by := range []string{"", "par_bob"} {
		if err := requireStarter(request, by); !errors.Is(err, ErrNotYourWork) {
			t.Errorf("requireStarter(par_alice's run, %q) = %v, want ErrNotYourWork", by, err)
		}
	}
}

func TestNobodyAnswersAQuestionThatNamesNoResponder(t *testing.T) {
	for _, by := range []string{"", "par_bob", "par_alice"} {
		if err := requireResponder("", by); !errors.Is(err, ErrNotYourWork) {
			t.Errorf("requireResponder(no one, %q) = %v, want ErrNotYourWork", by, err)
		}
	}
	if err := requireResponder("par_alice", "par_alice"); err != nil {
		t.Errorf("the named responder was refused: %v", err)
	}
	if err := requireResponder("par_alice", ""); !errors.Is(err, ErrNotYourWork) {
		t.Errorf("an empty caller = %v, want ErrNotYourWork", err)
	}
}

func TestNobodyAnswersAnObligationThatNamesNoResponder(t *testing.T) {
	o := modelObligation()
	o.Responders = nil
	for _, by := range []string{"", "par_1", "par_anyone"} {
		a := answerOf(o, by, map[string]string{"model_id": "large"})
		if err := o.Accept(a, obligationNow); !errors.Is(err, ErrWrongResponder) {
			t.Errorf("Accept by %q of an obligation without responders = %v, want ErrWrongResponder", by, err)
		}
		if err := o.admits(a, obligationNow); !errors.Is(err, ErrWrongResponder) {
			t.Errorf("admits by %q of an obligation without responders = %v, want ErrWrongResponder", by, err)
		}
	}
}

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
