// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package pgdsn_test

import (
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/robotelos/robotelos/internal/pgdsn"
)

const idleParam = "idle_in_transaction_session_timeout"

func envOf(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

// parse reads a rewritten DSN the way the driver does, so the test checks what reaches PostgreSQL.
func parse(t *testing.T, dsn string) map[string]string {
	t.Helper()
	cfg, err := pgconn.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse %q: %v", dsn, err)
	}
	return cfg.RuntimeParams
}

func TestDSNFromEnvBoundsAnIdleTransactionAtTenSecondsByDefaultInBothForms(t *testing.T) {
	if got := []time.Duration{pgdsn.DefaultIdleInTransactionTimeout, pgdsn.DefaultBound}; got[0] != 10*time.Second || got[1] != got[0] {
		t.Fatalf("default idle bound = %v, want 10s, equal to the lock wait %v", pgdsn.DefaultIdleInTransactionTimeout, pgdsn.DefaultBound)
	}
	for name, in := range map[string]string{
		"url":       "postgres://u:p@h:5432/db?sslmode=disable",
		"key value": "host=h user=u dbname=db",
	} {
		t.Run(name, func(t *testing.T) {
			got, err := pgdsn.DSNFromEnv(envOf(nil), in)
			if err != nil {
				t.Fatal(err)
			}
			params := parse(t, got)
			if params[idleParam] != "10000" || params["lock_timeout"] != "10000" {
				t.Fatalf("idle %q, lock %q in %q; want 10000 both", params[idleParam], params["lock_timeout"], got)
			}
		})
	}
}

func TestDSNFromEnvHonoursTheIdleOverrideAndRefusesValuesOutsideOneSecondToOneHour(t *testing.T) {
	for set, want := range map[string]string{"\t2s\n": "2000", "1s": "1000", "1h": "3600000", "1500ms": "1500"} {
		got, err := pgdsn.DSNFromEnv(envOf(map[string]string{pgdsn.EnvIdleInTransactionTimeout: set}), "postgres://u@h/db")
		if err != nil {
			t.Fatalf("%q: %v", set, err)
		}
		if p := parse(t, got); p[idleParam] != want || p["lock_timeout"] != "10000" {
			t.Fatalf("%q: idle %q, lock %q in %q; want idle %s", set, p[idleParam], p["lock_timeout"], got, want)
		}
	}
	for _, bad := range []string{"0", "0s", "-1s", "999ms", "1h0m0.001s", "2h", "soon", "10"} {
		for _, dsn := range []string{"postgres://u@h/db", ""} {
			got, err := pgdsn.DSNFromEnv(envOf(map[string]string{pgdsn.EnvIdleInTransactionTimeout: bad}), dsn)
			if err == nil || got != "" || !strings.Contains(err.Error(), pgdsn.EnvIdleInTransactionTimeout) {
				t.Fatalf("%q with dsn %q: got %q, %v; want a refusal that names the variable", bad, dsn, got, err)
			}
		}
	}
}

func TestIdleInTransactionTimeoutBounds(t *testing.T) {
	for _, ok := range []time.Duration{time.Second, 10 * time.Second, time.Hour} {
		if err := pgdsn.ValidateIdleInTransactionTimeout(ok); err != nil {
			t.Fatalf("%v refused: %v", ok, err)
		}
	}
	for _, bad := range []time.Duration{0, -time.Second, time.Second - time.Nanosecond, time.Hour + time.Nanosecond} {
		if err := pgdsn.ValidateIdleInTransactionTimeout(bad); err == nil {
			t.Fatalf("%v accepted", bad)
		}
	}
}

func TestWithBoundsDSNReplacesAnExistingIdleBoundOfZeroInBothForms(t *testing.T) {
	for name, in := range map[string]string{
		"url param":         "postgres://u@h/db?idle_in_transaction_session_timeout=0",
		"url options":       "postgres://u@h/db?options=-c%20idle_in_transaction_session_timeout%3D0",
		"url options long":  "postgres://u@h/db?options=--idle-in-transaction-session-timeout%3D0",
		"url options glued": "postgres://u@h/db?options=-cidle_in_transaction_session_timeout%3D0",
		"key value":         "host=h idle_in_transaction_session_timeout=0 dbname=db",
		"key value options": "host=h options='-c idle_in_transaction_session_timeout=0' dbname=db",
	} {
		t.Run(name, func(t *testing.T) {
			got, err := pgdsn.WithBoundsDSN(in, 300*time.Millisecond, 2*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			params := parse(t, got)
			if params[idleParam] != "2000" || params["lock_timeout"] != "300" {
				t.Fatalf("idle %q, lock %q in %q", params[idleParam], params["lock_timeout"], got)
			}
			if o := params["options"]; strings.Contains(o, "idle") {
				t.Fatalf("options still carry an idle bound: %q", o)
			}
		})
	}
}

// idle_session_timeout is another setting (an idle session outside a transaction): the rewrite must not take it for the bound.
func TestWithBoundsDSNKeepsIdleSessionTimeout(t *testing.T) {
	for name, tc := range map[string]struct{ in, want string }{
		"url param": {
			"postgres://u@h/db?idle_session_timeout=5000",
			"postgres://u@h/db?idle_session_timeout=5000&idle_in_transaction_session_timeout=10000&lock_timeout=10000",
		},
		"url options": {
			"postgres://u@h/db?options=-c%20idle_session_timeout%3D5s%20-c%20idle_in_transaction_session_timeout%3D0",
			"postgres://u@h/db?options=-c%20idle_session_timeout%3D5s&idle_in_transaction_session_timeout=10000&lock_timeout=10000",
		},
		"kv options": {
			"host=h options='--idle-session-timeout=5s -c idle_in_transaction_session_timeout=0'",
			"host=h options=--idle-session-timeout=5s idle_in_transaction_session_timeout=10000 lock_timeout=10000",
		},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := pgdsn.WithBoundsDSN(tc.in, pgdsn.DefaultBound, pgdsn.DefaultIdleInTransactionTimeout)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("WithBoundsDSN(%q)\n got %q\nwant %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestWithBoundsDSNRewritesExactly(t *testing.T) {
	for name, tc := range map[string]struct{ in, want string }{
		"url":           {"postgres://u@h/db?sslmode=disable", "postgres://u@h/db?sslmode=disable&idle_in_transaction_session_timeout=10000&lock_timeout=250"},
		"url no query":  {"postgresql://u@h/db", "postgresql://u@h/db?idle_in_transaction_session_timeout=10000&lock_timeout=250"},
		"url both old":  {"postgres://u@h/db?lock_timeout=1&idle_in_transaction_session_timeout=0&a=b", "postgres://u@h/db?a=b&idle_in_transaction_session_timeout=10000&lock_timeout=250"},
		"kv":            {"host=h dbname=db", "host=h dbname=db idle_in_transaction_session_timeout=10000 lock_timeout=250"},
		"kv role kept":  {"host=h options='-c role=r -c idle_in_transaction_session_timeout=0'", "host=h options='-c role=r' idle_in_transaction_session_timeout=10000 lock_timeout=250"},
		"applied twice": {"postgres://u@h/db?sslmode=disable&idle_in_transaction_session_timeout=10000&lock_timeout=250", "postgres://u@h/db?sslmode=disable&idle_in_transaction_session_timeout=10000&lock_timeout=250"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := pgdsn.WithBoundsDSN(tc.in, 250*time.Millisecond, pgdsn.DefaultIdleInTransactionTimeout)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("WithBoundsDSN(%q)\n got %q\nwant %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestWithBoundsDSNRefusesEitherBoundOutOfRange(t *testing.T) {
	for name, b := range map[string]struct{ lock, idle time.Duration }{
		"lock zero":      {0, 10 * time.Second},
		"idle zero":      {time.Second, 0},
		"idle too short": {time.Second, time.Millisecond},
		"idle too long":  {time.Second, 2 * time.Hour},
	} {
		if got, err := pgdsn.WithBoundsDSN("postgres://u@h/db", b.lock, b.idle); err == nil || got != "" {
			t.Fatalf("%s accepted: %q", name, got)
		}
	}
}

func TestDSNFromEnvPassesAnUnreadableDSNOnWithNeitherBound(t *testing.T) {
	got, err := pgdsn.DSNFromEnv(envOf(nil), "host")
	if err != nil || got != "host" {
		t.Fatalf("got %q, %v", got, err)
	}
}
