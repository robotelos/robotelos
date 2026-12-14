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

func TestWithLockTimeoutDSNSetsIntegerMillisecondsAsAStartupParameter(t *testing.T) {
	for name, tc := range map[string]struct{ in, wantKey string }{
		"url":              {"postgres://u:p@h:5432/db?sslmode=disable", "url"},
		"url without args": {"postgresql://u@h/db", "url"},
		"key value":        {"host=h user=u dbname=db", "kv"},
		"key value quoted": {"host=h password='a b' dbname=db", "kv"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := pgdsn.WithLockTimeoutDSN(tc.in, 1500*time.Millisecond)
			if err != nil {
				t.Fatal(err)
			}
			cfg, err := pgconn.ParseConfig(got)
			if err != nil {
				t.Fatalf("parse %q: %v", got, err)
			}
			if cfg.RuntimeParams["lock_timeout"] != "1500" {
				t.Fatalf("lock_timeout = %q in %q", cfg.RuntimeParams["lock_timeout"], got)
			}
			if cfg.Host != "h" {
				t.Fatalf("host lost: %q", got)
			}
		})
	}
}

func TestWithLockTimeoutDSNOverridesEveryExistingBound(t *testing.T) {
	for name, in := range map[string]string{
		"url param":           "postgres://u@h/db?lock_timeout=5000",
		"url duration":        "postgres://u@h/db?lock_timeout=5s&sslmode=disable",
		"url options":         "postgres://u@h/db?options=-c%20lock_timeout%3D5s",
		"url options +role":   "postgres://u@h/db?options=-c%20role%3Dr%20-c%20lock_timeout%3D5s",
		"url options long":    "postgres://u@h/db?options=--lock_timeout%3D5s",
		"key value":           "host=h lock_timeout=5000 dbname=db",
		"key value options":   "host=h options='-c lock_timeout=5s' dbname=db",
		"key value quoted kv": "host=h options='-c role=r -c lock_timeout=5s'",
	} {
		t.Run(name, func(t *testing.T) {
			got, err := pgdsn.WithLockTimeoutDSN(in, 200*time.Millisecond)
			if err != nil {
				t.Fatal(err)
			}
			cfg, err := pgconn.ParseConfig(got)
			if err != nil {
				t.Fatalf("parse %q: %v", got, err)
			}
			if cfg.RuntimeParams["lock_timeout"] != "200" {
				t.Fatalf("lock_timeout = %q in %q", cfg.RuntimeParams["lock_timeout"], got)
			}
			if o := cfg.RuntimeParams["options"]; o != "" && (strings.Contains(o, "lock_timeout") || strings.Contains(o, "lock-timeout")) {
				t.Fatalf("options still carry a bound: %q", o)
			}
			if name == "url options +role" || name == "key value quoted kv" {
				if cfg.RuntimeParams["options"] != "-c role=r" {
					t.Fatalf("role option lost: %q", cfg.RuntimeParams["options"])
				}
			}
		})
	}
}

func TestWithLockTimeoutDSNRefusesAnUnboundedValue(t *testing.T) {
	for _, bound := range []time.Duration{0, -time.Second, 999 * time.Microsecond} {
		if got, err := pgdsn.WithLockTimeoutDSN("postgres://u@h/db", bound); err == nil || got != "" {
			t.Fatalf("bound %v accepted: %q", bound, got)
		}
	}
}

func TestBoundFromEnvDefaultsToTenSecondsAndRefusesUnboundedValues(t *testing.T) {
	env := func(v string) func(string) string {
		return func(k string) string {
			if k != pgdsn.EnvLockTimeout {
				t.Fatalf("read %q", k)
			}
			return v
		}
	}
	if got, err := pgdsn.BoundFromEnv(env("")); err != nil || got != pgdsn.DefaultBound {
		t.Fatalf("default = %v, %v", got, err)
	}
	if got, err := pgdsn.BoundFromEnv(env(" 250ms ")); err != nil || got != 250*time.Millisecond {
		t.Fatalf("250ms = %v, %v", got, err)
	}
	for _, bad := range []string{"0", "0s", "500us", "-1s", "soon", "10"} {
		if _, err := pgdsn.BoundFromEnv(env(bad)); err == nil || !strings.Contains(err.Error(), pgdsn.EnvLockTimeout) {
			t.Fatalf("%q accepted or the error does not name the variable: %v", bad, err)
		}
	}
}

func TestDSNFromEnvAppliesTheBoundAndLeavesAnEmptyDSNEmpty(t *testing.T) {
	env := func(k string) string { return map[string]string{pgdsn.EnvLockTimeout: "3s"}[k] }
	got, err := pgdsn.DSNFromEnv(env, "postgres://u@h/db")
	if err != nil || !strings.Contains(got, "lock_timeout=3000") {
		t.Fatalf("got %q, %v", got, err)
	}
	if got, err := pgdsn.DSNFromEnv(env, ""); err != nil || got != "" {
		t.Fatalf("empty DSN: %q, %v", got, err)
	}
	if _, err := pgdsn.DSNFromEnv(func(string) string { return "0" }, "postgres://u@h/db"); err == nil {
		t.Fatal("a zero bound was accepted")
	}
}

func TestDSNFromEnvPassesAnUnreadableDSNOnForThePoolToRefuse(t *testing.T) {
	got, err := pgdsn.DSNFromEnv(func(string) string { return "" }, "x")
	if err != nil || got != "x" {
		t.Fatalf("got %q, %v", got, err)
	}
}
