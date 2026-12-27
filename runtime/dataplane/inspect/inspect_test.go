// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package inspect_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/inspect"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/obstest"
)

// A minimal SQL driver that answers the questions of the reader from a table of canned rows, so
// that the arithmetic of the counts is tested without a database. The queries and the row level
// security are tested against PostgreSQL in inspect_integration_test.go.
type fakeDB struct {
	byTable map[string][][2]any // a table name -> (status, count) rows
	remind  int
	// working is the answer to the count of the work under way.
	working int
	// approvals are the rows of the waits of kind APPROVAL, revisions the number of plan revisions
	// and ops the (capability, state, count) rows of the operations.
	approvals [][2]any
	revisions int
	ops       [][3]any
	failOn    string // a table or "reminders" whose query fails
	// notMember says that the caller has no joined membership in the conversation.
	notMember   bool
	account     atomic.Value
	participant atomic.Value
	queries     atomic.Int32
}

type fakeDriver struct{ db *fakeDB }

func (d fakeDriver) Open(string) (driver.Conn, error) { return &fakeConn{d.db}, nil }

type fakeConn struct{ db *fakeDB }

func (c *fakeConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("not used") }
func (c *fakeConn) Close() error                        { return nil }
func (c *fakeConn) Begin() (driver.Tx, error)           { return fakeTx{}, nil }
func (c *fakeConn) BeginTx(context.Context, driver.TxOptions) (driver.Tx, error) {
	return fakeTx{}, nil
}

type fakeTx struct{}

func (fakeTx) Commit() error   { return nil }
func (fakeTx) Rollback() error { return nil }

func (c *fakeConn) ExecContext(_ context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if strings.Contains(query, "set_config") {
		c.db.account.Store(args[0].Value)
	}
	return driver.RowsAffected(0), nil
}

func (c *fakeConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.db.queries.Add(1)
	if strings.Contains(query, "robotelos_conversation_members") {
		c.db.participant.Store(args[1].Value)
		return &fakeRows{cols: []string{"exists"}, rows: [][]driver.Value{{!c.db.notMember}}}, nil
	}
	if strings.Contains(query, "robotelos_reminders") {
		if c.db.failOn == "reminders" {
			return nil, errors.New("boom")
		}
		return &fakeRows{cols: []string{"count"}, rows: [][]driver.Value{{int64(c.db.remind)}}}, nil
	}
	if c.db.failOn != "" && strings.Contains(query, "FROM "+c.db.failOn+" ") {
		return nil, errors.New("boom")
	}
	if strings.Contains(query, "robotelos_agent_turns") {
		return &fakeRows{cols: []string{"count"}, rows: [][]driver.Value{{int64(c.db.working)}}}, nil
	}
	if strings.Contains(query, "row_number()") {
		return &fakeRows{cols: []string{"rank", "status"}}, nil
	}
	switch {
	case strings.Contains(query, "robotelos_engine_operations"):
		out := make([][]driver.Value, len(c.db.ops))
		for i, r := range c.db.ops {
			out[i] = []driver.Value{r[0], r[1], int64(r[2].(int))}
		}
		return &fakeRows{cols: []string{"capability", "state", "count"}, rows: out}, nil
	case strings.Contains(query, "plan_revision"):
		return &fakeRows{cols: []string{"count"}, rows: [][]driver.Value{{int64(c.db.revisions)}}}, nil
	case strings.Contains(query, "kind = 'APPROVAL'"):
		out := make([][]driver.Value, len(c.db.approvals))
		for i, r := range c.db.approvals {
			out[i] = []driver.Value{r[0], int64(r[1].(int))}
		}
		return &fakeRows{cols: []string{"status", "count"}, rows: out}, nil
	}
	for table, rows := range c.db.byTable {
		if strings.Contains(query, "FROM "+table+" ") {
			out := make([][]driver.Value, len(rows))
			for i, r := range rows {
				out[i] = []driver.Value{r[0], int64(r[1].(int))}
			}
			return &fakeRows{cols: []string{"status", "count"}, rows: out}, nil
		}
	}
	return &fakeRows{cols: []string{"status", "count"}}, nil
}

type fakeRows struct {
	cols []string
	rows [][]driver.Value
	i    int
}

func (r *fakeRows) Columns() []string { return r.cols }
func (r *fakeRows) Close() error      { return nil }
func (r *fakeRows) Next(dest []driver.Value) error {
	if r.i >= len(r.rows) {
		return io.EOF
	}
	copy(dest, r.rows[r.i])
	r.i++
	return nil
}

var registered atomic.Int32

// me is a caller who is a joined member of the conversation, unless the fake says otherwise.
var me = inspect.Caller{Account: "acct_1", Participant: "par_1"}

func open(t *testing.T, db *fakeDB) *sql.DB {
	t.Helper()
	name := "inspectfake" + strconv.Itoa(int(registered.Add(1)))
	sql.Register(name, fakeDriver{db})
	conn, err := sql.Open(name, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func TestEveryKeyIsReportedAndAMissingStatusCountsAsZero(t *testing.T) {
	db := &fakeDB{
		byTable: map[string][][2]any{
			"robotelos_engine_runs": {{"COMPLETED", 2}, {"CANCELLED", 1}},
			"robotelos_goals":       {{"ACHIEVED", 1}, {"ABANDONED", 1}, {"FAILED", 3}, {"SUSPENDED", 2}, {"BLOCKED", 1}}, // FAILED is not reported: it counts in the total only
		},
		remind:  2,
		working: 4,
	}
	got, err := inspect.Reader{DB: open(t, db)}.Conversation(context.Background(), me, "conv_a")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{
		"runs": 3, "runs_running": 0, "runs_completed": 2, "runs_paused": 0, "runs_cancelled": 1,
		"goals": 8, "goals_proposed": 0, "goals_active": 0, "goals_blocked": 1, "goals_suspended": 2, "goals_achieved": 1, "goals_abandoned": 1,
		"reminders": 2, "waits_open": 0, "waits_resolved": 0, "waits_cancelled": 0, "commands_applied": 0, "commands_rejected": 0,
		"waits_approval": 0, "waits_approval_open": 0, "waits_approval_resolved": 0, "waits_approval_cancelled": 0, "plan_revisions": 0,
		"waits_input_open": 0, "waits_input_resolved": 0, "waits_input_cancelled": 0,
		"runs_working": 4,
	}
	if len(got) != len(want) {
		t.Errorf("%v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %d, want %d", k, got[k], v)
		}
	}
	if acct, _ := db.account.Load().(string); acct != "acct_1" {
		t.Errorf("the read is bound to the account of the caller before anything is counted: %q", acct)
	}
	if par, _ := db.participant.Load().(string); par != "par_1" {
		t.Errorf("the membership asked for is the one of the caller: %q", par)
	}
}

func TestAFailureOfTheDatabaseIsAnErrorAndNeverHalfAnAnswer(t *testing.T) {
	for _, fail := range []string{"robotelos_engine_runs", "robotelos_goals", "robotelos_engine_waits", "robotelos_engine_commands", "reminders"} {
		db := &fakeDB{byTable: map[string][][2]any{}, failOn: fail}
		if got, err := (inspect.Reader{DB: open(t, db)}).Conversation(context.Background(), me, "c"); err == nil || got != nil {
			t.Errorf("%s: %v %v", fail, got, err)
		}
	}
}

func TestTheHandlerRefusesTheCallerWhoIsNotKnownAndSaysNothingOfTheDatabaseWhenItFails(t *testing.T) {
	ok := &fakeDB{byTable: map[string][][2]any{"robotelos_goals": {{"ACTIVE", 1}}}}
	authn := func(r *http.Request) (inspect.Caller, bool) {
		return inspect.Caller{Account: "acct", Participant: "par_1"}, r.Header.Get("Authorization") == "Bearer t"
	}
	h := inspect.Handler(inspect.Reader{DB: open(t, ok)}, authn)
	serve := func(h http.Handler, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/x", http.NoBody)
		req.SetPathValue("id", "conv_a")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	if rec := serve(h, "t"); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"goals_active":1`) || rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	if rec := serve(h, ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("%d", rec.Code)
	}
	empty := inspect.Handler(inspect.Reader{DB: open(t, ok)}, func(*http.Request) (inspect.Caller, bool) { return inspect.Caller{Participant: "par_1"}, true })
	if rec := serve(empty, "t"); rec.Code != http.StatusUnauthorized {
		t.Errorf("a caller without an account is not known: %d", rec.Code)
	}
	nobody := inspect.Handler(inspect.Reader{DB: open(t, ok)}, func(*http.Request) (inspect.Caller, bool) { return inspect.Caller{Account: "acct"}, true })
	if rec := serve(nobody, "t"); rec.Code != http.StatusUnauthorized {
		t.Errorf("a caller without a participant is not known: %d", rec.Code)
	}
	broken := inspect.Handler(inspect.Reader{DB: open(t, &fakeDB{failOn: "robotelos_goals", byTable: map[string][][2]any{}})}, authn)
	rec := serve(broken, "t")
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "boom") {
		t.Errorf("the reason of a failure stays in the server: %d %s", rec.Code, rec.Body)
	}
}

func TestEveryRequestOfTheInspectionIsCountedByItsResultAndNeverByWhoOrWhat(t *testing.T) {
	o := obstest.New(t)
	ok := &fakeDB{byTable: map[string][][2]any{"robotelos_goals": {{"ACTIVE", 1}}}}
	authn := func(r *http.Request) (inspect.Caller, bool) {
		return inspect.Caller{Account: "acct", Participant: "par_1"}, r.Header.Get("Authorization") == "Bearer t"
	}
	good := inspect.Handler(inspect.Reader{DB: open(t, ok), Telemetry: o.Providers}, authn)
	bad := inspect.Handler(inspect.Reader{DB: open(t, &fakeDB{failOn: "robotelos_goals", byTable: map[string][][2]any{}}), Telemetry: o.Providers}, authn)
	do := func(h http.Handler, token string) {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/x", http.NoBody)
		req.SetPathValue("id", "conv_secret_id")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		h.ServeHTTP(httptest.NewRecorder(), req)
	}
	stranger := inspect.Handler(inspect.Reader{DB: open(t, &fakeDB{notMember: true}), Telemetry: o.Providers}, authn)
	do(good, "t")
	do(good, "t")
	do(good, "")
	do(bad, "t")
	do(stranger, "t")

	if n := o.Count("robotelos.inspect.requests", "robotelos.result", "ok"); n != 2 {
		t.Errorf("ok: %d", n)
	}
	if n := o.Count("robotelos.inspect.requests", "robotelos.result", "unauthorized"); n != 1 {
		t.Errorf("unauthorized: %d", n)
	}
	if n := o.Count("robotelos.inspect.requests", "robotelos.result", "error"); n != 1 {
		t.Errorf("error: %d", n)
	}
	if n := o.Count("robotelos.inspect.requests", "robotelos.result", "not_found"); n != 1 {
		t.Errorf("not_found: %d", n)
	}
	if bad := o.UnboundedMetricAttributes(); len(bad) != 0 {
		t.Errorf("%v", bad)
	}
	if leaks := o.Leaks("conv_secret_id", "acct"); len(leaks) != 0 {
		t.Errorf("neither the conversation nor the account is a metric attribute: %v", leaks)
	}
}

func TestApprovalsRevisionsAndOperationsAreCounted(t *testing.T) {
	db := &fakeDB{
		approvals: [][2]any{{"CANCELLED", 1}},
		revisions: 1,
		ops:       [][3]any{{"test.walk", "SUCCEEDED", 1}, {"test.ride", "UNKNOWN", 2}, {"reminder.create", "SUCCEEDED", 4}},
	}
	got, err := inspect.Reader{DB: open(t, db), Capabilities: []string{"test.ride", "test.walk"}}.Conversation(context.Background(), me, "conv_a")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{
		"waits_approval_open": 0, "waits_approval_resolved": 0, "waits_approval_cancelled": 1,
		"plan_revisions":                       1,
		"operations_test_ride_succeeded":       0,
		"operations_test_ride_unknown":         2,
		"operations_test_walk_succeeded":       1,
		"operations_test_walk_failed":          0,
		"operations_reminder_create_succeeded": 4, // a capability that was not named is reported when it has rows
	}
	for k, v := range want {
		if n, ok := got[k]; !ok || n != v {
			t.Errorf("%s = %d (present %v), want %d", k, n, ok, v)
		}
	}
	for _, c := range []string{"test_ride", "test_walk"} {
		for _, st := range []string{"authorized", "dispatching", "succeeded", "failed", "unknown", "cancelled"} {
			if _, ok := got["operations_"+c+"_"+st]; !ok {
				t.Errorf("operations_%s_%s is always reported for a named capability", c, st)
			}
		}
	}
}

func TestAFailingCountOfOperationsIsAnError(t *testing.T) {
	db := &fakeDB{failOn: "robotelos_engine_operations"}
	if _, err := (inspect.Reader{DB: open(t, db)}).Conversation(context.Background(), me, "c"); err == nil {
		t.Error("a count that cannot be made is not reported as zero")
	}
}

// A caller of the account who has not joined the conversation is told that it does not exist, and
// nothing of it is counted: not even zeros, which a test would take for "nothing happened".
func TestACallerWhoIsNotAMemberIsToldTheConversationDoesNotExistAndNothingIsCounted(t *testing.T) {
	db := &fakeDB{notMember: true, byTable: map[string][][2]any{"robotelos_goals": {{"ACTIVE", 1}}}}
	got, err := inspect.Reader{DB: open(t, db)}.Conversation(context.Background(), me, "conv_a")
	if !errors.Is(err, inspect.ErrNotFound) || got != nil {
		t.Fatalf("%v %v", got, err)
	}
	if n := db.queries.Load(); n != 1 {
		t.Errorf("only the membership is asked, then nothing: %d queries", n)
	}
	// A caller without a participant id is never a member: refused before the database is asked.
	db = &fakeDB{}
	if got, err := (inspect.Reader{DB: open(t, db)}).Conversation(context.Background(), inspect.Caller{Account: "acct_1"}, "conv_a"); !errors.Is(err, inspect.ErrNotFound) || got != nil {
		t.Errorf("no participant: %v %v", got, err)
	}
	if n := db.queries.Load(); n != 0 {
		t.Errorf("no participant asks nothing: %d queries", n)
	}

	authn := func(*http.Request) (inspect.Caller, bool) { return me, true }
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/x", http.NoBody)
	req.SetPathValue("id", "conv_a")
	rec := httptest.NewRecorder()
	inspect.Handler(inspect.Reader{DB: open(t, &fakeDB{notMember: true})}, authn).ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "counts") || strings.Contains(rec.Body.String(), "conv_a") {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}
