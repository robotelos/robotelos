// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package pgfixtures

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robotelos/robotelos/mcpmock"
)

func newStore(t *testing.T, f *fakeDB, opts ...Option) *Store {
	t.Helper()
	s, err := New(t.Context(), f, testAccount, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestNewRefusesWhatCannotServeTheAccount(t *testing.T) {
	cases := map[string]struct {
		db      *fakeDB
		account string
		opts    []Option
		want    string
	}{
		"a bad account": {scopedDB("[]"), "b1", nil, "not a UUID"},
		"a zero lease":  {scopedDB("[]"), testAccount, []Option{WithLease(0)}, "must be positive"},
		"a zero poll":   {scopedDB("[]"), testAccount, []Option{WithPollInterval(0)}, "must be positive"},
		"another account": {func() *fakeDB {
			f := &fakeDB{}
			f.onRow("robotelos_account_id()", always(fakeRow{vals: []any{false}}))
			return f
		}(), testAccount, nil, "not scoped to the account"},
		"no account read": {&fakeDB{}, testAccount, nil, "read the account"},
		"unreadable events": {func() *fakeDB {
			f := &fakeDB{}
			f.onRow("robotelos_account_id()", always(fakeRow{vals: []any{true}}))
			return f
		}(), testAccount, nil, "read the events"},
		"undecodable": {scopedDB("{"), testAccount, nil, "decode the events"},
		"a cycle": {scopedDB(`[{"name":"a","tool":"x","flips":"y","after_calls":1,"to_behavior":"result"},
			{"name":"b","tool":"y","flips":"x","after_calls":1,"to_behavior":"result"}]`), testAccount, nil, "cycle"},
		"a bad behaviour": {scopedDB(`[{"name":"a","tool":"x","flips":"y","to_behavior":"lost_answer"}]`), testAccount, nil, "behavior"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := New(t.Context(), c.db, c.account, c.opts...)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
		})
	}
	if _, err := New(t.Context(), nil, testAccount); err == nil {
		t.Fatal("a nil database was accepted")
	}
}

func TestEventsMustNameDeclaredToolsAndAnSQLNullInputMeansAny(t *testing.T) {
	s := newStore(t, scopedDB(`[{"name":"cancel","tool":"cancel_order","input":null,"after_calls":1,"flips":"get_status","to_behavior":"result","to_text":"cancelled"}]`))
	if s.events[0].Input != nil {
		t.Fatalf("an SQL NULL input became %q, want nil (any input)", s.events[0].Input)
	}
	if err := s.ValidateTools([]string{"cancel_order", "get_status"}); err != nil {
		t.Fatal(err)
	}
	if err := s.ValidateTools([]string{"cancel_order"}); err == nil || !strings.Contains(err.Error(), `"get_status" is not declared`) {
		t.Fatalf("err = %v, want the undeclared flipped tool", err)
	}
}

func TestToolsAreReadFromTheDatabase(t *testing.T) {
	f := scopedDB("[]")
	f.onRow("UNION SELECT flips", always(fakeRow{vals: []any{[]byte(`["a","b"]`)}}))
	s := newStore(t, f)
	tools, err := s.Tools(t.Context())
	if err != nil || !slices.Equal(tools, []string{"a", "b"}) {
		t.Fatalf("Tools = %v, %v", tools, err)
	}
	f2 := scopedDB("[]")
	f2.onRow("UNION SELECT flips", always(fakeRow{vals: []any{[]byte(`{`)}}))
	if _, err := newStore(t, f2).Tools(t.Context()); err == nil || !strings.Contains(err.Error(), "decode the tools") {
		t.Fatalf("err = %v", err)
	}
	if _, err := newStore(t, scopedDB("[]")).Tools(t.Context()); err == nil || !strings.Contains(err.Error(), "read the tools") {
		t.Fatalf("err = %v", err)
	}
}

func TestMatchAnswersTheFixtureOrTheFiredEventAndSendsTheCanonicalInput(t *testing.T) {
	str := func(s string) *string { return &s }
	yes := true
	for name, c := range map[string]struct {
		row  fakeRow
		want mcpmock.Fixture
		ok   bool
		err  string
	}{
		"no fixture":   {fakeRow{err: pgx.ErrNoRows}, mcpmock.Fixture{}, false, ""},
		"a fixture":    {fakeRow{vals: []any{"result", "order 1", false, nil, nil, nil}}, mcpmock.Fixture{Behavior: mcpmock.Result, Text: "order 1"}, true, ""},
		"fired event":  {fakeRow{vals: []any{"lost_answer", "paid", false, str("refusal"), str("closed"), &yes}}, mcpmock.Fixture{Behavior: mcpmock.Refusal, Text: "closed", IsError: true}, true, ""},
		"a db failure": {fakeRow{err: errors.New("connection reset")}, mcpmock.Fixture{}, false, "connection reset"},
	} {
		t.Run(name, func(t *testing.T) {
			f := scopedDB("[]")
			f.onRow("FROM mcp_mock_fixtures f", always(c.row))
			got, ok, err := newStore(t, f).Match(t.Context(), mcpmock.Call{Tool: "get_order", Input: json.RawMessage(`{"z": 1.0, "a": null}`)})
			if c.err != "" {
				if err == nil || !strings.Contains(err.Error(), c.err) {
					t.Fatalf("err = %v, want %q", err, c.err)
				}
				return
			}
			if err != nil || ok != c.ok || got != c.want {
				t.Fatalf("Match = %+v, %v, %v; want %+v, %v", got, ok, err, c.want, c.ok)
			}
			st := f.last("FROM mcp_mock_fixtures f")
			if st.args[0] != testAccount || st.args[1] != "get_order" || st.args[2] != `{"a":null,"z":1.0}` {
				t.Fatalf("args = %v, want the account, the tool and the canonical input", st.args)
			}
		})
	}
	if _, _, err := newStore(t, scopedDB("[]")).Match(t.Context(), mcpmock.Call{Tool: "t", Input: json.RawMessage(`{`)}); err == nil {
		t.Fatal("an invalid input matched")
	}
}

func TestObserveEffectCountsInOneBoundedStatementAndReportsAnAmbiguousFailure(t *testing.T) {
	f := scopedDB("[]")
	f.onExec("UPDATE mcp_mock_events", func(st statement) error {
		if _, ok := st.ctx.Deadline(); !ok {
			return errors.New("no deadline")
		}
		return nil
	})
	s := newStore(t, f, WithObserveTimeout(time.Second))
	if err := s.ObserveEffect(t.Context(), mcpmock.Call{Tool: "cancel_order"}); err != nil {
		t.Fatal(err)
	}
	if st := f.last("UPDATE mcp_mock_events"); st.args[2] != "{}" || st.args[0] != testAccount {
		t.Fatalf("args = %v, want the account and {} for a call without arguments", st.args)
	}
	if err := s.ObserveEffect(t.Context(), mcpmock.Call{Tool: "t", Input: json.RawMessage(`[`)}); err == nil {
		t.Fatal("an invalid input was counted")
	}
	f2 := scopedDB("[]")
	f2.onExec("UPDATE mcp_mock_events", func(statement) error { return errors.New("timeout") })
	err := newStore(t, f2).ObserveEffect(t.Context(), mcpmock.Call{Tool: "cancel_order"})
	if err == nil || !strings.Contains(err.Error(), "may have been counted") {
		t.Fatalf("err = %v, want an ambiguous failure", err)
	}
	if n := f2.count("UPDATE mcp_mock_events"); n != 1 {
		t.Fatalf("the statement ran %d times, want 1 (never retried)", n)
	}
}

// lostRow is the row of a key: same request, text, is_error, released.
func lostRow(same, released bool) fakeRow {
	return fakeRow{vals: []any{same, "paid", false, released}}
}

func TestLookupReportsNotStoredMismatchOrReplay(t *testing.T) {
	call := mcpmock.Call{Tool: "pay", Key: "k1"}
	for name, c := range map[string]struct {
		row  fakeRow
		want mcpmock.ClaimResult
	}{
		"no row":      {fakeRow{err: pgx.ErrNoRows}, mcpmock.NotStored},
		"other input": {lostRow(false, false), mcpmock.Mismatch},
		"dropped":     {lostRow(true, true), mcpmock.Replay},
		"db failure":  {fakeRow{err: errors.New("boom")}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			f := scopedDB("[]")
			f.onRow("FROM mcp_mock_lost_answers WHERE", always(c.row))
			a, r, err := newStore(t, f).Lookup(t.Context(), call, "{}")
			if c.want == 0 {
				if err == nil {
					t.Fatal("a failed read was no error")
				}
				return
			}
			if err != nil || r != c.want {
				t.Fatalf("Lookup = %v, %v; want %v", r, err, c.want)
			}
			if r == mcpmock.Replay && (a.Text != "paid" || a.Tool != "pay" || a.Input != "{}") {
				t.Fatalf("the replay answered %+v", a)
			}
		})
	}
}

func TestAReplayPollsUntilTheOwnerIsDoneAndHonoursTheContext(t *testing.T) {
	var reads atomic.Int32
	f := scopedDB("[]")
	f.onRow("FROM mcp_mock_lost_answers WHERE", func(statement) fakeRow {
		return lostRow(true, reads.Add(1) >= 3) // released on the third read
	})
	s := newStore(t, f, WithPollInterval(time.Millisecond))
	if _, r, err := s.Lookup(t.Context(), mcpmock.Call{Tool: "pay", Key: "k"}, "{}"); err != nil || r != mcpmock.Replay {
		t.Fatalf("Lookup = %v, %v", r, err)
	}
	if n := reads.Load(); n != 3 {
		t.Fatalf("the key was read %d times, want 3", n)
	}
	if st := f.last("FROM mcp_mock_lost_answers WHERE"); st.args[4] != DefaultLease.Microseconds() {
		t.Fatalf("the lease sent is %v", st.args[4])
	}

	blocked := scopedDB("[]")
	blocked.onRow("FROM mcp_mock_lost_answers WHERE", always(lostRow(true, false)))
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, _, err := newStore(t, blocked, WithPollInterval(time.Millisecond)).Lookup(ctx, mcpmock.Call{Tool: "pay", Key: "k"}, "{}")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want the deadline of the call", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatal("the wait did not end with its context")
	}
}

func TestClaimElectsTheInserterAndWaitsOrInsertsAgainOtherwise(t *testing.T) {
	answer := mcpmock.StoredAnswer{Tool: "pay", Input: "{}", Text: "paid"}
	call := mcpmock.Call{Tool: "pay", Key: "k"}

	owner := scopedDB("[]")
	owner.onRow("INSERT INTO mcp_mock_lost_answers", always(fakeRow{vals: []any{true}}))
	if a, r, err := newStore(t, owner).Claim(t.Context(), call, "{}", answer); err != nil || r != mcpmock.Owner || a != answer {
		t.Fatalf("Claim = %+v, %v, %v; want the owner", a, r, err)
	}
	if st := owner.last("INSERT INTO"); st.args[0] != testAccount || st.args[1] != "k" || st.args[3] != "{}" || st.args[4] != "paid" {
		t.Fatalf("args = %v", st.args)
	}

	structured := answer
	structured.StructuredContent = map[string]any{"booking": "R-1"}
	if _, _, err := newStore(t, owner).Claim(t.Context(), call, "{}", structured); err == nil || owner.count("INSERT INTO") != 1 {
		t.Fatalf("err = %v, want a refusal of what the table cannot keep, before anything is claimed", err)
	}

	ambiguous := scopedDB("[]")
	ambiguous.onRow("INSERT INTO mcp_mock_lost_answers", always(fakeRow{err: errors.New("connection reset")}))
	if _, _, err := newStore(t, ambiguous).Claim(t.Context(), call, "{}", answer); err == nil || !strings.Contains(err.Error(), "may have been claimed") {
		t.Fatalf("err = %v, want an ambiguous claim", err)
	}
	if n := ambiguous.count("INSERT INTO"); n != 1 {
		t.Fatalf("the insert ran %d times, want 1 (never retried)", n)
	}

	taken := scopedDB("[]")
	taken.onRow("INSERT INTO mcp_mock_lost_answers", always(fakeRow{err: pgx.ErrNoRows}))
	taken.onRow("FROM mcp_mock_lost_answers WHERE", always(lostRow(true, true)))
	if _, r, err := newStore(t, taken).Claim(t.Context(), call, "{}", answer); err != nil || r != mcpmock.Replay {
		t.Fatalf("Claim = %v, %v; want a replay", r, err)
	}

	var inserts atomic.Int32
	reset := scopedDB("[]")
	reset.onRow("INSERT INTO mcp_mock_lost_answers", func(statement) fakeRow {
		if inserts.Add(1) == 1 {
			return fakeRow{err: pgx.ErrNoRows} // a conflict, then the row is deleted by a test reset
		}
		return fakeRow{vals: []any{true}}
	})
	reset.onRow("FROM mcp_mock_lost_answers WHERE", always(fakeRow{err: pgx.ErrNoRows}))
	if _, r, err := newStore(t, reset).Claim(t.Context(), call, "{}", answer); err != nil || r != mcpmock.Owner {
		t.Fatalf("Claim = %v, %v; want the owner after the reset", r, err)
	}

	vanishing := scopedDB("[]")
	vanishing.onRow("INSERT INTO mcp_mock_lost_answers", always(fakeRow{err: pgx.ErrNoRows}))
	vanishing.onRow("FROM mcp_mock_lost_answers WHERE", always(fakeRow{err: pgx.ErrNoRows}))
	if _, _, err := newStore(t, vanishing).Claim(t.Context(), call, "{}", answer); err == nil {
		t.Fatal("a claim whose row vanished every time succeeded")
	}
	if n := vanishing.count("INSERT INTO"); n != maxClaimRounds {
		t.Fatalf("the insert ran %d times, want %d", n, maxClaimRounds)
	}
}

func TestDroppedRunsUnderItsOwnTimeoutAndReportsAFailure(t *testing.T) {
	f := scopedDB("[]")
	f.onExec("SET dropped_at", func(st statement) error {
		<-st.ctx.Done() // a hanging database
		return st.ctx.Err()
	})
	s := newStore(t, f, WithDroppedTimeout(10*time.Millisecond))
	err := s.Dropped(context.WithoutCancel(t.Context()), "k")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want the Dropped timeout", err)
	}
	ok := scopedDB("[]")
	ok.onExec("SET dropped_at", func(statement) error { return nil })
	if err := newStore(t, ok).Dropped(t.Context(), "k"); err != nil {
		t.Fatal(err)
	}
	if st := ok.last("SET dropped_at"); st.args[0] != testAccount || st.args[1] != "k" {
		t.Fatalf("args = %v", st.args)
	}
}
