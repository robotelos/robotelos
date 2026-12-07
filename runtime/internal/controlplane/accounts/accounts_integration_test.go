//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package accounts

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/internal/pgtest"
)

func TestCreateTeamAccountCreatesOwnerMembershipAndScopesAccountList(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	schema := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir)
	admin := pgtest.OpenDB(t, schema.Admin, 2)
	firstUser := uuid.NewString()
	secondUser := uuid.NewString()
	for _, userID := range []string{firstUser, secondUser} {
		if _, err := admin.ExecContext(ctx, `INSERT INTO robotelos_users (user_id, email) VALUES ($1, $2)`, userID, userID+"@example.test"); err != nil {
			t.Fatalf("seed user %s: %v", userID, err)
		}
	}
	personalAccountID := uuid.NewString()
	if _, err := admin.ExecContext(ctx, `INSERT INTO accounts (id, primary_owner_user_id, name, is_personal_account) VALUES ($1, $2, 'Personal', true)`, personalAccountID, firstUser); err != nil {
		t.Fatalf("seed personal account: %v", err)
	}
	if _, err := admin.ExecContext(ctx, `INSERT INTO accounts_memberships (user_id, account_id, account_role) VALUES ($1, $2, 'owner')`, firstUser, personalAccountID); err != nil {
		t.Fatalf("seed personal account membership: %v", err)
	}

	pool, err := pgxpool.New(ctx, schema.App)
	if err != nil {
		t.Fatalf("open application pool: %v", err)
	}
	t.Cleanup(pool.Close)
	service, err := New(pool)
	if err != nil {
		t.Fatalf("create account service: %v", err)
	}
	provisionedUser, err := service.ProvisionIdentity(ctx, "https://idp.example.test", "first-login", "first-login@example.test", "First Login")
	if err != nil {
		t.Fatalf("provision first-login identity: %v", err)
	}
	provisionedProfile, err := service.CurrentUser(ctx, provisionedUser.ID)
	if err != nil {
		t.Fatalf("load first-login profile: %v", err)
	}
	if provisionedProfile.ActiveAccountID != provisionedUser.ID {
		t.Fatalf("first-login active account = %q, want personal account %q", provisionedProfile.ActiveAccountID, provisionedUser.ID)
	}

	firstTeamAccount, err := service.CreateTeamAccount(ctx, firstUser, "Design Team", "")
	if err != nil {
		t.Fatalf("create first team account: %v", err)
	}
	secondTeamAccount, err := service.CreateTeamAccount(ctx, secondUser, "Design Team", "")
	if err != nil {
		t.Fatalf("create second team account: %v", err)
	}
	if firstTeamAccount.Slug == secondTeamAccount.Slug {
		t.Fatalf("account slugs must be unique, both were %q", firstTeamAccount.Slug)
	}
	if firstTeamAccount.AccountRole != "owner" || firstTeamAccount.IsPersonalAccount {
		t.Fatalf("created team account should return owner scope, got %+v", firstTeamAccount)
	}

	firstAccounts, err := service.List(ctx, firstUser)
	if err != nil {
		t.Fatalf("list first user's accounts: %v", err)
	}
	if len(firstAccounts) != 2 {
		t.Fatalf("account list should include personal and team accounts, got %+v", firstAccounts)
	}
	firstTeamAccounts := make([]Account, 0, len(firstAccounts))
	for _, account := range firstAccounts {
		if !account.IsPersonalAccount {
			firstTeamAccounts = append(firstTeamAccounts, account)
		}
	}
	if len(firstTeamAccounts) != 1 || firstTeamAccounts[0].ID != firstTeamAccount.ID {
		t.Fatalf("first user's account list has unexpected team accounts: got %+v, want only %q", firstTeamAccounts, firstTeamAccount.ID)
	}
	secondAccounts, err := service.List(ctx, secondUser)
	if err != nil {
		t.Fatalf("list second user's accounts: %v", err)
	}
	if len(secondAccounts) != 1 || secondAccounts[0].ID != secondTeamAccount.ID {
		t.Fatalf("second user's account list crossed tenant scope: got %+v, want only %q", secondAccounts, secondTeamAccount.ID)
	}

	selected, err := service.SetActiveAccount(ctx, firstUser, firstTeamAccount.ID)
	if err != nil {
		t.Fatalf("set first user's active account: %v", err)
	}
	if selected.ID != firstTeamAccount.ID {
		t.Fatalf("selected account = %q, want %q", selected.ID, firstTeamAccount.ID)
	}
	currentUser, err := service.CurrentUser(ctx, firstUser)
	if err != nil {
		t.Fatalf("load first user profile: %v", err)
	}
	if currentUser.ActiveAccountID != firstTeamAccount.ID {
		t.Fatalf("persisted active account = %q, want %q", currentUser.ActiveAccountID, firstTeamAccount.ID)
	}
	if _, err := service.SetActiveAccount(ctx, secondUser, firstTeamAccount.ID); err != ErrAccountNotFound {
		t.Fatalf("non-member selection error = %v, want %v", err, ErrAccountNotFound)
	}
	var secondUserActiveAccount string
	if err := admin.QueryRowContext(ctx, `SELECT COALESCE(active_account_id::text, '') FROM robotelos_users WHERE user_id = $1`, secondUser).Scan(&secondUserActiveAccount); err != nil {
		t.Fatalf("read second user's active account: %v", err)
	}
	if secondUserActiveAccount != "" {
		t.Fatalf("failed selection changed second user's preference to %q", secondUserActiveAccount)
	}

	var ownerMemberships int
	if err := admin.QueryRowContext(ctx, `SELECT count(*) FROM accounts_memberships WHERE account_id = $1 AND user_id = $2 AND account_role = 'owner'`, firstTeamAccount.ID, firstUser).Scan(&ownerMemberships); err != nil {
		t.Fatalf("count first account owner membership: %v", err)
	}
	if ownerMemberships != 1 {
		t.Fatalf("created account must atomically include its owner membership, found %d", ownerMemberships)
	}
}

func TestMembersByAccountIDResolvesOnlyStableIDsForMembers(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	schema := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir)
	admin := pgtest.OpenDB(t, schema.Admin, 2)
	owner, outsider := uuid.NewString(), uuid.NewString()
	for _, userID := range []string{owner, outsider} {
		if _, err := admin.ExecContext(ctx, `INSERT INTO robotelos_users (user_id, email) VALUES ($1, $2)`, userID, userID+"@example.test"); err != nil {
			t.Fatalf("seed user %s: %v", userID, err)
		}
	}
	pool, err := pgxpool.New(ctx, schema.App)
	if err != nil {
		t.Fatalf("open application pool: %v", err)
	}
	t.Cleanup(pool.Close)
	service, err := New(pool)
	if err != nil {
		t.Fatalf("create account service: %v", err)
	}
	team, err := service.CreateTeamAccount(ctx, owner, "Northwind", "")
	if err != nil {
		t.Fatalf("create team account: %v", err)
	}

	members, err := service.MembersByAccountID(ctx, owner, team.ID)
	if err != nil {
		t.Fatalf("load members by ID: %v", err)
	}
	if members.Account.ID != team.ID || len(members.Members) != 1 || !members.Members[0].IsOwner || !members.CanInvite {
		t.Fatalf("members by ID = %+v", members)
	}
	if _, err := service.MembersByAccountID(ctx, owner, team.Slug); err != ErrAccountNotFound {
		t.Fatalf("slug lookup error = %v, want %v (slugs are no longer accepted)", err, ErrAccountNotFound)
	}
	if _, err := service.MembersByAccountID(ctx, outsider, team.ID); err != ErrAccountNotFound {
		t.Fatalf("non-member lookup error = %v, want %v", err, ErrAccountNotFound)
	}
}

func TestUpdatePersonalAccountChangesNameAndPictureForOwnerOnly(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	schema := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir)
	admin := pgtest.OpenDB(t, schema.Admin, 2)
	userID := uuid.NewString()
	if _, err := admin.ExecContext(ctx, `INSERT INTO robotelos_users (user_id, email, display_name) VALUES ($1, $2, 'Alex')`, userID, userID+"@example.test"); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	personalID := uuid.NewString()
	if _, err := admin.ExecContext(ctx, `INSERT INTO accounts (id, primary_owner_user_id, name, is_personal_account) VALUES ($1, $2, 'Alex', true)`, personalID, userID); err != nil {
		t.Fatalf("seed personal account: %v", err)
	}
	if _, err := admin.ExecContext(ctx, `INSERT INTO accounts_memberships (user_id, account_id, account_role) VALUES ($1, $2, 'owner')`, userID, personalID); err != nil {
		t.Fatalf("seed personal membership: %v", err)
	}

	pool, err := pgxpool.New(ctx, schema.App)
	if err != nil {
		t.Fatalf("open application pool: %v", err)
	}
	t.Cleanup(pool.Close)
	service, err := New(pool)
	if err != nil {
		t.Fatalf("create account service: %v", err)
	}

	nextName := "Alex Example"
	updated, err := service.UpdatePersonalAccount(ctx, userID, &nextName, nil)
	if err != nil {
		t.Fatalf("update personal name: %v", err)
	}
	if updated.Name != nextName || updated.ID != personalID || !updated.IsPersonalAccount {
		t.Fatalf("updated account = %+v", updated)
	}

	picture := "https://cdn.example.test/alex.png"
	updated, err = service.UpdatePersonalAccount(ctx, userID, nil, &picture)
	if err != nil {
		t.Fatalf("update personal picture: %v", err)
	}
	if updated.PictureURL != picture {
		t.Fatalf("picture_url = %q, want %q", updated.PictureURL, picture)
	}

	listed, err := service.List(ctx, userID)
	if err != nil {
		t.Fatalf("list accounts: %v", err)
	}
	var personal Account
	for _, account := range listed {
		if account.IsPersonalAccount {
			personal = account
			break
		}
	}
	if personal.Name != nextName || personal.PictureURL != picture {
		t.Fatalf("listed personal account = %+v", personal)
	}

	bad := "http://insecure.example.test/a.png"
	if _, err := service.UpdatePersonalAccount(ctx, userID, nil, &bad); err != ErrInvalidPictureURL {
		t.Fatalf("insecure picture error = %v, want %v", err, ErrInvalidPictureURL)
	}
}

func TestDeletePersonalAccountRemovesUserWhenNotTeamOwner(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	schema := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir)
	admin := pgtest.OpenDB(t, schema.Admin, 2)
	userID := uuid.NewString()
	email := userID + "@example.test"
	if _, err := admin.ExecContext(ctx, `INSERT INTO robotelos_users (user_id, email, display_name) VALUES ($1, $2, 'To Delete')`, userID, email); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	personalID := uuid.NewString()
	if _, err := admin.ExecContext(ctx, `INSERT INTO accounts (id, primary_owner_user_id, name, is_personal_account) VALUES ($1, $2, 'Personal', true)`, personalID, userID); err != nil {
		t.Fatalf("seed personal account: %v", err)
	}
	if _, err := admin.ExecContext(ctx, `INSERT INTO accounts_memberships (user_id, account_id, account_role) VALUES ($1, $2, 'owner')`, userID, personalID); err != nil {
		t.Fatalf("seed personal membership: %v", err)
	}

	pool, err := pgxpool.New(ctx, schema.App)
	if err != nil {
		t.Fatalf("open application pool: %v", err)
	}
	t.Cleanup(pool.Close)
	service, err := New(pool)
	if err != nil {
		t.Fatalf("create account service: %v", err)
	}

	if err := service.DeletePersonalAccount(ctx, userID, "wrong@example.test"); err != ErrDeleteEmailMismatch {
		t.Fatalf("wrong email error = %v, want %v", err, ErrDeleteEmailMismatch)
	}
	if err := service.DeletePersonalAccount(ctx, userID, email); err != nil {
		t.Fatalf("delete personal account: %v", err)
	}
	var remaining int
	if err := admin.QueryRowContext(ctx, `SELECT count(*) FROM robotelos_users WHERE user_id = $1`, userID).Scan(&remaining); err != nil {
		t.Fatalf("count user: %v", err)
	}
	if remaining != 0 {
		t.Fatalf("user row count = %d, want 0", remaining)
	}
}

type recordingIdentityDeleter struct {
	calls []struct{ issuer, subject string }
}

func (r *recordingIdentityDeleter) DeleteIdentityUser(_ context.Context, issuer, subject string) error {
	r.calls = append(r.calls, struct{ issuer, subject string }{issuer, subject})
	return nil
}

func TestDeletePersonalAccountRequiresIdentityDeleterWhenExternallyLinked(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	schema := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir)
	admin := pgtest.OpenDB(t, schema.Admin, 2)
	userID := uuid.NewString()
	email := userID + "@example.test"
	if _, err := admin.ExecContext(ctx, `INSERT INTO robotelos_users (user_id, email) VALUES ($1, $2)`, userID, email); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	personalID := uuid.NewString()
	if _, err := admin.ExecContext(ctx, `INSERT INTO accounts (id, primary_owner_user_id, name, is_personal_account) VALUES ($1, $2, 'Personal', true)`, personalID, userID); err != nil {
		t.Fatalf("seed personal account: %v", err)
	}
	if _, err := admin.ExecContext(ctx, `INSERT INTO accounts_memberships (user_id, account_id, account_role) VALUES ($1, $2, 'owner')`, userID, personalID); err != nil {
		t.Fatalf("seed personal membership: %v", err)
	}
	if _, err := admin.ExecContext(ctx, `INSERT INTO robotelos_external_identities (issuer, subject, user_id, email) VALUES ('https://idp.example.test', 'kc-1', $1, $2)`, userID, email); err != nil {
		t.Fatalf("seed external identity: %v", err)
	}

	pool, err := pgxpool.New(ctx, schema.App)
	if err != nil {
		t.Fatalf("open application pool: %v", err)
	}
	t.Cleanup(pool.Close)
	service, err := New(pool)
	if err != nil {
		t.Fatalf("create account service: %v", err)
	}
	if err := service.DeletePersonalAccount(ctx, userID, email); err != ErrIdentityDeletionNotConfigured {
		t.Fatalf("delete error = %v, want %v", err, ErrIdentityDeletionNotConfigured)
	}
}

func TestDeletePersonalAccountInvokesIdentityDeleterAfterDatabaseRemoval(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	schema := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir)
	admin := pgtest.OpenDB(t, schema.Admin, 2)
	userID := uuid.NewString()
	email := userID + "@example.test"
	const issuer = "https://idp.example.test/realms/robotelos"
	const subject = "kc-subject-1"
	if _, err := admin.ExecContext(ctx, `INSERT INTO robotelos_users (user_id, email) VALUES ($1, $2)`, userID, email); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	personalID := uuid.NewString()
	if _, err := admin.ExecContext(ctx, `INSERT INTO accounts (id, primary_owner_user_id, name, is_personal_account) VALUES ($1, $2, 'Personal', true)`, personalID, userID); err != nil {
		t.Fatalf("seed personal account: %v", err)
	}
	if _, err := admin.ExecContext(ctx, `INSERT INTO accounts_memberships (user_id, account_id, account_role) VALUES ($1, $2, 'owner')`, userID, personalID); err != nil {
		t.Fatalf("seed personal membership: %v", err)
	}
	if _, err := admin.ExecContext(ctx, `INSERT INTO robotelos_external_identities (issuer, subject, user_id, email) VALUES ($1, $2, $3, $4)`, issuer, subject, userID, email); err != nil {
		t.Fatalf("seed external identity: %v", err)
	}

	pool, err := pgxpool.New(ctx, schema.App)
	if err != nil {
		t.Fatalf("open application pool: %v", err)
	}
	t.Cleanup(pool.Close)
	recorder := &recordingIdentityDeleter{}
	service, err := New(pool, WithIdentityDeleter(recorder))
	if err != nil {
		t.Fatalf("create account service: %v", err)
	}
	if err := service.DeletePersonalAccount(ctx, userID, email); err != nil {
		t.Fatalf("delete personal account: %v", err)
	}
	if len(recorder.calls) != 1 || recorder.calls[0].issuer != issuer || recorder.calls[0].subject != subject {
		t.Fatalf("identity deleter calls = %+v", recorder.calls)
	}
}

func TestDeletePersonalAccountBlocksWhenUserOwnsTeamAccount(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	schema := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir)
	admin := pgtest.OpenDB(t, schema.Admin, 2)
	userID := uuid.NewString()
	email := userID + "@example.test"
	if _, err := admin.ExecContext(ctx, `INSERT INTO robotelos_users (user_id, email) VALUES ($1, $2)`, userID, email); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	personalID := uuid.NewString()
	teamID := uuid.NewString()
	if _, err := admin.ExecContext(ctx, `INSERT INTO accounts (id, primary_owner_user_id, name, is_personal_account) VALUES ($1, $2, 'Personal', true)`, personalID, userID); err != nil {
		t.Fatalf("seed personal account: %v", err)
	}
	if _, err := admin.ExecContext(ctx, `INSERT INTO accounts (id, primary_owner_user_id, name, is_personal_account, slug) VALUES ($1, $2, 'Team', false, 'team-a')`, teamID, userID); err != nil {
		t.Fatalf("seed accounts: %v", err)
	}
	for _, row := range []struct{ account, role string }{
		{personalID, "owner"},
		{teamID, "owner"},
	} {
		if _, err := admin.ExecContext(ctx, `INSERT INTO accounts_memberships (user_id, account_id, account_role) VALUES ($1, $2, $3)`, userID, row.account, row.role); err != nil {
			t.Fatalf("seed membership: %v", err)
		}
	}

	pool, err := pgxpool.New(ctx, schema.App)
	if err != nil {
		t.Fatalf("open application pool: %v", err)
	}
	t.Cleanup(pool.Close)
	service, err := New(pool)
	if err != nil {
		t.Fatalf("create account service: %v", err)
	}
	if err := service.DeletePersonalAccount(ctx, userID, email); err != ErrDeleteTeamOwner {
		t.Fatalf("delete error = %v, want %v", err, ErrDeleteTeamOwner)
	}
	var remaining int
	if err := admin.QueryRowContext(ctx, `SELECT count(*) FROM robotelos_users WHERE user_id = $1`, userID).Scan(&remaining); err != nil {
		t.Fatalf("count user: %v", err)
	}
	if remaining != 1 {
		t.Fatalf("user should still exist, count = %d", remaining)
	}
}

func TestDeletePersonalAccountBlocksWhenUserOwnsPersonalPersona(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	schema := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir)
	admin := pgtest.OpenDB(t, schema.Admin, 2)
	userID := uuid.NewString()
	email := userID + "@example.test"
	if _, err := admin.ExecContext(ctx, `INSERT INTO robotelos_users (user_id, email) VALUES ($1, $2)`, userID, email); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	personalID := uuid.NewString()
	if _, err := admin.ExecContext(ctx, `INSERT INTO accounts (id, primary_owner_user_id, name, is_personal_account) VALUES ($1, $2, 'Personal', true)`, personalID, userID); err != nil {
		t.Fatalf("seed personal account: %v", err)
	}
	if _, err := admin.ExecContext(ctx, `INSERT INTO accounts_memberships (user_id, account_id, account_role) VALUES ($1, $2, 'owner')`, userID, personalID); err != nil {
		t.Fatalf("seed personal membership: %v", err)
	}
	if _, err := admin.ExecContext(ctx, `
		INSERT INTO personas (account_id, scope, owner_user_id, name, tone, knowledge_level, emotional_state)
		VALUES ($1, 'personal', $2, 'Tester', 'Professional', 'Beginner', 'Neutral')`, personalID, userID); err != nil {
		t.Fatalf("seed persona: %v", err)
	}

	pool, err := pgxpool.New(ctx, schema.App)
	if err != nil {
		t.Fatalf("open application pool: %v", err)
	}
	t.Cleanup(pool.Close)
	service, err := New(pool)
	if err != nil {
		t.Fatalf("create account service: %v", err)
	}
	if err := service.DeletePersonalAccount(ctx, userID, email); err != ErrDeleteBlockedByOwnedResource {
		t.Fatalf("delete error = %v, want %v", err, ErrDeleteBlockedByOwnedResource)
	}
}

func TestDeletePersonalAccountBlocksWhenUserOwnsPersonalMockUser(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	schema := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir)
	admin := pgtest.OpenDB(t, schema.Admin, 2)
	userID := uuid.NewString()
	email := userID + "@example.test"
	if _, err := admin.ExecContext(ctx, `INSERT INTO robotelos_users (user_id, email) VALUES ($1, $2)`, userID, email); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	personalID := uuid.NewString()
	if _, err := admin.ExecContext(ctx, `INSERT INTO accounts (id, primary_owner_user_id, name, is_personal_account) VALUES ($1, $2, 'Personal', true)`, personalID, userID); err != nil {
		t.Fatalf("seed personal account: %v", err)
	}
	if _, err := admin.ExecContext(ctx, `INSERT INTO accounts_memberships (user_id, account_id, account_role) VALUES ($1, $2, 'owner')`, userID, personalID); err != nil {
		t.Fatalf("seed personal membership: %v", err)
	}
	if _, err := admin.ExecContext(ctx, `
		INSERT INTO mock_users (account_id, scope, owner_user_id, name, user_id, actor_kind)
		VALUES ($1, 'personal', $2, 'Customer', 'cust-1', 'customer')`, personalID, userID); err != nil {
		t.Fatalf("seed mock user: %v", err)
	}

	pool, err := pgxpool.New(ctx, schema.App)
	if err != nil {
		t.Fatalf("open application pool: %v", err)
	}
	t.Cleanup(pool.Close)
	service, err := New(pool)
	if err != nil {
		t.Fatalf("create account service: %v", err)
	}
	if err := service.DeletePersonalAccount(ctx, userID, email); err != ErrDeleteBlockedByOwnedResource {
		t.Fatalf("delete error = %v, want %v", err, ErrDeleteBlockedByOwnedResource)
	}
}

func TestDeletePersonalAccountSkipsNonMatchingExternalIssuer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	schema := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir)
	admin := pgtest.OpenDB(t, schema.Admin, 2)
	userID := uuid.NewString()
	email := userID + "@example.test"
	const primaryIssuer = "https://idp.example.test/realms/robotelos"
	const primarySubject = "kc-primary"
	if _, err := admin.ExecContext(ctx, `INSERT INTO robotelos_users (user_id, email) VALUES ($1, $2)`, userID, email); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	personalID := uuid.NewString()
	if _, err := admin.ExecContext(ctx, `INSERT INTO accounts (id, primary_owner_user_id, name, is_personal_account) VALUES ($1, $2, 'Personal', true)`, personalID, userID); err != nil {
		t.Fatalf("seed personal account: %v", err)
	}
	if _, err := admin.ExecContext(ctx, `INSERT INTO accounts_memberships (user_id, account_id, account_role) VALUES ($1, $2, 'owner')`, userID, personalID); err != nil {
		t.Fatalf("seed personal membership: %v", err)
	}
	for _, row := range []struct{ issuer, subject string }{
		{primaryIssuer, primarySubject},
		{"https://other-idp.example.test/", "other-subject"},
	} {
		if _, err := admin.ExecContext(ctx, `INSERT INTO robotelos_external_identities (issuer, subject, user_id, email) VALUES ($1, $2, $3, $4)`, row.issuer, row.subject, userID, email); err != nil {
			t.Fatalf("seed external identity: %v", err)
		}
	}

	pool, err := pgxpool.New(ctx, schema.App)
	if err != nil {
		t.Fatalf("open application pool: %v", err)
	}
	t.Cleanup(pool.Close)
	recorder := &recordingIdentityDeleter{}
	service, err := New(pool, WithIdentityDeleter(recorder), WithIdentityIssuer(primaryIssuer))
	if err != nil {
		t.Fatalf("create account service: %v", err)
	}
	if err := service.DeletePersonalAccount(ctx, userID, email); err != nil {
		t.Fatalf("delete personal account: %v", err)
	}
	if len(recorder.calls) != 1 || recorder.calls[0].issuer != primaryIssuer || recorder.calls[0].subject != primarySubject {
		t.Fatalf("identity deleter calls = %+v", recorder.calls)
	}
}

// A page hides what a caller cannot use, so an account carries the permissions of the caller's role in it.
func TestAccountsCarryThePermissionsOfTheCallersRole(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	schema := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir)
	admin := pgtest.OpenDB(t, schema.Admin, 2)
	owner, developer := uuid.NewString(), uuid.NewString()
	for _, id := range []string{owner, developer} {
		if _, err := admin.ExecContext(ctx, `INSERT INTO robotelos_users (user_id, email) VALUES ($1, $2)`, id, id+"@example.test"); err != nil {
			t.Fatal(err)
		}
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
	team, err := service.CreateTeamAccount(ctx, owner, "Acme", "")
	if err != nil {
		t.Fatal(err)
	}
	has := func(list []string, p string) bool {
		for _, x := range list {
			if x == p {
				return true
			}
		}
		return false
	}
	if !has(team.Permissions, "usage.read") {
		t.Fatalf("the creating owner has %v, want usage.read", team.Permissions)
	}
	if _, err := admin.ExecContext(ctx, `INSERT INTO accounts_memberships (user_id, account_id, account_role) VALUES ($1, $2, 'developer')`, developer, team.ID); err != nil {
		t.Fatal(err)
	}
	listed, err := service.List(ctx, developer)
	if err != nil || len(listed) != 1 {
		t.Fatalf("list = %v, %v", listed, err)
	}
	if has(listed[0].Permissions, "usage.read") || !has(listed[0].Permissions, "invites.manage") {
		t.Fatalf("a developer has %v, want invites.manage and not usage.read", listed[0].Permissions)
	}
	ownerList, _ := service.List(ctx, owner)
	if len(ownerList) != 1 || !has(ownerList[0].Permissions, "usage.read") {
		t.Fatalf("the owner has %v", ownerList)
	}
}

func TestAnAccountHasAnAudienceChosenAtCreation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	schema := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir)
	admin := pgtest.OpenDB(t, schema.Admin, 2)
	owner := uuid.NewString()
	if _, err := admin.ExecContext(ctx, `INSERT INTO robotelos_users (user_id, email) VALUES ($1, $2)`, owner, owner+"@example.test"); err != nil {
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

	byDefault, err := service.CreateTeamAccount(ctx, owner, "Colleagues", "")
	if err != nil || byDefault.Audience != AudienceMembers {
		t.Fatalf("default audience: %+v, %v", byDefault, err)
	}
	shop, err := service.CreateTeamAccount(ctx, owner, "Shop", AudienceCustomers)
	if err != nil || shop.Audience != AudienceCustomers {
		t.Fatalf("customers audience: %+v, %v", shop, err)
	}
	if _, err := service.CreateTeamAccount(ctx, owner, "Odd", "everyone"); !errors.Is(err, ErrInvalidAudience) {
		t.Fatalf("an unknown audience must be refused, got %v", err)
	}
	if _, err := service.CreateTeamAccount(ctx, owner, "Odd", "Members"); !errors.Is(err, ErrInvalidAudience) {
		t.Fatalf("the audience is case sensitive, got %v", err)
	}

	listed, err := service.List(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, a := range listed {
		got[a.Name] = a.Audience
	}
	if got["Shop"] != AudienceCustomers || got["Colleagues"] != AudienceMembers {
		t.Fatalf("the list must carry the audience, got %v", got)
	}
	selected, err := service.SelectableAccount(ctx, owner, shop.ID)
	if err != nil || selected.Audience != AudienceCustomers {
		t.Fatalf("selected account: %+v, %v", selected, err)
	}
	if _, err := admin.ExecContext(ctx, `UPDATE accounts SET audience = 'members' WHERE id = $1`, shop.ID); err == nil {
		t.Fatal("the audience of an account must not change")
	}
}
