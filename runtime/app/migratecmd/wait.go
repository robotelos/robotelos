// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migratecmd

import (
	"context"
	"errors"
	"fmt"
	neturl "net/url"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robotelos/robotelos/internal/clikit"
)

// relationRe is a table name, optionally after its schema: what to_regclass resolves, in lower case only.
var relationRe = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}(\.[a-z_][a-z0-9_]{0,62})?$`)

// waitCheck is one condition of wait: a fixed SQL text whose only inputs are its arguments.
type waitCheck struct {
	what  string
	query string
	args  []any
}

// The predicates of the psql loops that wait replaces in the charts, with the names as arguments.
const (
	memberQuery   = `SELECT pg_has_role(current_user, $1, 'member')`
	relationQuery = `SELECT to_regclass($1::text) IS NOT NULL`
	columnQuery   = `SELECT EXISTS (SELECT 1 FROM pg_attribute WHERE attrelid = to_regclass($1::text) AND attname = $2 AND NOT attisdropped)`
)

// waitAttemptTimeout bounds one attempt (connect and the queries), so that a hanging connection is retried.
const waitAttemptTimeout = 10 * time.Second

// parseWaitChecks validates the names and turns them into checks; a bad name or no condition is a usage error.
func parseWaitChecks(memberOf, relations, columns []string) ([]waitCheck, error) {
	var out []waitCheck
	for _, g := range memberOf {
		if !identRe.MatchString(g) {
			return nil, clikit.Usagef("--member-of %q: a role name must match %s", g, identRe)
		}
		out = append(out, waitCheck{what: "member of " + g, query: memberQuery, args: []any{g}})
	}
	for _, r := range relations {
		if !relationRe.MatchString(r) {
			return nil, clikit.Usagef("--relation %q: use TABLE or SCHEMA.TABLE in lower case", r)
		}
		out = append(out, waitCheck{what: "relation " + r, query: relationQuery, args: []any{r}})
	}
	for _, c := range columns {
		i := strings.LastIndex(c, ".")
		if i < 0 || !relationRe.MatchString(c[:i]) || !identRe.MatchString(c[i+1:]) {
			return nil, clikit.Usagef("--column %q: use TABLE.COLUMN or SCHEMA.TABLE.COLUMN in lower case", c)
		}
		out = append(out, waitCheck{what: "column " + c, query: columnQuery, args: []any{c[:i], c[i+1:]}})
	}
	if len(out) == 0 {
		return nil, clikit.Usage(errors.New("wait needs at least one --member-of, --relation or --column: " + waitUsage))
	}
	return out, nil
}

func runWait(ctx context.Context, env Env, memberOf, relations, columns []string, wait time.Duration) error {
	checks, err := parseWaitChecks(memberOf, relations, columns)
	if err != nil {
		return err
	}
	if wait <= 0 {
		return clikit.Usagef("--wait %s: give a positive duration, such as 5m", wait)
	}
	url, err := databaseURL(env)
	if err != nil {
		return err
	}
	// A URL that does not parse is a configuration mistake. The parser's message may quote the URL, so none of it
	// is printed.
	if _, err := pgx.ParseConfig(url); err != nil {
		return clikit.Usagef("ROBOTELOS_DATABASE_URL is not a valid PostgreSQL connection string")
	}
	try := func(ctx context.Context) error { return checkOnce(ctx, url, checks) }
	return redact(url, waitUntil(ctx, try, wait, time.Second))
}

// conditionError is a condition that an attempt evaluated and found unmet (err nil) or could not evaluate (err, such
// as pg_has_role on a group that does not exist yet). A failed connection is not one: it says nothing about the
// conditions.
type conditionError struct {
	what string
	err  error
}

func (e *conditionError) Error() string {
	if e.err == nil {
		return e.what + ": not yet"
	}
	return e.what + ": " + e.err.Error()
}

func (e *conditionError) Unwrap() error { return e.err }

// waitUntil evaluates every check until all hold. A failed connection, a failed query (pg_has_role on a group that
// does not exist yet) and an unmet condition are all retried, until the deadline; then the last condition that did
// not hold is returned with the last error, so that a final failed connection does not hide which condition was unmet.
func waitUntil(ctx context.Context, try func(context.Context) error, wait, interval time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, wait+waitAttemptTimeout)
	defer cancel()
	deadline := time.Now().Add(wait)
	var cond *conditionError
	for {
		err := try(ctx)
		if err == nil {
			return nil
		}
		var c *conditionError
		if errors.As(err, &c) {
			cond = c
		}
		reason := err
		if cond != nil && c == nil {
			reason = fmt.Errorf("%w; last attempt: %w", cond, err)
		}
		if !time.Now().Before(deadline) {
			return fmt.Errorf("the database did not meet the wait conditions within %s: %w", wait, reason)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("the database did not meet the wait conditions: %w (last: %w)", ctx.Err(), reason)
		case <-time.After(min(interval, time.Until(deadline)+time.Millisecond)):
		}
	}
}

func checkOnce(ctx context.Context, url string, checks []waitCheck) error {
	ctx, cancel := context.WithTimeout(ctx, waitAttemptTimeout)
	defer cancel()
	d, err := openDatabase(ctx, url)
	if err != nil {
		return err
	}
	defer func() { _ = d.Close() }()
	for _, c := range checks {
		var ok bool
		if err := d.db.QueryRowContext(ctx, c.query, c.args...).Scan(&ok); err != nil {
			return &conditionError{what: c.what, err: err}
		}
		if !ok {
			return &conditionError{what: c.what}
		}
	}
	return nil
}

// redact returns err with the URL and its password hidden, wherever a driver may have quoted them. A usage error
// passes as it is: its text never holds the URL.
func redact(url string, err error) error {
	var exit *clikit.ExitError
	if err == nil || errors.As(err, &exit) {
		return err
	}
	secrets := []string{url}
	if cfg, perr := pgx.ParseConfig(url); perr == nil && cfg.Password != "" {
		secrets = append(secrets, cfg.Password)
	}
	if u, perr := neturl.Parse(url); perr == nil && u.User != nil {
		if pw, ok := u.User.Password(); ok && pw != "" {
			secrets = append(secrets, pw, neturl.QueryEscape(pw), neturl.PathEscape(pw))
		}
	}
	msg := err.Error()
	for _, s := range secrets {
		if s != "" {
			msg = strings.ReplaceAll(msg, s, "[redacted]")
		}
	}
	return errors.New(msg)
}
