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

// Who asks removes what is not in use. So an answer that is missing, broken or cut off is an error, and never a part of the names.
func TestABrokenAnswerIsNoAnswer(t *testing.T) {
	cut := errors.New("the connection broke")
	inUse := []driver.Value{false, true, "rbt-test-one"}
	for name, c := range map[string]struct {
		answer answer
		want   error // nil: any error
	}{
		"no row":                  {answer{end: io.EOF}, ErrRefused},
		"cut off after a name":    {answer{rows: [][]driver.Value{inUse}, end: cut}, cut},
		"cut off before any name": {answer{end: cut}, cut},
		"a row nobody can read":   {answer{rows: [][]driver.Value{inUse, {"maybe", true, "rbt-test-two"}}, end: io.EOF}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			db := sql.OpenDB(c.answer)
			t.Cleanup(func() { _ = db.Close() })
			f, err := NewFinder(db)
			if err != nil {
				t.Fatal(err)
			}
			if used, err := f.InUse(t.Context(), []string{"rbt-test-one", "rbt-test-two"}); err == nil || used != nil || (c.want != nil && !errors.Is(err, c.want)) {
				t.Fatalf("%v, %v, want no names and the error %v", used, err, c.want)
			}
		})
	}
}

// answer is a database that gives the same answer to every query: the rows, and then end.
type answer struct {
	rows [][]driver.Value
	end  error
}

func (a answer) Connect(context.Context) (driver.Conn, error) { return a, nil }
func (answer) Driver() driver.Driver                          { return nil }
func (a answer) Prepare(string) (driver.Stmt, error)          { return a, nil }
func (answer) Close() error                                   { return nil }
func (answer) Begin() (driver.Tx, error)                      { return nil, errors.ErrUnsupported }
func (answer) CheckNamedValue(*driver.NamedValue) error       { return nil }
func (answer) NumInput() int                                  { return -1 }
func (answer) Exec([]driver.Value) (driver.Result, error)     { return nil, errors.ErrUnsupported }
func (a answer) Query([]driver.Value) (driver.Rows, error)    { return &cursor{answer: a}, nil }

// cursor reads one answer.
type cursor struct {
	answer
	read int
}

func (*cursor) Columns() []string { return []string{"recovery", "sweeper", "resource_id"} }

func (c *cursor) Next(row []driver.Value) error {
	if c.read == len(c.rows) {
		return c.end
	}
	copy(row, c.rows[c.read])
	c.read++
	return nil
}
