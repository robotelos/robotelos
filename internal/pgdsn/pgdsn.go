// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package pgdsn adds the lock wait bound of a process to PostgreSQL connection strings. The bound
// travels as a startup parameter (lock_timeout), so it costs no round trip, and every pooled
// connection carries it. Packages outside runtime (the fleet agent) share it.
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

// optionBound matches a lock_timeout setting inside a libpq "options" value: "-c lock_timeout=5s",
// "-clock_timeout=5s" and "--lock_timeout=5s" (the dash form accepts a hyphen too).
var optionBound = regexp.MustCompile(`(?:-c\s*|--)lock[_-]timeout(?:=|\s+)\S+`)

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
	param := "lock_timeout=" + strconv.FormatInt(bound.Milliseconds(), 10)
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		return withURLParam(dsn, param)
	}
	return withKeyValueParam(dsn, param)
}

func stripBound(options string) string {
	return strings.Join(strings.Fields(optionBound.ReplaceAllString(options, "")), " ")
}

func withURLParam(dsn, param string) (string, error) {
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
			case "lock_timeout":
				continue
			case "options":
				val, err := url.QueryUnescape(v)
				if err != nil {
					return "", fmt.Errorf("%w: bad options value: %w", errBadDSN, err)
				}
				if val = stripBound(val); val == "" {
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
func withKeyValueParam(dsn, param string) (string, error) {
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
		case "lock_timeout":
			continue
		case "options":
			if v := stripBound(val.String()); v != "" {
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

// DSNFromEnv returns dsn with the bound of ROBOTELOS_DB_LOCK_TIMEOUT as a connection parameter. An
// empty dsn stays empty (the caller reports a missing URL itself).
func DSNFromEnv(getenv func(string) string, dsn string) (string, error) {
	bound, err := BoundFromEnv(getenv)
	if err != nil {
		return "", err
	}
	if dsn == "" {
		return "", nil
	}
	out, err := WithLockTimeoutDSN(dsn, bound)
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
