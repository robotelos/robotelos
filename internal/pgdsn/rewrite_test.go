// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package pgdsn_test

import (
	"errors"
	"testing"
	"time"

	"github.com/robotelos/robotelos/internal/pgdsn"
)

func TestWithLockTimeoutDSNRewritesExactly(t *testing.T) {
	for name, tc := range map[string]struct{ in, want string }{
		"url empty pairs are dropped":      {"postgres://u@h/db?&sslmode=disable&", "postgres://u@h/db?sslmode=disable&lock_timeout=250"},
		"url options with only a bound":    {"postgres://u@h/db?options=-c%20lock_timeout%3D5s", "postgres://u@h/db?lock_timeout=250"},
		"url options keep other settings":  {"postgres://u@h/db?options=-c%20role%3Dr%20-c%20lock_timeout%3D5s&sslmode=disable", "postgres://u@h/db?options=-c%20role%3Dr&sslmode=disable&lock_timeout=250"},
		"url escaped lock_timeout key":     {"postgresql://u@h/db?lock%5Ftimeout=9&a=b", "postgresql://u@h/db?a=b&lock_timeout=250"},
		"url key without value is kept":    {"postgres://u@h/db?flag", "postgres://u@h/db?flag&lock_timeout=250"},
		"kv options with only a bound":     {"host=h options='-c lock_timeout=5s'", "host=h lock_timeout=250"},
		"kv options keep other settings":   {"host=h options='-c role=r --lock-timeout=1s'", "host=h options='-c role=r' lock_timeout=250"},
		"kv spaces around the equals sign": {"host = h  dbname =db", "host=h dbname=db lock_timeout=250"},
		"kv escaped quote inside quotes":   {`password='a\'b' host=h`, `password='a\'b' host=h lock_timeout=250`},
		"kv escaped backslash in quotes":   {`password='a\\b'`, `password='a\\b' lock_timeout=250`},
		"kv escaped space outside quotes":  {`password=a\ b host=h`, `password='a b' host=h lock_timeout=250`},
		"kv trailing backslash unquoted":   {`password=a\`, `password='a\\' lock_timeout=250`},
		"kv empty quoted value":            {"password='' host=h", "password='' host=h lock_timeout=250"},
		"kv value after spaces (libpq)":    {"password= host=h", "password=host=h lock_timeout=250"},
		"kv empty unquoted value at end":   {"host=h password=", "host=h password='' lock_timeout=250"},
		"kv existing bound is replaced":    {"lock_timeout='5 s' host=h", "host=h lock_timeout=250"},
		"whitespace only":                  {" \t\n ", "lock_timeout=250"},
		"empty":                            {"", "lock_timeout=250"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := pgdsn.WithLockTimeoutDSN(tc.in, 250*time.Millisecond)
			if err != nil {
				t.Fatalf("WithLockTimeoutDSN(%q): %v", tc.in, err)
			}
			if got != tc.want {
				t.Fatalf("WithLockTimeoutDSN(%q)\n got %q\nwant %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestWithLockTimeoutDSNRefusesAnUnreadableDSN(t *testing.T) {
	for name, in := range map[string]string{
		"url bad key escape":     "postgres://u@h/db?%zz=1",
		"url bad options escape": "postgres://u@h/db?options=%zz",
		"kv key without equals":  "host",
		"kv key then other word": "host h=1",
		"kv unterminated quote":  "password='abc",
		"kv escaped final quote": `password='abc\'`,
	} {
		t.Run(name, func(t *testing.T) {
			got, err := pgdsn.WithLockTimeoutDSN(in, time.Second)
			if !errors.Is(err, pgdsn.ErrBadDSN) {
				t.Fatalf("WithLockTimeoutDSN(%q) = %q, %v; want ErrBadDSN", in, got, err)
			}
			if got != "" {
				t.Fatalf("an unreadable DSN returned %q", got)
			}
			// DSNFromEnv hands the same DSN on unchanged, so the pool reports it with the driver's message.
			passed, err := pgdsn.DSNFromEnv(func(string) string { return "" }, in)
			if err != nil || passed != in {
				t.Fatalf("DSNFromEnv(%q) = %q, %v; want it unchanged", in, passed, err)
			}
		})
	}
}
