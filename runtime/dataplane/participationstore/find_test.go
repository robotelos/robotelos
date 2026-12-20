// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationstore

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

// The finder has no database here: a value that is refused never reaches it.
func TestTheFinderRefusesAQuestionThatNamesNoInstallationOrMediaServer(t *testing.T) {
	if f, err := NewFinder(nil); f != nil || !errors.Is(err, ErrInvalid) {
		t.Errorf("no database: %v, %v", f, err)
	}
	for name, c := range map[string]struct {
		provider, prefix string
		limit            int
	}{
		"no provider":         {"", "rbt-test-", 1},
		"a long provider":     {strings.Repeat("p", 65), "rbt-test-", 1},
		"no prefix":           {"asterisk", "", 1},
		"no calls":            {"asterisk", "rbt-test-", 0},
		"a negative limit":    {"asterisk", "rbt-test-", -1},
		"more than the limit": {"asterisk", "rbt-test-", MostStranded + 1},
	} {
		if keys, err := new(Finder).Stranded(t.Context(), c.provider, c.prefix, c.limit); keys != nil || !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v, %v, want ErrInvalid", name, keys, err)
		}
	}
}

// The store has no database here, too.
func TestAPauseThatTheTablesWouldRefuseIsInvalid(t *testing.T) {
	s := &Store{timing: testTiming, now: time.Now}
	own := Ownership{Key: testKey, Owner: "me", Epoch: 1}
	noCall := own
	noCall.Key.Generation = 0
	for name, c := range map[string]struct {
		own         Ownership
		first, most time.Duration
	}{
		"no generation":              {noCall, time.Second, time.Second},
		"no first pause":             {own, 0, time.Second},
		"a negative first pause":     {own, -time.Second, time.Second},
		"less than the clock counts": {own, time.Microsecond - 1, time.Second},
		"the first is the longest":   {own, 2 * time.Second, time.Second},
		"more than an hour":          {own, time.Second, time.Hour + 1},
	} {
		for op, err := range map[string]error{
			"start a check": s.StartCheck(t.Context(), c.own, c.first, c.most),
			"postpone":      s.Postpone(t.Context(), c.own, c.first, c.most),
		} {
			if !errors.Is(err, ErrInvalid) {
				t.Errorf("%s, %s: %v, want ErrInvalid", op, name, err)
			}
		}
	}
}

func TestTheLongestWaitCoversTheLeaseAndTheCommand(t *testing.T) {
	for want, timing := range map[time.Duration]Timing{
		11 * time.Second: {Lease: 6 * time.Second, Command: 5 * time.Second, Settle: 5 * time.Second},
		12 * time.Second: {Lease: 6 * time.Second, Command: 7 * time.Second, Settle: 5 * time.Second},
	} {
		if got := (&Store{timing: timing}).LongestWait(); got != want {
			t.Errorf("%+v: %v, want %v", timing, got, want)
		}
	}
}

// Without names nothing is asked: the finder has no database here.
func TestNoNamesAreInUseWithoutAQuestion(t *testing.T) {
	for _, names := range [][]string{nil, {}} {
		if used, err := new(Finder).InUse(t.Context(), names); err != nil || used == nil || len(used) != 0 {
			t.Errorf("%q: %v, %v, want an empty answer", names, used, err)
		}
	}
}

// A statement that returns no row at all is no answer, and not "nothing in use".
func TestNoRowIsNoAnswer(t *testing.T) {
	db := sql.OpenDB(noRows{})
	t.Cleanup(func() { _ = db.Close() })
	f, err := NewFinder(db)
	if err != nil {
		t.Fatal(err)
	}
	if used, err := f.InUse(t.Context(), []string{"rbt-test-one"}); !errors.Is(err, ErrRefused) || used != nil {
		t.Fatalf("%v, %v, want ErrRefused", used, err)
	}
}

// noRows is a database whose every query returns no row.
type noRows struct{}

func (noRows) Connect(context.Context) (driver.Conn, error) { return noRows{}, nil }
func (noRows) Driver() driver.Driver                        { return nil }
func (noRows) Prepare(string) (driver.Stmt, error)          { return noRows{}, nil }
func (noRows) Close() error                                 { return nil }
func (noRows) Begin() (driver.Tx, error)                    { return nil, errors.ErrUnsupported }
func (noRows) CheckNamedValue(*driver.NamedValue) error     { return nil }
func (noRows) NumInput() int                                { return -1 }
func (noRows) Exec([]driver.Value) (driver.Result, error)   { return nil, errors.ErrUnsupported }
func (noRows) Query([]driver.Value) (driver.Rows, error)    { return noRows{}, nil }
func (noRows) Columns() []string                            { return []string{"recovery", "sweeper", "resource_id"} }
func (noRows) Next([]driver.Value) error                    { return io.EOF }
