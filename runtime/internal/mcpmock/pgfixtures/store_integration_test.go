//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package pgfixtures

// The Store against PostgreSQL with the control chain migrated, as a login that is a member of robotelos_mcpmock,
// served by mcpmock.FixtureHandler over HTTP and called with a real MCP client.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/robotelos/robotelos/internal/repo"
	"github.com/robotelos/robotelos/runtime/internal/mcpmock"
	"github.com/robotelos/robotelos/runtime/internal/migrate"
	"github.com/robotelos/robotelos/runtime/internal/pgtest"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Run(m)) }

const (
	accountA = "00000000-0000-0000-0000-0000000000b1"
	accountB = "00000000-0000-0000-0000-0000000000b2"
)

type mockDB struct {
	admin    *pgxpool.Pool
	loginURL string
}

// newMockDB migrates the control chain into a private schema, seeds two accounts with fixtures and an event, and
// creates a login that is a member of robotelos_mcpmock.
func newMockDB(t *testing.T) mockDB {
	t.Helper()
	adminURL := pgtest.EmptySchema(t, pgtest.BaseURL(t))
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	migrations, err := migrate.LoadDir(repo.Path(t, "db", "control", "migrations"))
	if err != nil {
		t.Fatal(err)
	}
	if err := migrate.Apply(ctx, pgtest.OpenDB(t, adminURL, 2), migrations); err != nil {
		t.Fatalf("apply the control migrations: %v", err)
	}
	admin, err := pgxpool.New(t.Context(), adminURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	if _, err := admin.Exec(ctx, `
		INSERT INTO robotelos_users (user_id, email) VALUES
		 ('00000000-0000-0000-0000-0000000000a1', 'mock-a@example.test'),
		 ('00000000-0000-0000-0000-0000000000a2', 'mock-b@example.test');
		INSERT INTO accounts (id, primary_owner_user_id, name, slug, is_personal_account) VALUES
		 ('`+accountA+`', '00000000-0000-0000-0000-0000000000a1', 'Mock A', 'mock-a', false),
		 ('`+accountB+`', '00000000-0000-0000-0000-0000000000a2', 'Mock B', 'mock-b', false);
		INSERT INTO mcp_mock_fixtures (account_id, name, tool, input, behavior, result_text, is_error, position) VALUES
		 ('`+accountA+`', 'order', 'get_order', '{"id": 1}', 'result', 'order 1', false, 0),
		 ('`+accountA+`', 'order later', 'get_order', '{"id": 1}', 'result', 'never', false, 1),
		 ('`+accountA+`', 'status', 'get_status', '{}', 'result', 'open', false, 0),
		 ('`+accountA+`', 'cancel', 'cancel_order', '{}', 'result', 'cancelled', false, 0),
		 ('`+accountA+`', 'deny', 'delete_all', '{}', 'refusal', 'not allowed', false, 0),
		 ('`+accountA+`', 'pay', 'pay', '{"amount": 5}', 'lost_answer', 'paid', false, 0),
		 ('`+accountB+`', 'other order', 'get_order', '{"id": 1}', 'result', 'other order 1', false, 0);
		INSERT INTO mcp_mock_events (account_id, name, tool, input, after_calls, flips, to_behavior, to_text) VALUES
		 ('`+accountA+`', 'cancel closes', 'cancel_order', NULL, 2, 'get_status', 'result', 'closed');`); err != nil {
		t.Fatalf("seed: %v", err)
	}
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatal(err)
	}
	name, password := "t_mcpmock_"+hex.EncodeToString(b[:]), hex.EncodeToString(b[:])+"pw"
	if _, err := admin.Exec(ctx, fmt.Sprintf(`CREATE ROLE %s LOGIN PASSWORD '%s' NOSUPERUSER NOBYPASSRLS IN ROLE robotelos_mcpmock`, name, password)); err != nil {
		t.Fatalf("create the login: %v", err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(context.Background(), `DROP ROLE IF EXISTS `+name) })
	u, err := url.Parse(adminURL)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword(name, password)
	return mockDB{admin: admin, loginURL: u.String()}
}

type served struct {
	session *mcp.ClientSession
	counts  *mcpmock.Counts
	pool    *pgxpool.Pool
}

// serve builds a Store of the account as the binary does, and serves it.
func (m mockDB) serve(t *testing.T, account string, opts ...Option) served {
	t.Helper()
	cfg, err := PoolConfig(m.loginURL, account)
	if err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := CheckRole(t.Context(), pool); err != nil {
		t.Fatal(err)
	}
	store, err := New(t.Context(), pool, account, opts...)
	if err != nil {
		t.Fatal(err)
	}
	tools, err := store.Tools(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	handler, counts, err := mcpmock.FixtureHandler(store, tools)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: server.URL + "/mcp"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return served{session: session, counts: counts, pool: pool}
}

func call(t *testing.T, s served, tool, args, key string) (*mcp.CallToolResult, error) {
	t.Helper()
	return callWithin(t, s, 30*time.Second, tool, args, key)
}

// callWithin calls the tool and gives up after the timeout.
func callWithin(t *testing.T, s served, timeout time.Duration, tool, args, key string) (*mcp.CallToolResult, error) {
	t.Helper()
	p := &mcp.CallToolParams{Name: tool}
	if args != "" {
		p.Arguments = json.RawMessage(args)
	}
	if key != "" {
		p.Meta = mcp.Meta{mcpmock.IdempotencyKeyMeta: key}
	}
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()
	return s.session.CallTool(ctx, p) //nolint:wrapcheck // the test inspects the error of the SDK as it is
}

// waitDropped waits (by the admin handle) until the key's lost-answer row has dropped_at set, and fails the test
// when it is not set within a generous bound.
func waitDropped(t *testing.T, db mockDB, key string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		var dropped bool
		if err := db.admin.QueryRow(t.Context(), `SELECT dropped_at IS NOT NULL FROM mcp_mock_lost_answers WHERE idempotency_key = $1`, key).Scan(&dropped); err != nil {
			t.Fatalf("read the row of key %q: %v", key, err)
		}
		if dropped {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the owner of key %q finished, but dropped_at is still NULL", key)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// seed runs SQL through the admin handle; events and tools are read when a Store is built, so seed before serve.
func seed(t *testing.T, db mockDB, sql string) {
	t.Helper()
	if _, err := db.admin.Exec(t.Context(), sql); err != nil {
		t.Fatalf("seed: %v", err)
	}
}

// eventState reads calls and fired_at of the event by the admin handle.
func eventState(t *testing.T, db mockDB, name string) (int, *time.Time) {
	t.Helper()
	var (
		calls int
		fired *time.Time
	)
	if err := db.admin.QueryRow(t.Context(), `SELECT calls, fired_at FROM mcp_mock_events WHERE name = $1`, name).Scan(&calls, &fired); err != nil {
		t.Fatalf("read the event %q: %v", name, err)
	}
	return calls, fired
}

func answer(t *testing.T, s served, tool, args, key string) (string, bool) {
	t.Helper()
	res, err := call(t, s, tool, args, key)
	if err != nil {
		t.Fatalf("%s %s: %v", tool, args, err)
	}
	return res.Content[0].(*mcp.TextContent).Text, res.IsError
}

func protocolError(t *testing.T, err error, want string) {
	t.Helper()
	var rpc *jsonrpc.Error
	if !errors.As(err, &rpc) || rpc.Code != jsonrpc.CodeInvalidParams || !strings.Contains(rpc.Message, want) {
		t.Fatalf("err = %v, want a protocol error with %q", err, want)
	}
}

func TestTheStoreAnswersResultsRefusalsAndUnknownInputsFromTheDatabase(t *testing.T) {
	db := newMockDB(t)
	s := db.serve(t, accountA)
	if text, isErr := answer(t, s, "get_order", `{"id": 1.0}`, ""); text != "order 1" || isErr {
		t.Fatalf("get_order {id: 1.0} = %q, %v; want the first fixture (jsonb: 1 = 1.0)", text, isErr)
	}
	if text, _ := answer(t, s, "get_order", `{"id": 1e0}`, ""); text != "order 1" {
		t.Fatalf("get_order {id: 1e0} = %q", text)
	}
	if text, isErr := answer(t, s, "delete_all", `{}`, ""); text != "not allowed" || !isErr {
		t.Fatalf("delete_all = %q, %v; want the refusal", text, isErr)
	}
	if text, _ := answer(t, s, "get_status", "", ""); text != "open" {
		t.Fatalf("get_status without arguments = %q", text)
	}
	_, err := call(t, s, "get_order", `{"id": 2}`, "")
	protocolError(t, err, "fixture_not_found")
	if got := s.counts.Effects("get_order"); got != 2 {
		t.Fatalf("effects of get_order = %d, want 2", got)
	}
}

func TestTwoAccountsSeeOnlyTheirOwnFixtures(t *testing.T) {
	db := newMockDB(t)
	a, b := db.serve(t, accountA), db.serve(t, accountB)
	if text, _ := answer(t, b, "get_order", `{"id": 1}`, ""); text != "other order 1" {
		t.Fatalf("account B got %q", text)
	}
	if text, _ := answer(t, a, "get_order", `{"id": 1}`, ""); text != "order 1" {
		t.Fatalf("account A got %q", text)
	}
	_, err := call(t, b, "pay", `{"amount": 5}`, "k")
	if err == nil {
		t.Fatal("account B called a tool of account A")
	}
	// A store must not be built for an account other than its connection's.
	cfg, err := PoolConfig(db.loginURL, accountB)
	if err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := New(t.Context(), pool, accountA); err == nil || !strings.Contains(err.Error(), "not scoped") {
		t.Fatalf("err = %v, want the wrong account refused", err)
	}
}

func TestALostAnswerSurvivesARebuiltStoreAndReplaysWithoutASecondEffect(t *testing.T) {
	db := newMockDB(t)
	first := db.serve(t, accountA)
	res, err := call(t, first, "pay", `{"amount": 5}`, "order-42")
	if err == nil {
		t.Fatalf("the first answer arrived: %+v", res)
	}
	if got := first.counts.Effects("pay"); got != 1 {
		t.Fatalf("effects = %d, want 1", got)
	}
	// The owner is done: Dropped released the key in the database.
	waitDropped(t, db, "order-42")
	// The rebuilt store has the default lease (30s), so only the released key lets the replay answer within 20s: a
	// broken Dropped makes this call time out instead of merely slowing it down.
	second := db.serve(t, accountA)
	start := time.Now()
	res, err = callWithin(t, second, 20*time.Second, "pay", `{"amount": 5.0}`, "order-42")
	if err != nil {
		t.Fatalf("the replay failed after %v (the key was not released before the lease of %v): %v", time.Since(start), DefaultLease, err)
	}
	if text := res.Content[0].(*mcp.TextContent).Text; text != "paid" {
		t.Fatalf("the replay answered %q", text)
	}
	if got := second.counts.Effects("pay"); got != 0 {
		t.Fatalf("the replay had %d effects, want 0", got)
	}
	_, err = call(t, second, "pay", `{"amount": 6}`, "order-42")
	protocolError(t, err, "idempotency_key_reused_with_other_input")
	_, err = call(t, second, "pay", `{"amount": 5}`, "")
	protocolError(t, err, "idempotency_key_missing")

	// A test reset deletes the stored answer; the next call under the key is a new owner.
	if _, err := db.admin.Exec(t.Context(), `DELETE FROM mcp_mock_lost_answers WHERE idempotency_key = 'order-42'`); err != nil {
		t.Fatal(err)
	}
	if _, err := call(t, second, "pay", `{"amount": 5}`, "order-42"); err == nil {
		t.Fatal("the answer after the reset arrived")
	}
	if got := second.counts.Effects("pay"); got != 1 {
		t.Fatalf("effects after the reset = %d, want 1", got)
	}
}

func TestAnUndroppedClaimIsReplayedOnceTheLeaseRanOut(t *testing.T) {
	db := newMockDB(t)
	// The owner of this key crashed after its claim: no dropped_at. The lease is a minute, so no machine load lets
	// the fresh claim run out during the first call.
	if _, err := db.admin.Exec(t.Context(), `INSERT INTO mcp_mock_lost_answers (account_id, idempotency_key, tool, input, result_text, is_error)
		VALUES ($1, 'crashed', 'pay', '{"amount": 5}', 'paid', false)`, accountA); err != nil {
		t.Fatal(err)
	}
	s := db.serve(t, accountA, WithLease(time.Minute), WithPollInterval(10*time.Millisecond))
	if res, err := callWithin(t, s, 500*time.Millisecond, "pay", `{"amount": 5}`, "crashed"); err == nil {
		t.Fatalf("a claim inside its lease was replayed: %+v", res)
	}
	// The claim is now older than the lease by the database clock: the replay answers after polling.
	if _, err := db.admin.Exec(t.Context(), `UPDATE mcp_mock_lost_answers SET created_at = now() - interval '2 minutes' WHERE idempotency_key = 'crashed'`); err != nil {
		t.Fatal(err)
	}
	if text, _ := answer(t, s, "pay", `{"amount": 5}`, "crashed"); text != "paid" {
		t.Fatalf("the replay answered %q", text)
	}
	var dropped bool
	if err := db.admin.QueryRow(t.Context(), `SELECT dropped_at IS NOT NULL FROM mcp_mock_lost_answers WHERE idempotency_key = 'crashed'`).Scan(&dropped); err != nil || dropped {
		t.Fatalf("dropped_at set = %v, %v; a replay must not release the key", dropped, err)
	}
	if got := s.counts.Effects("pay"); got != 0 {
		t.Fatalf("effects = %d, want 0", got)
	}
}

func TestAnEventFiresAfterItsEffectsAndStaysFiredForARebuiltStore(t *testing.T) {
	db := newMockDB(t)
	s := db.serve(t, accountA)
	answer(t, s, "cancel_order", `{}`, "")
	if text, _ := answer(t, s, "get_status", `{}`, ""); text != "open" {
		t.Fatalf("status after one cancel = %q, want open", text)
	}
	answer(t, s, "cancel_order", "", "")
	if text, _ := answer(t, s, "get_status", `{}`, ""); text != "closed" {
		t.Fatalf("status after two cancels = %q, want closed", text)
	}
	rebuilt := db.serve(t, accountA)
	if text, _ := answer(t, rebuilt, "get_status", `{}`, ""); text != "closed" {
		t.Fatalf("status after a rebuild = %q, want closed", text)
	}
	_, err := call(t, rebuilt, "get_status", `{"x": 1}`, "")
	protocolError(t, err, "fixture_not_found")
	var calls int
	if err := db.admin.QueryRow(t.Context(), `SELECT calls FROM mcp_mock_events WHERE name = 'cancel closes'`).Scan(&calls); err != nil || calls != 2 {
		t.Fatalf("calls = %d, %v; want 2", calls, err)
	}
}

func TestAnEventBoundToAnInputCountsOnlyCallsWithAnEqualInput(t *testing.T) {
	db := newMockDB(t)
	seed(t, db, `
		INSERT INTO mcp_mock_fixtures (account_id, name, tool, input, behavior, result_text, is_error, position) VALUES
		 ('`+accountA+`', 'book 2', 'book_table', '{"party": 2}', 'result', 'booked 2', false, 0),
		 ('`+accountA+`', 'book 3', 'book_table', '{"party": 3}', 'result', 'booked 3', false, 0),
		 ('`+accountA+`', 'lookup', 'lookup_booking', '{"id": 1}', 'result', 'confirmed', false, 0);
		INSERT INTO mcp_mock_events (account_id, name, tool, input, after_calls, flips, to_behavior, to_text) VALUES
		 ('`+accountA+`', 'party of three', 'book_table', '{"party": 3}', 2, 'lookup_booking', 'result', 'cancelled');`)
	s := db.serve(t, accountA)
	answer(t, s, "book_table", `{"party": 2}`, "")
	if calls, fired := eventState(t, db, "party of three"); calls != 0 || fired != nil {
		t.Fatalf("after another input: calls = %d, fired_at = %v; want 0, NULL", calls, fired)
	}
	answer(t, s, "book_table", `{"party": 3.0}`, "") // jsonb: 3.0 = 3
	if calls, fired := eventState(t, db, "party of three"); calls != 1 || fired != nil {
		t.Fatalf("after one equal input: calls = %d, fired_at = %v; want 1, NULL", calls, fired)
	}
	if text, _ := answer(t, s, "lookup_booking", `{"id": 1}`, ""); text != "confirmed" {
		t.Fatalf("lookup before the event fired = %q, want confirmed", text)
	}
	answer(t, s, "book_table", `{"party": 3}`, "")
	if calls, fired := eventState(t, db, "party of three"); calls != 2 || fired == nil {
		t.Fatalf("after two equal inputs: calls = %d, fired_at = %v; want 2, set", calls, fired)
	}
	if text, _ := answer(t, s, "lookup_booking", `{"id": 1}`, ""); text != "cancelled" {
		t.Fatalf("lookup after the event fired = %q, want cancelled", text)
	}
	// The event flips only where a base fixture matched: an input without a fixture stays unmatched.
	_, err := call(t, s, "lookup_booking", `{"id": 2}`, "")
	protocolError(t, err, "fixture_not_found")
}

func TestAnEventWithoutAfterCallsNeitherCountsNorFires(t *testing.T) {
	db := newMockDB(t)
	seed(t, db, `
		INSERT INTO mcp_mock_fixtures (account_id, name, tool, input, behavior, result_text, is_error, position) VALUES
		 ('`+accountA+`', 'reserve', 'reserve', '{}', 'result', 'reserved', false, 0),
		 ('`+accountA+`', 'check', 'check_reservation', '{}', 'result', 'held', false, 0);
		INSERT INTO mcp_mock_events (account_id, name, tool, input, after_calls, flips, to_behavior, to_text) VALUES
		 ('`+accountA+`', 'manual', 'reserve', NULL, 0, 'check_reservation', 'refusal', 'released');`)
	s := db.serve(t, accountA)
	answer(t, s, "reserve", `{}`, "")
	answer(t, s, "reserve", `{}`, "")
	if calls, fired := eventState(t, db, "manual"); calls != 0 || fired != nil {
		t.Fatalf("calls = %d, fired_at = %v; want 0, NULL for after_calls 0", calls, fired)
	}
	if text, isErr := answer(t, s, "check_reservation", `{}`, ""); text != "held" || isErr {
		t.Fatalf("check_reservation = %q, %v; want the base answer", text, isErr)
	}
}

func TestAFiredEventKeepsItsCallsAndFiringTime(t *testing.T) {
	db := newMockDB(t)
	seed(t, db, `
		INSERT INTO mcp_mock_fixtures (account_id, name, tool, input, behavior, result_text, is_error, position) VALUES
		 ('`+accountA+`', 'ship', 'ship', '{}', 'result', 'shipped', false, 0),
		 ('`+accountA+`', 'track', 'track', '{}', 'result', 'in transit', false, 0);
		INSERT INTO mcp_mock_events (account_id, name, tool, input, after_calls, flips, to_behavior, to_text) VALUES
		 ('`+accountA+`', 'delivered', 'ship', NULL, 1, 'track', 'result', 'delivered');`)
	s := db.serve(t, accountA)
	answer(t, s, "ship", `{}`, "")
	calls, firedAt := eventState(t, db, "delivered")
	if calls != 1 || firedAt == nil {
		t.Fatalf("after one call: calls = %d, fired_at = %v; want 1, set", calls, firedAt)
	}
	answer(t, s, "ship", `{}`, "")
	answer(t, s, "ship", `{}`, "")
	again, firedAgain := eventState(t, db, "delivered")
	if again != 1 || firedAgain == nil || !firedAgain.Equal(*firedAt) {
		t.Fatalf("after more calls: calls = %d, fired_at = %v; want 1, %v unchanged", again, firedAgain, *firedAt)
	}
	if text, _ := answer(t, s, "track", `{}`, ""); text != "delivered" {
		t.Fatalf("track = %q, want delivered", text)
	}
}

func TestAFailingDatabaseIsAProtocolError(t *testing.T) {
	db := newMockDB(t)
	s := db.serve(t, accountA)
	s.pool.Close()
	_, err := call(t, s, "get_order", `{"id": 1}`, "")
	protocolError(t, err, "pgfixtures")
	_, err = call(t, s, "pay", `{"amount": 5}`, "k")
	protocolError(t, err, "answer_store_failed")
}
