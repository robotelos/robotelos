// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migratecmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

const (
	rotateParticipation = "rotate-participation-epoch"
	unknownEpoch        = "it is unknown whether the new participation epoch is set"
)

// No connection means that nothing was sent: the command does not say that the outcome is unknown.
func TestRotateParticipationEpochFailsWithoutTheURLWhenTheDatabaseIsUnreachable(t *testing.T) {
	const marker = "MARKER-PW-epoch-7d2a"
	vars := map[string]string{"ROBOTELOS_DATABASE_URL": "postgres://robotelos:" + marker + "@127.0.0.1:1/x"}
	args := []string{rotateParticipation, "--yes"}
	r := runCLI(t, vars, args...)
	wantFailure(t, r, args, "ping PostgreSQL")
	if strings.Contains(r.stdout, marker) || strings.Contains(r.stdout, "postgres://") || strings.Contains(r.stdout, "unknown whether") {
		t.Fatalf("stdout = %q", r.stdout)
	}
}

// Only an answer of PostgreSQL that refuses the statement proves that nothing changed.
func TestRotateErrorIsUnknownUnlessPostgreSQLRefused(t *testing.T) {
	pg := func(code string) error { return fmt.Errorf("query: %w", &pgconn.PgError{Code: code, Message: "m"}) }
	for _, c := range []struct {
		name    string
		err     error
		unknown bool
		want    string
	}{
		{"the connection was lost", io.ErrUnexpectedEOF, true, unknownEpoch},
		{"the time of the command is over", context.DeadlineExceeded, true, unknownEpoch},
		{"08006 connection failure", pg("08006"), true, unknownEpoch},
		{"57P01 the session was ended", pg("57P01"), true, unknownEpoch},
		{"57014 canceled", pg("57014"), true, unknownEpoch},
		{"42P01 no table", pg("42P01"), false, "no participation tables"},
		{"42501 no right", pg("42501"), false, "refused"},
		{"25006 read-only", pg("25006"), false, "refused"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := rotateError(c.err)
			if !strings.Contains(got.Error(), c.want) || strings.Contains(got.Error(), unknownEpoch) != c.unknown {
				t.Fatalf("error = %q, want %q, unknown %v", got, c.want, c.unknown)
			}
			if c.unknown && !strings.Contains(got.Error(), "run the command again while the controllers are stopped") {
				t.Fatalf("error = %q, want what to do", got)
			}
			if !errors.Is(got, c.err) {
				t.Fatalf("error = %q does not wrap its cause", got)
			}
		})
	}
}
