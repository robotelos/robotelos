//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package accounts

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// A display name whose slug would look like an id is refused before any row is written, naming the display name and
// the rule (issue #230); the slug is not adjusted silently.
func TestATeamAccountWhoseSlugWouldLookLikeAnIdIsRefused(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	schema := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	admin := pgtest.OpenDB(t, schema.Admin, 2)
	user := uuid.NewString()
	if _, err := admin.ExecContext(ctx, `INSERT INTO robotelos_users (user_id, email) VALUES ($1, $2)`, user, user+"@example.test"); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, schema.App)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	service, err := New(pool)
	if err != nil {
		t.Fatal(err)
	}
	const display = "3F2A9C1E 7b4d 4e8a 9f10 2c5d6e7f8a9b"
	_, err = service.CreateTeamAccount(ctx, user, display, "")
	if !errors.Is(err, ErrSlugLooksLikeID) || !strings.Contains(err.Error(), core.NameIsNoIDRule) || !strings.Contains(err.Error(), display) {
		t.Fatalf("CreateTeamAccount(%q) = %v, want ErrSlugLooksLikeID naming the display name and the rule", display, err)
	}
	var n int
	if err := admin.QueryRowContext(ctx, `SELECT count(*) FROM accounts WHERE primary_owner_user_id = $1 AND NOT is_personal_account`, user).Scan(&n); err != nil || n != 0 {
		t.Fatalf("team accounts written by a refused create: %d, %v", n, err)
	}
	if _, err := service.CreateTeamAccount(ctx, user, "3f2a9c1e 7b4d 4e8a 9f10 2c5d6e7f8a9", ""); err != nil {
		t.Fatalf("a display name that only comes near an id = %v", err)
	}
}
