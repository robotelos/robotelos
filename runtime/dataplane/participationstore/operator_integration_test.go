//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationstore

import (
	"context"
	"crypto/rand"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// labLease is the lease that the lab and the lease tests of the engine use.
const labLease = 6 * time.Second

const testReason = "the media server is gone for good"

// writeOff writes the activation "one" of the test call off the way an operator does: through its record, as the administrator.
func (w *world) writeOff() {
	w.t.Helper()
	w.exec(`INSERT INTO robotelos_participation_write_offs (account_id, call_id, generation, activation_id, operator_name, reason)
	        VALUES ($1, $2, $3, 'one', 'Jane Operator', $4)`, testKey.Account, testKey.Call, testKey.Generation, testReason)
}

func (w *world) records() (n int) {
	w.t.Helper()
	if err := w.admin.QueryRowContext(w.ctx, `SELECT count(*) FROM robotelos_participation_write_offs`).Scan(&n); err != nil {
		w.t.Fatal(err)
	}
	return n
}

// login makes a person's login in the group, with these attributes, and returns a pool on it and its name. A SET ROLE of the
// administrator would show the administrator as the login of the session.
func (w *world) login(group, attrs string) (*sql.DB, string) {
	w.t.Helper()
	u, name := w.loginURL(group, attrs)
	return pgtest.OpenDB(w.t, u, 4), name
}

// loginURL makes the login and returns the URL that connects as it.
func (w *world) loginURL(group, attrs string) (string, string) {
	w.t.Helper()
	name, password := "jane_op_"+strings.ToLower(rand.Text()), rand.Text()
	create := "CREATE ROLE " + name + " LOGIN " + attrs + " PASSWORD '" + password + "'"
	if group != "" {
		create += " IN ROLE " + group
	}
	w.exec(create)
	w.t.Cleanup(func() {
		// The database is dropped after this, so its objects can go with the role.
		for _, q := range []string{`DROP OWNED BY ` + name, `DROP ROLE ` + name} {
			if _, err := w.admin.ExecContext(context.WithoutCancel(w.ctx), q); err != nil {
				w.t.Errorf("%s: %v", q, err)
			}
		}
	})
	u, err := url.Parse(w.adminURL)
	if err != nil {
		w.t.Fatal(err)
	}
	u.User = url.UserPassword(name, password)
	return u.String(), name
}

func (w *world) operator() (*Operator, string) {
	w.t.Helper()
	db, name := w.login("robotelos_participation_operator", "NOSUPERUSER NOBYPASSRLS")
	o, err := NewOperator(db)
	if err != nil {
		w.t.Fatal(err)
	}
	return o, name
}

// closingCall is a call whose owner reserved an activation and closed it. The owner's lease runs.
func (w *world) closingCall(key Key, resource string) Ownership {
	w.t.Helper()
	own, _ := w.claim(key, "owner")
	r := testRequest("one")
	r.Resource = resource
	if _, _, err := w.store.Reserve(w.ctx, own, r); err != nil {
		w.t.Fatalf("reserve: %v", err)
	}
	if err := w.store.Close(w.ctx, own, "one"); err != nil {
		w.t.Fatalf("close: %v", err)
	}
	return own
}

func (w *world) state(key Key) (state string) {
	w.t.Helper()
	if err := w.admin.QueryRowContext(w.ctx, `SELECT state FROM robotelos_participations WHERE account_id = $1 AND call_id = $2 AND generation = $3`,
		key.Account, key.Call, key.Generation).Scan(&state); err != nil {
		w.t.Fatal(err)
	}
	return state
}

func request(key Key) WriteOff {
	return WriteOff{Key: key, ActivationID: "one", Operator: "Jane Operator", Reason: testReason}
}

func TestTheOperatorListsTheClosingActivationsOldestFirst(t *testing.T) {
	w := newWorld(t)
	o, _ := w.operator()
	for i, state := range []string{StateReserved, StateActive, StateEnded, StateWrittenOff, StateClosing, StateClosing} {
		w.plant("account-two", "asterisk", fmt.Sprintf("rbt-test-%d-%s", i, state), state)
	}
	w.closingCall(testKey, "rbt-test-held")
	got, err := o.Stuck(w.ctx, MostStuck)
	if err != nil || len(got) != 3 {
		t.Fatalf("stuck: %v, %v, want three closing activations", got, err)
	}
	if got[0].Key.Account != "account-two" || got[2].Key != testKey || !got[0].Created.Before(got[2].Created) {
		t.Errorf("the oldest comes first, in every account: %+v", got)
	}
	for _, e := range got[:2] {
		if e.State != StateClosing || e.Held || e.Provider != "asterisk" || e.Observed != Unknown || e.Now.Before(e.Changed) || e.Record != nil {
			t.Errorf("a planted entry: %+v", e)
		}
	}
	if e := got[2]; !e.Held || e.Resource != "rbt-test-held" || e.ActivationID != "one" || e.Operation != "" || e.Checks != 0 || !e.SettleAfter.IsZero() || e.Observed != None {
		t.Errorf("an entry whose owner holds the call: %+v", e)
	}
	w.endLease(testKey)
	if one, err := o.Stuck(w.ctx, 1); err != nil || len(one) != 1 || one[0].Key.Account != "account-two" {
		t.Fatalf("the limit: %v, %v", one, err)
	}
	if e, err := o.Find(w.ctx, testKey, "one"); err != nil || e.Held {
		t.Errorf("an owner whose lease ended holds nothing: %+v, %v", e, err)
	}
}

func TestTheOperatorFindsAnActivationThatHasNotEnded(t *testing.T) {
	w := newWorld(t)
	o, login := w.operator()
	w.closingCall(testKey, "rbt-test-one")
	e, err := o.Find(w.ctx, testKey, "one")
	if err != nil || e.State != StateClosing || e.Record != nil {
		t.Fatalf("find: %+v, %v", e, err)
	}
	if _, err := o.WriteOff(w.ctx, request(testKey)); err != nil {
		t.Fatal(err)
	}
	if e, err = o.Find(w.ctx, testKey, "one"); err != nil || e.State != StateWrittenOff || e.Record == nil ||
		e.Record.Operator != "Jane Operator" || e.Record.Reason != testReason || e.Record.Login != login || e.Record.At.IsZero() {
		t.Fatalf("a written-off activation comes with its record: %+v, %v", e, err)
	}
	w.plant("account-two", "asterisk", "rbt-test-ended", StateEnded)
	other := testKey
	other.Account = "account-nine"
	for name, c := range map[string]struct {
		key Key
		id  string
	}{"another activation": {testKey, "two"}, "another account": {other, "one"}} {
		if got, err := o.Find(w.ctx, c.key, c.id); !errors.Is(err, ErrNotFound) || got.ActivationID != "" {
			t.Errorf("%s: %+v, %v, want ErrNotFound", name, got, err)
		}
	}
	var endedKey Key
	if err := w.admin.QueryRowContext(w.ctx, `SELECT account_id, call_id, generation FROM robotelos_participations WHERE state = 'ended'`).
		Scan(&endedKey.Account, &endedKey.Call, &endedKey.Generation); err != nil {
		t.Fatal(err)
	}
	if _, err := o.Find(w.ctx, endedKey, "one"); !errors.Is(err, ErrNotFound) {
		t.Errorf("an ended activation: %v, want ErrNotFound", err)
	}
}

func TestTheRecordWritesTheActivationOffAndNamesTheLogin(t *testing.T) {
	w := newWorld(t)
	o, login := w.operator()
	w.closingCall(testKey, "rbt-test-one")
	before := time.Now()
	rec, err := o.WriteOff(w.ctx, request(testKey))
	if err != nil || rec.Already || rec.Operator != "Jane Operator" || rec.Reason != testReason || rec.Login != login ||
		rec.At.Before(before.Add(-time.Minute)) || rec.At.After(time.Now().Add(time.Minute)) {
		t.Fatalf("write off: %+v, %v", rec, err)
	}
	if w.state(testKey) != StateWrittenOff || w.records() != 1 {
		t.Fatalf("state %s, %d records: the record and the write-off come together", w.state(testKey), w.records())
	}
	if a := w.receipt("one"); a.State != StateWrittenOff {
		t.Errorf("the controller sees %+v", a)
	}
	// A repeat, also under another name, is the first record. Nothing is written again.
	again := request(testKey)
	again.Operator, again.Reason = "John Operator", "another reason"
	if second, err := o.WriteOff(w.ctx, again); err != nil || !second.Already || second.Operator != "Jane Operator" || second.Reason != testReason || second.At != rec.At {
		t.Fatalf("a repeat: %+v, %v, want the first record", second, err)
	}
	if w.records() != 1 {
		t.Errorf("%d records", w.records())
	}
}

func TestOnlyAClosingActivationWhoseSettleTimeHasPassedIsWrittenOff(t *testing.T) {
	w := newWorld(t)
	o, _ := w.operator()
	own, _ := w.claim(testKey, "a")
	w.reserve(own, "one")
	if _, err := o.WriteOff(w.ctx, request(testKey)); !errors.Is(err, ErrRefused) {
		t.Fatalf("a reserved activation: %v, want ErrRefused", err)
	}
	w.begins(own, "create")
	w.closes(own)
	if _, err := o.WriteOff(w.ctx, request(testKey)); !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), "settle_after") {
		t.Fatalf("a create that can still arrive: %v, want ErrRefused for the settle time", err)
	}
	if w.records() != 0 || w.state(testKey) != StateClosing {
		t.Fatalf("a refused write-off left %d records and the state %s", w.records(), w.state(testKey))
	}
	w.setBack(`UPDATE robotelos_participations SET settle_after = clock_timestamp()`)
	if _, err := o.WriteOff(w.ctx, request(testKey)); err != nil {
		t.Fatalf("after the settle time: %v", err)
	}
	missing := testKey
	missing.Call = "call-0000000000-gone"
	if _, err := o.WriteOff(w.ctx, request(missing)); !errors.Is(err, ErrNotFound) {
		t.Errorf("an activation that does not exist: %v, want ErrNotFound", err)
	}
	w.plant("account-two", "asterisk", "rbt-test-ended", StateEnded)
	var ended Key
	if err := w.admin.QueryRowContext(w.ctx, `SELECT account_id, call_id, generation FROM robotelos_participations WHERE state = 'ended'`).
		Scan(&ended.Account, &ended.Call, &ended.Generation); err != nil {
		t.Fatal(err)
	}
	if _, err := o.WriteOff(w.ctx, request(ended)); !errors.Is(err, ErrRefused) {
		t.Errorf("an ended activation: %v, want ErrRefused", err)
	}
	if w.records() != 1 {
		t.Errorf("%d records, want only the one of the first write-off", w.records())
	}
}

// Row-level security shows another login no rows and no error. "Nothing is stuck" would be a lie.
func TestALoginThatIsNoOperatorGetsAnErrorAndNeverAnEmptyList(t *testing.T) {
	w := newWorld(t)
	w.closingCall(testKey, "rbt-test-one")
	pool := func(db *sql.DB, _ string) *sql.DB { return db }
	// One person or process, one job: a member of the controller role as well is refused, also when it does not inherit the role.
	asController, asControllerName := w.login("robotelos_participation_operator", "NOSUPERUSER NOBYPASSRLS")
	w.exec("GRANT robotelos_participation TO " + asControllerName + " WITH INHERIT FALSE")
	// It works as the plain role of the operators, but the login of the session is a controller too.
	bothURL, _ := w.loginURL("robotelos_participation_operator, robotelos_participation", "NOSUPERUSER NOBYPASSRLS")
	behindARole := pgtest.OpenDB(t, pgtest.WithParams(t, bothURL, "options", "-c role=robotelos_participation_operator"), 2)
	for name, db := range map[string]*sql.DB{
		"the controller":                    pool(w.login("robotelos_participation", "NOSUPERUSER NOBYPASSRLS")),
		"the sweeper":                       pool(w.login("robotelos_participation_sweeper", "NOSUPERUSER NOBYPASSRLS")),
		"an operator that is a controller":  pool(w.login("robotelos_participation_operator, robotelos_participation", "NOSUPERUSER NOBYPASSRLS")),
		"a controller without inheritance":  asController,
		"a controller behind the role":      behindARole,
		"a login of no group":               pool(w.login("", "NOSUPERUSER NOBYPASSRLS")),
		"a superuser in the group":          pool(w.login("robotelos_participation_operator", "SUPERUSER")),
		"one that bypasses the RLS":         pool(w.login("robotelos_participation_operator", "NOSUPERUSER BYPASSRLS")),
		"the administrator":                 w.admin,
		"the administrator as the operator": pgtest.OpenDB(t, pgtest.WithParams(t, w.adminURL, "options", "-c role=robotelos_participation_operator"), 2),
	} {
		o, err := NewOperator(db)
		if err != nil {
			t.Fatal(err)
		}
		list, err := o.Stuck(w.ctx, 10)
		_, findErr := o.Find(w.ctx, testKey, "one")
		_, writeErr := o.WriteOff(w.ctx, request(testKey))
		if list != nil || !errors.Is(err, ErrRefused) || !errors.Is(findErr, ErrRefused) || !errors.Is(writeErr, ErrRefused) {
			t.Errorf("%s: %v, %v, %v, %v, want ErrRefused three times", name, list, err, findErr, writeErr)
		}
	}
	if w.records() != 0 || w.state(testKey) != StateClosing {
		t.Errorf("a refused login wrote %d records, the state is %s", w.records(), w.state(testKey))
	}
}

// A read copy can be behind the primary. The test database is no copy, so pg_is_in_recovery of this database alone is replaced.
func TestTheOperatorRefusesAReadCopy(t *testing.T) {
	w := newWorld(t)
	o, _ := w.operator()
	w.exec(`CREATE OR REPLACE FUNCTION pg_catalog.pg_is_in_recovery() RETURNS boolean LANGUAGE sql AS 'SELECT true'`)
	if list, err := o.Stuck(w.ctx, 10); list != nil || !errors.Is(err, ErrRefused) {
		t.Fatalf("a read copy: %v, %v, want ErrRefused", list, err)
	}
}

// The record holds the row of the activation for as long as its transaction lives. An operator that freezes there does not hold
// the controller for longer than the limit, and neither the record nor the write-off remains.
func TestAFrozenOperatorDoesNotHoldTheControllerLongerThanTheLimit(t *testing.T) {
	if 2*operatorLimit >= labLease {
		t.Fatalf("the limit %v is not below half of the lab lease %v", operatorLimit, labLease)
	}
	w := newWorld(t)
	own := w.closingCall(testKey, "rbt-test-one")
	release := make(chan struct{})
	free := sync.OnceFunc(func() { close(release) })
	t.Cleanup(free)
	loginURL, login := w.loginURL("robotelos_participation_operator", "NOSUPERUSER NOBYPASSRLS")
	o, err := NewOperator(openHooked(t, hooked{inner: connector(t, loginURL), hook: func(event string) error {
		if event == "commit" {
			<-release
		}
		return nil
	}}))
	if err != nil {
		t.Fatal(err)
	}
	written := w.start(func() error { _, err := o.WriteOff(w.ctx, request(testKey)); return err })
	wait := func(what, query string) { // until the login's session is in this state
		w.t.Helper()
		var n int
		deadline := time.Now().Add(30 * time.Second)
		for ; n == 0 && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			if err := w.admin.QueryRowContext(w.ctx, query, login).Scan(&n); err != nil {
				t.Fatal(err)
			}
		}
		if n == 0 {
			t.Fatalf("%s never happened", what)
		}
	}
	wait("the freeze", `SELECT count(*) FROM pg_stat_activity WHERE usename = $1 AND state = 'idle in transaction'`)
	start := time.Now()
	if err := w.store.EndUnused(w.ctx, own, "one"); err != nil {
		t.Fatalf("the controller: %v", err)
	}
	if took := time.Since(start); took > 3*operatorLimit+time.Second {
		t.Errorf("the controller waited %v for a frozen operator, the limit is %v", took, operatorLimit)
	}
	free() // the commit of the frozen session is sent only now, to a session that PostgreSQL ended
	if err := <-written; err == nil {
		t.Error("the frozen write-off reports success")
	}
	if w.records() != 0 || w.state(testKey) != StateEnded {
		t.Errorf("%d records, state %s: the frozen operator left something", w.records(), w.state(testKey))
	}
}

// A write-off waits for the lock of an activation that another session holds, and then finds it in another state.
func TestAWriteOffBesideAnEndIsRefused(t *testing.T) {
	w := newWorld(t)
	o, _ := w.operator()
	w.closingCall(testKey, "rbt-test-one")
	end := w.begin()
	end.exec(`UPDATE robotelos_participations SET state = 'ended', ended_at = clock_timestamp()`)
	done := w.start(func() error { _, err := o.WriteOff(w.ctx, request(testKey)); return err })
	w.waitsFor("the write-off behind the end", end.pid)
	end.commit()
	if err := <-done; !errors.Is(err, ErrRefused) {
		t.Fatalf("a write-off of an activation that has ended: %v, want ErrRefused", err)
	}
	if w.records() != 0 || w.state(testKey) != StateEnded {
		t.Errorf("%d records, state %s", w.records(), w.state(testKey))
	}
}

// Two operators write the same activation off: one record, and the second one reads it.
func TestTwoWriteOffsLeaveOneRecord(t *testing.T) {
	w := newWorld(t)
	o, _ := w.operator()
	w.closingCall(testKey, "rbt-test-one")
	first := w.begin()
	first.exec(`INSERT INTO robotelos_participation_write_offs (account_id, call_id, generation, activation_id, operator_name, reason)
	            VALUES ($1, $2, $3, 'one', 'John Operator', 'first')`, testKey.Account, testKey.Call, testKey.Generation)
	second := make(chan Record, 1)
	done := w.start(func() error {
		rec, err := o.WriteOff(w.ctx, request(testKey))
		second <- rec
		return err
	})
	w.waitsFor("the second write-off behind the first", first.pid)
	first.commit()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if rec := <-second; !rec.Already || rec.Operator != "John Operator" || w.records() != 1 {
		t.Fatalf("the second got %+v, %d records", rec, w.records())
	}
}

func TestACanceledContextWritesNothing(t *testing.T) {
	w := newWorld(t)
	o, _ := w.operator()
	w.closingCall(testKey, "rbt-test-one")
	ctx, cancel := context.WithCancel(w.ctx)
	cancel()
	if _, err := o.WriteOff(ctx, request(testKey)); !errors.Is(err, context.Canceled) {
		t.Fatalf("a canceled write-off: %v", err)
	}
	if list, err := o.Stuck(ctx, 1); list != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("a canceled list: %v, %v", list, err)
	}
	if w.records() != 0 || w.state(testKey) != StateClosing {
		t.Errorf("%d records, state %s", w.records(), w.state(testKey))
	}
}

// Each statement of a transaction can fail, and then the call fails: never with an empty list or a half record.
func TestEveryFailureOfTheDatabaseIsAnError(t *testing.T) {
	w := newWorld(t)
	w.closingCall(testKey, "rbt-test-one")
	for name, run := range map[string]func(o *Operator) (bool, error){
		"stuck": func(o *Operator) (bool, error) { l, err := o.Stuck(w.ctx, 5); return l != nil, err },
		"find": func(o *Operator) (bool, error) {
			e, err := o.Find(w.ctx, testKey, "one")
			return e.ActivationID != "", err
		},
		"write off": func(o *Operator) (bool, error) {
			r, err := o.WriteOff(w.ctx, request(testKey))
			return r != (Record{}), err
		},
		"repeat": func(o *Operator) (bool, error) {
			r, err := o.WriteOff(w.ctx, request(testKey))
			return r != (Record{}), err
		},
	} {
		reset := func() {
			w.exec(`DELETE FROM robotelos_participation_write_offs`) // the administrator may; nobody else does
			w.setBack(`UPDATE robotelos_participations SET state = 'closing'`)
			if name == "repeat" {
				w.writeOff()
			}
		}
		reset()
		loginURL, _ := w.loginURL("robotelos_participation_operator", "NOSUPERUSER NOBYPASSRLS")
		var events atomic.Int64
		count, err := NewOperator(openHooked(t, hooked{inner: connector(t, loginURL), hook: func(string) error { events.Add(1); return nil }}))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := run(count); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, mode := range []error{errInjected, errGarble} {
			for at := range int(events.Load()) {
				reset()
				var n int
				faulty, err := NewOperator(openHooked(t, hooked{inner: connector(t, loginURL), hook: func(string) error {
					n++
					if n-1 == at {
						return mode
					}
					return nil
				}}))
				if err != nil {
					t.Fatal(err)
				}
				answered, err := run(faulty)
				if errors.Is(mode, errInjected) && (err == nil || !errors.Is(err, errInjected) || answered) {
					t.Errorf("%s, failure at statement %d: %v, answered %v", name, at, err, answered)
				}
				// Only the answer to COMMIT leaves the outcome open, and only for a write-off.
				wantUnknown := errors.Is(mode, errInjected) && (name == "write off" || name == "repeat") && at == int(events.Load())-1
				if errors.Is(err, ErrUnknown) != wantUnknown {
					t.Errorf("%s, failure at statement %d of %d: ErrUnknown is not %v: %v", name, at, events.Load(), wantUnknown, err)
				}
				if err != nil && answered {
					t.Errorf("%s, garbled at %d: an answer with an error", name, at)
				}
				if name != "repeat" && w.records() != 0 && err != nil {
					t.Errorf("%s, at %d: a failed write-off left a record", name, at)
				}
			}
		}
	}
}

var (
	errInjected = errors.New("the database failed")
	errGarble   = errors.New("garble the answer")
)

// hooked is a connector whose connections tell the hook about every transaction and statement, and fail or garble one of them.
type hooked struct {
	inner driver.Connector
	hook  func(event string) error
}

// connector connects to the database at url.
func connector(t *testing.T, url string) driver.Connector {
	t.Helper()
	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	return stdlib.GetConnector(*cfg)
}

func (h hooked) Connect(ctx context.Context) (driver.Conn, error) {
	c, err := h.inner.Connect(ctx)
	if err != nil {
		return nil, err //nolint:wrapcheck // a driver passes it on as it is
	}
	return &hookedConn{Conn: c, h: h}, nil
}
func (h hooked) Driver() driver.Driver { return h.inner.Driver() }

type hookedConn struct {
	driver.Conn
	h hooked
}

func (c *hookedConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if err := c.h.hook("begin"); err != nil {
		return nil, err
	}
	tx, err := c.Conn.(driver.ConnBeginTx).BeginTx(ctx, opts)
	return hookedTx{Tx: tx, h: c.h}, err //nolint:wrapcheck // a driver passes it on as it is
}

func (c *hookedConn) QueryContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Rows, error) {
	garble := false
	if err := c.h.hook("query"); errors.Is(err, errGarble) {
		garble = true
	} else if err != nil {
		return nil, err
	}
	rows, err := c.Conn.(driver.QueryerContext).QueryContext(ctx, q, args)
	if garble && err == nil {
		return garbled{rows}, nil
	}
	return rows, err //nolint:wrapcheck // a driver passes it on as it is
}

func (c *hookedConn) ExecContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Result, error) {
	if err := c.h.hook("exec"); err != nil && !errors.Is(err, errGarble) {
		return nil, err
	}
	return c.Conn.(driver.ExecerContext).ExecContext(ctx, q, args) //nolint:wrapcheck // a driver passes it on as it is
}

func (c *hookedConn) CheckNamedValue(v *driver.NamedValue) error {
	return c.Conn.(driver.NamedValueChecker).CheckNamedValue(v) //nolint:wrapcheck // a driver passes it on as it is
}

func (c *hookedConn) ResetSession(ctx context.Context) error {
	return c.Conn.(driver.SessionResetter).ResetSession(ctx) //nolint:wrapcheck // a driver passes it on as it is
}

type hookedTx struct {
	driver.Tx
	h hooked
}

func (t hookedTx) Commit() error {
	if err := t.h.hook("commit"); err != nil && !errors.Is(err, errGarble) {
		_ = t.Rollback()
		return err
	}
	return t.Tx.Commit() //nolint:wrapcheck // a driver passes it on as it is
}

// garbled gives a value that no column of the answer can be read from.
type garbled struct{ driver.Rows }

func (g garbled) Next(dest []driver.Value) error {
	err := g.Rows.Next(dest)
	if err == nil {
		dest[0] = struct{}{}
	}
	return err //nolint:wrapcheck // a driver passes it on as it is
}

// openHooked opens a pool that is closed with the test.
func openHooked(t *testing.T, h hooked) *sql.DB {
	t.Helper()
	db := sql.OpenDB(h)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// The list is ordered by the time of the change to closing and not by the time of the request, and shows that time.
func TestTheOperatorListsByTheTimeThatTheActivationBeganToClose(t *testing.T) {
	w := newWorld(t)
	o, _ := w.operator()
	for resource, ago := range map[string][2]time.Duration{
		"rbt-test-recent":  {time.Minute, 5 * time.Hour}, // the oldest request, but it began to close a minute ago
		"rbt-test-middle":  {30 * time.Minute, time.Hour},
		"rbt-test-no-time": {0, 2 * time.Hour}, // from before the column: it counts from its request
	} {
		w.plant("account-one", "asterisk", resource, StateClosing)
		w.timesOf(resource, ago[0], ago[1])
	}
	w.plant("account-one", "asterisk", "rbt-test-active", StateActive)
	got, err := o.Stuck(w.ctx, MostStuck)
	if err != nil || len(got) != 3 {
		t.Fatalf("stuck: %+v, %v", got, err)
	}
	order := []string{got[0].Resource, got[1].Resource, got[2].Resource}
	if want := []string{"rbt-test-no-time", "rbt-test-middle", "rbt-test-recent"}; strings.Join(order, ",") != strings.Join(want, ",") {
		t.Fatalf("the order is %q, want %q", order, want)
	}
	for i, want := range []time.Duration{2 * time.Hour, 30 * time.Minute, time.Minute} {
		if age := got[i].Now.Sub(got[i].Closing); age < want || age > want+time.Minute {
			t.Errorf("%s: closing for %v, want about %v", got[i].Resource, age, want)
		}
	}
	// Find says the same, and an activation that never closed has no such time.
	if e, err := o.Find(w.ctx, Key{Account: "account-one", Call: callOf(w, "rbt-test-active"), Generation: 1}, "one"); err != nil || !e.Closing.IsZero() {
		t.Errorf("an active activation: %+v, %v, want no closing time", e, err)
	}
}

func callOf(w *world, resource string) (call string) {
	w.t.Helper()
	if err := w.admin.QueryRowContext(w.ctx, `SELECT call_id FROM robotelos_participations WHERE resource_id = $1`, resource).Scan(&call); err != nil {
		w.t.Fatal(err)
	}
	return call
}
