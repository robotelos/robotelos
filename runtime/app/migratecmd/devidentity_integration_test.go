//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migratecmd

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/controlplane/accounts"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// devIdentityRig is a control database whose tables belong to a login that is no superuser, as with an external control database:
// row level security is forced on the owner too. It returns the owner's variables and the superuser URL of the schema.
func devIdentityRig(t *testing.T) (vars map[string]string, admin string) {
	t.Helper()
	admin = pgtest.EmptySchema(t, pgtest.BaseURL(t))
	if out, err := runErr(t, map[string]string{"ROBOTELOS_DATABASE_URL": admin}, "up", "control"); err != nil {
		t.Fatalf("up control = %q, %v", out, err)
	}
	owner := randomLogin(t)
	const ownerPW = "owner-pw-devidentity"
	root := pgtest.OpenDB(t, admin, 1)
	dropRoles(t, pgtest.OpenDB(t, pgtest.BaseURL(t), 1), owner)
	t.Cleanup(func() { _, _ = root.Exec(`DROP OWNED BY ` + owner) })
	mustExec(t, root,
		"CREATE ROLE "+owner+" LOGIN NOSUPERUSER NOBYPASSRLS PASSWORD '"+ownerPW+"'",
		`DO $$ DECLARE r record; BEGIN
			EXECUTE format('ALTER SCHEMA %I OWNER TO `+owner+`', current_schema());
			FOR r IN SELECT tablename FROM pg_tables WHERE schemaname = current_schema() LOOP
				EXECUTE format('ALTER TABLE %I OWNER TO `+owner+`', r.tablename);
			END LOOP; END $$`)
	return map[string]string{"ROBOTELOS_DATABASE_URL": urlAs(t, admin, owner, ownerPW), "ROBOTELOS_ENVIRONMENT": "development"}, admin
}

type seeded struct {
	users, identities, accounts, memberships int
	active                                   string
	userUpdated, identityAuth                string
}

func readSeeded(t *testing.T, admin, userID string) seeded {
	t.Helper()
	db := pgtest.OpenDB(t, admin, 1) // the superuser sees every row
	var s seeded
	for q, dst := range map[string]*int{
		`SELECT count(*) FROM robotelos_users WHERE user_id = $1`:                                                     &s.users,
		`SELECT count(*) FROM robotelos_external_identities WHERE user_id = $1 AND email_verified`:                    &s.identities,
		`SELECT count(*) FROM accounts WHERE primary_owner_user_id = $1 AND is_personal_account AND id = $1`:          &s.accounts,
		`SELECT count(*) FROM accounts_memberships WHERE user_id = $1 AND account_id = $1 AND account_role = 'owner'`: &s.memberships,
	} {
		if err := db.QueryRow(q, userID).Scan(dst); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	_ = db.QueryRow(`SELECT COALESCE(active_account_id::text, ''), updated_at::text FROM robotelos_users WHERE user_id = $1`, userID).Scan(&s.active, &s.userUpdated)
	_ = db.QueryRow(`SELECT last_authenticated_at::text FROM robotelos_external_identities WHERE user_id = $1`, userID).Scan(&s.identityAuth)
	return s
}

// dev-identity inserts what a first sign-in would, as an owner that is no superuser; a second run changes nothing; a sign-in through
// ProvisionIdentity with the seeded issuer and subject is that user.
func TestDevIdentitySeedsWhatAFirstSignInWouldAsANonSuperuserOwner(t *testing.T) {
	vars, admin := devIdentityRig(t)
	out, err := runErr(t, vars, devIdentityArgs()...)
	if err != nil {
		t.Fatalf("dev-identity = %q, %v", out, err)
	}
	first := readSeeded(t, admin, devUserID)
	if first.users != 1 || first.identities != 1 || first.accounts != 1 || first.memberships != 1 || first.active != devUserID {
		t.Fatalf("first run: %+v", first)
	}
	if strings.Contains(out, "owner-pw-devidentity") || strings.Contains(out, "postgres://") {
		t.Fatalf("the output holds the URL: %q", out)
	}
	out, err = runErr(t, vars, devIdentityArgs()...)
	if err != nil {
		t.Fatalf("second dev-identity = %q, %v", out, err)
	}
	if second := readSeeded(t, admin, devUserID); second != first {
		t.Fatalf("a second run changed rows:\nfirst  %+v\nsecond %+v", first, second)
	}
	if !strings.Contains(out, "nothing changed") {
		t.Errorf("the second run must say that nothing changed: %q", out)
	}

	pool, err := pgxpool.New(context.Background(), pgtest.WithParams(t, admin, "options", "-c role=robotelos_app"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	svc, err := accounts.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	user, err := svc.ProvisionIdentity(context.Background(), devIssuer, devSubject, devEmail, "Dev")
	if err != nil {
		t.Fatal(err)
	}
	if user.ID != devUserID {
		t.Fatalf("the sign-in of the seeded identity is user %s, want the seeded %s", user.ID, devUserID)
	}
	if after := readSeeded(t, admin, devUserID); after.users != 1 || after.accounts != 1 || after.memberships != 1 {
		t.Fatalf("the sign-in made more rows: %+v", after)
	}
}

// The same issuer and subject with another user id is refused, and nothing of that call is written.
func TestDevIdentityRefusesTheIdentityOfAnotherUser(t *testing.T) {
	vars, admin := devIdentityRig(t)
	if out, err := runErr(t, vars, devIdentityArgs()...); err != nil {
		t.Fatalf("%q, %v", out, err)
	}
	other := "1a2b3c4d-5e6f-4a7b-8c9d-0e1f2a3b4c5d"
	args := devIdentityArgs("--user-id", other)
	wantFailure(t, runCLI(t, vars, args...), args, "belongs to another user")
	if s := readSeeded(t, admin, other); s.users != 0 || s.accounts != 0 {
		t.Fatalf("the refused call wrote rows: %+v", s)
	}
}

// A control database seeded from another state directory holds a personal account with the same email for another user: the email
// is unique on accounts, so the seed is refused with a message that says what to do, and nothing is written.
func TestDevIdentityRefusesAnEmailThatAnotherUsersAccountHas(t *testing.T) {
	vars, admin := devIdentityRig(t)
	if out, err := runErr(t, vars, devIdentityArgs()...); err != nil {
		t.Fatalf("%q, %v", out, err)
	}
	other := "1a2b3c4d-5e6f-4a7b-8c9d-0e1f2a3b4c5d"
	args := devIdentityArgs("--user-id", other, "--subject", "9e8d7c6b-5a4f-4e3d-8c2b-1a0f9e8d7c6b")
	wantFailure(t, runCLI(t, vars, args...), args, "another state directory")
	if s := readSeeded(t, admin, other); s.users != 0 || s.identities != 0 || s.accounts != 0 {
		t.Fatalf("the refused call wrote rows: %+v", s)
	}
}
