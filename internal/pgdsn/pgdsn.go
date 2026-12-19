// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package pgdsn adds the bounds of a process to PostgreSQL connection strings: the lock wait
// (lock_timeout) and the idle time inside a transaction (idle_in_transaction_session_timeout). Each
// travels as a startup parameter, so it costs no round trip, and every pooled connection carries it.
// Packages outside runtime (the fleet agent) share it.
package pgdsn

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// startupParam is a setting the rewrite puts into a DSN as a startup parameter. option matches the
// same setting inside a libpq "options" value, so an older value there is removed, never duplicated.
type startupParam struct {
	name   string
	option *regexp.Regexp
}

// lockTimeout matches "-c lock_timeout=5s", "-clock_timeout=5s" and "--lock_timeout=5s" (the dash
// form accepts a hyphen too).
var lockTimeout = startupParam{"lock_timeout", regexp.MustCompile(`(?:-c\s*|--)lock[_-]timeout(?:=|\s+)\S+`)}

// idleInTransaction matches the same forms of idle_in_transaction_session_timeout. It does not match
// idle_session_timeout, a different setting.
var idleInTransaction = startupParam{
	"idle_in_transaction_session_timeout",
	regexp.MustCompile(`(?:-c\s*|--)idle[_-]in[_-]transaction[_-]session[_-]timeout(?:=|\s+)\S+`),
}

// errBadDSN marks a DSN the rewrite cannot read.
var errBadDSN = errors.New("lock timeout dsn: unreadable")

// WithLockTimeoutDSN returns dsn with lock_timeout set to bound as a connection startup parameter,
// so every statement on every connection of a pool waits at most bound for a lock, at no extra
// round trip. Both DSN forms (URL and key=value) are supported. An existing lock_timeout, also one
// inside an "options" entry, is replaced, never duplicated. A bound under one millisecond is
// refused (PostgreSQL treats 0 as "wait forever").
func WithLockTimeoutDSN(dsn string, bound time.Duration) (string, error) {
	if err := ValidateBound(bound); err != nil {
		return "", err
	}
	return withParam(dsn, lockTimeout, bound)
}

// WithBoundsDSN returns dsn with both bounds of a process as startup parameters:
// idle_in_transaction_session_timeout set to idle, then lock_timeout set to lock (last, so its rewrite is
// the one WithLockTimeoutDSN makes). An existing value of either, also one inside an "options" entry, is
// replaced. Both bounds are validated first (ValidateBound, ValidateIdleInTransactionTimeout).
func WithBoundsDSN(dsn string, lock, idle time.Duration) (string, error) {
	if err := ValidateBound(lock); err != nil {
		return "", err
	}
	if err := ValidateIdleInTransactionTimeout(idle); err != nil {
		return "", err
	}
	out, err := withParam(dsn, idleInTransaction, idle)
	if err != nil {
		return "", err
	}
	return withParam(out, lockTimeout, lock)
}

// withParam sets p to d, in integer milliseconds, in either DSN form. It does not validate d.
func withParam(dsn string, p startupParam, d time.Duration) (string, error) {
	param := p.name + "=" + strconv.FormatInt(d.Milliseconds(), 10)
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		return withURLParam(dsn, p, param)
	}
	return withKeyValueParam(dsn, p, param)
}

func (p startupParam) strip(options string) string {
	return strings.Join(strings.Fields(p.option.ReplaceAllString(options, "")), " ")
}

func withURLParam(dsn string, p startupParam, param string) (string, error) {
	base, query, hasQuery := strings.Cut(dsn, "?")
	var kept []string
	if hasQuery {
		for pair := range strings.SplitSeq(query, "&") {
			if pair == "" {
				continue
			}
			k, v, _ := strings.Cut(pair, "=")
			key, err := url.QueryUnescape(k)
			if err != nil {
				return "", fmt.Errorf("%w: bad query key %q: %w", errBadDSN, k, err)
			}
			switch key {
			case p.name:
				continue
			case "options":
				val, err := url.QueryUnescape(v)
				if err != nil {
					return "", fmt.Errorf("%w: bad options value: %w", errBadDSN, err)
				}
				if val = p.strip(val); val == "" {
					continue
				}
				pair = k + "=" + strings.ReplaceAll(url.QueryEscape(val), "+", "%20")
			}
			kept = append(kept, pair)
		}
	}
	kept = append(kept, param)
	return base + "?" + strings.Join(kept, "&"), nil
}

// withKeyValueParam rewrites a "key=value key2='quoted value'" DSN.
func withKeyValueParam(dsn string, p startupParam, param string) (string, error) {
	rs := []rune(dsn)
	var out []string
	for i := 0; i < len(rs); {
		for i < len(rs) && unicode.IsSpace(rs[i]) {
			i++
		}
		if i >= len(rs) {
			break
		}
		start := i
		for i < len(rs) && rs[i] != '=' && !unicode.IsSpace(rs[i]) {
			i++
		}
		key := string(rs[start:i])
		for i < len(rs) && unicode.IsSpace(rs[i]) {
			i++
		}
		if i >= len(rs) || rs[i] != '=' {
			return "", fmt.Errorf("%w: missing %q after key %q", errBadDSN, "=", key)
		}
		i++
		for i < len(rs) && unicode.IsSpace(rs[i]) {
			i++
		}
		var val strings.Builder
		if i < len(rs) && rs[i] == '\'' {
			i++
			closed := false
			for i < len(rs) {
				if rs[i] == '\\' && i+1 < len(rs) {
					val.WriteRune(rs[i+1])
					i += 2
					continue
				}
				if rs[i] == '\'' {
					i++
					closed = true
					break
				}
				val.WriteRune(rs[i])
				i++
			}
			if !closed {
				return "", fmt.Errorf("%w: unterminated quote in value of %q", errBadDSN, key)
			}
		} else {
			for i < len(rs) && !unicode.IsSpace(rs[i]) {
				if rs[i] == '\\' && i+1 < len(rs) {
					i++
				}
				val.WriteRune(rs[i])
				i++
			}
		}
		switch key {
		case p.name:
			continue
		case "options":
			if v := p.strip(val.String()); v != "" {
				out = append(out, "options="+quoteKV(v))
			}
			continue
		}
		out = append(out, key+"="+quoteKV(val.String()))
	}
	out = append(out, param)
	return strings.Join(out, " "), nil
}

func quoteKV(v string) string {
	if v != "" && !strings.ContainsAny(v, " \t\n\r'\\") {
		return v
	}
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(v) + "'"
}

// EnvLockTimeout names the setting of the lock wait bound of every database connection a process opens.
const EnvLockTimeout = "ROBOTELOS_DB_LOCK_TIMEOUT"

// BoundFromEnv reads ROBOTELOS_DB_LOCK_TIMEOUT (a Go duration, default DefaultBound). A value under one
// millisecond is refused: PostgreSQL would read 0 as "wait forever".
func BoundFromEnv(getenv func(string) string) (time.Duration, error) {
	raw := strings.TrimSpace(getenv(EnvLockTimeout))
	if raw == "" {
		return DefaultBound, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", EnvLockTimeout, err)
	}
	if err := ValidateBound(d); err != nil {
		return 0, fmt.Errorf("%s: %w", EnvLockTimeout, err)
	}
	return d, nil
}

// DSNFromEnv returns dsn with the bounds of ROBOTELOS_DB_LOCK_TIMEOUT and
// ROBOTELOS_DB_IDLE_IN_TRANSACTION_TIMEOUT as connection parameters (WithBoundsDSN). An invalid setting is
// refused even for an empty dsn. An empty dsn stays empty (the caller reports a missing URL itself); a dsn
// the rewrite cannot read is returned unchanged, with neither bound.
func DSNFromEnv(getenv func(string) string, dsn string) (string, error) {
	bound, err := BoundFromEnv(getenv)
	if err != nil {
		return "", err
	}
	idle, err := IdleInTransactionTimeoutFromEnv(getenv)
	if err != nil {
		return "", err
	}
	if dsn == "" {
		return "", nil
	}
	out, err := WithBoundsDSN(dsn, bound, idle)
	if errors.Is(err, errBadDSN) {
		return dsn, nil // the pool refuses an unreadable DSN when it opens, with the driver's message
	}
	return out, err
}

// DefaultBound is the lock wait bound of a process that sets none.
const DefaultBound = 10 * time.Second

// ValidateBound reports whether bound can be applied: PostgreSQL treats 0 as "wait forever",
// so a bound under one millisecond is refused.
func ValidateBound(bound time.Duration) error {
	if bound < time.Millisecond {
		return fmt.Errorf("lock timeout %v must be at least 1ms", bound)
	}
	return nil
}

// EnvIdleInTransactionTimeout names the setting of how long a connection of the process may stay idle
// inside a transaction before PostgreSQL ends its session, which rolls the transaction back and frees its locks.
const EnvIdleInTransactionTimeout = "ROBOTELOS_DB_IDLE_IN_TRANSACTION_TIMEOUT"

// DefaultIdleInTransactionTimeout equals DefaultBound: a writer queued behind a frozen holder of a lock
// gets the lock within its first lock wait.
const DefaultIdleInTransactionTimeout = 10 * time.Second

// The idle bound is refused outside these limits: zero turns the limit off, a few milliseconds would end
// ordinary transactions between two statements, and beyond an hour it bounds nothing a caller waits for.
const (
	MinIdleInTransactionTimeout = time.Second
	MaxIdleInTransactionTimeout = time.Hour
)

// IdleInTransactionTimeoutFromEnv reads ROBOTELOS_DB_IDLE_IN_TRANSACTION_TIMEOUT (a Go duration, default
// DefaultIdleInTransactionTimeout) and refuses what ValidateIdleInTransactionTimeout refuses.
func IdleInTransactionTimeoutFromEnv(getenv func(string) string) (time.Duration, error) {
	raw := strings.TrimSpace(getenv(EnvIdleInTransactionTimeout))
	if raw == "" {
		return DefaultIdleInTransactionTimeout, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", EnvIdleInTransactionTimeout, err)
	}
	if err := ValidateIdleInTransactionTimeout(d); err != nil {
		return 0, fmt.Errorf("%s: %w", EnvIdleInTransactionTimeout, err)
	}
	return d, nil
}

// ValidateIdleInTransactionTimeout reports whether d lies within MinIdleInTransactionTimeout and
// MaxIdleInTransactionTimeout.
func ValidateIdleInTransactionTimeout(d time.Duration) error {
	if d < MinIdleInTransactionTimeout || d > MaxIdleInTransactionTimeout {
		return fmt.Errorf("idle in transaction timeout %v must be between %v and %v",
			d, MinIdleInTransactionTimeout, MaxIdleInTransactionTimeout)
	}
	return nil
}
