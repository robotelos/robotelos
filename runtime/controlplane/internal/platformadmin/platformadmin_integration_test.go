//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformadmin_test

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/controlplane/accounts"
	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/platformadmin"
	"github.com/robotelos/robotelos/runtime/controlplane/platformtest/stack"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
)

func TestMain(m *testing.M) { os.Exit(platformtest.Run(m)) }

func TestTheDashboardCountsAccountsForAnAdministratorOnly(t *testing.T) {
	env := platformtest.New(t)
	svc := platformadmin.New(env.Control, func(id string) bool { return id == adminID })
	before, err := svc.Dashboard(env.Ctx(), adminID)
	if err != nil {
		t.Fatal(err)
	}

	account := env.NewAccount()
	after, err := svc.Dashboard(env.Ctx(), adminID)
	if err != nil {
		t.Fatal(err)
	}
	if got := (after.Accounts - before.Accounts) + (after.TeamAccounts - before.TeamAccounts); got != 1 {
		t.Fatalf("one account was added and the counts moved by %d: before %+v, after %+v", got, before, after)
	}

	// A member of an account, even its owner, is not a platform administrator.
	if _, err := svc.Dashboard(env.Ctx(), account.Owner.ID); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("an account owner reads the dashboard: %v, want forbidden", err)
	}
}

func TestAdministratorsListAndReadAccountsAcrossTenants(t *testing.T) {
	env := platformtest.New(t)
	svc := platformadmin.New(env.Control, func(id string) bool { return id == adminID })
	first, second := env.NewAccount(), env.NewAccount()
	developer := first.NewMember("developer")

	if _, err := svc.ListAccounts(env.Ctx(), first.Owner.ID, platformadmin.AccountQuery{Type: "all", Page: 1, PageSize: 10}); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("an account owner lists accounts: %v, want forbidden", err)
	}
	if _, err := svc.Account(env.Ctx(), first.Owner.ID, first.ID); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("an account owner reads an account: %v, want forbidden", err)
	}

	all, err := svc.ListAccounts(env.Ctx(), adminID, platformadmin.AccountQuery{Type: "all", Page: 1, PageSize: 100})
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]platformadmin.AccountSummary{}
	for _, a := range all.Accounts {
		found[a.ID] = a
	}
	if a, ok := found[first.ID]; !ok || a.Members != 2 || a.OwnerEmail != first.Owner.Email || a.Personal || a.Slug == "" {
		t.Fatalf("the first account in the list: %+v (found %v)", a, ok)
	}
	if _, ok := found[second.ID]; !ok || all.Total < 2 {
		t.Fatalf("the second account is not listed: total %d", all.Total)
	}

	one, err := svc.ListAccounts(env.Ctx(), adminID, platformadmin.AccountQuery{Type: "team", Page: 1, PageSize: 1})
	if err != nil || len(one.Accounts) != 1 || one.Total < 2 {
		t.Fatalf("a page of one: %+v, %v", one, err)
	}
	next, err := svc.ListAccounts(env.Ctx(), adminID, platformadmin.AccountQuery{Type: "team", Page: 2, PageSize: 1})
	if err != nil || len(next.Accounts) != 1 || next.Accounts[0].ID == one.Accounts[0].ID {
		t.Fatalf("the next page repeats the first: %+v, %v", next, err)
	}
	searched, err := svc.ListAccounts(env.Ctx(), adminID, platformadmin.AccountQuery{Type: "all", Query: first.Owner.Email, Page: 1, PageSize: 10})
	if err != nil || len(searched.Accounts) != 1 || searched.Accounts[0].ID != first.ID {
		t.Fatalf("a search by owner email: %+v, %v", searched, err)
	}
	if _, err := svc.ListAccounts(env.Ctx(), adminID, platformadmin.AccountQuery{Type: "service", Page: 1, PageSize: 10}); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("an unknown account type: %v, want invalid", err)
	}
	if _, err := svc.ListAccounts(env.Ctx(), adminID, platformadmin.AccountQuery{Type: "all", Page: 0, PageSize: 10}); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("page zero: %v, want invalid", err)
	}

	detail, err := svc.Account(env.Ctx(), adminID, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	roles := map[string]string{}
	var primary string
	for _, m := range detail.Members {
		roles[m.UserID] = m.Role
		if m.IsPrimaryOwner {
			primary = m.UserID
		}
	}
	if roles[first.Owner.ID] != "owner" || roles[developer.ID] != "developer" || primary != first.Owner.ID || detail.Account.Members != 2 {
		t.Fatalf("the members of the account: %+v", detail)
	}
	if _, err := svc.Account(env.Ctx(), adminID, "00000000-0000-0000-0000-00000000dead"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("an account that does not exist: %v, want not found", err)
	}
	if _, err := svc.Account(env.Ctx(), adminID, "not-a-uuid"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("an id that is not a uuid: %v, want not found", err)
	}
}

func TestAdministratorsChooseTheKindOfATeamAccount(t *testing.T) {
	env := platformtest.New(t)
	svc := platformadmin.New(env.Control, func(id string) bool { return id == adminID })
	owner := env.NewAccount()
	for _, tc := range []struct{ kind, want string }{{"", "members"}, {"members", "members"}, {"customers", "customers"}} {
		slug := "kind-" + tc.want + "-" + owner.ID[:6] + tc.kind
		created, err := svc.CreateTeamAccount(env.Ctx(), adminID, platformadmin.NewTeamAccount{Name: "K", Slug: slug, OwnerEmail: owner.Owner.Email, Kind: tc.kind})
		if err != nil {
			t.Fatalf("kind %q: %v", tc.kind, err)
		}
		if env.Count(`SELECT count(*) FROM accounts WHERE id = $1 AND kind = $2`, created.ID, tc.want) != 1 {
			t.Fatalf("kind %q: the account is not stored as %q", tc.kind, tc.want)
		}
	}
	if _, err := svc.CreateTeamAccount(env.Ctx(), adminID, platformadmin.NewTeamAccount{Name: "K", Slug: "kind-bad-" + owner.ID[:6], OwnerEmail: owner.Owner.Email, Kind: "audience"}); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("an unknown kind: %v, want invalid", err)
	}
}

func TestAdministratorsCreateTeamAccountsAndInviteMembers(t *testing.T) {
	env := platformtest.New(t)
	svc := platformadmin.New(env.Control, func(id string) bool { return id == adminID })
	existing := env.NewAccount()
	slug := "walnut-" + existing.ID[:8]

	if _, err := svc.CreateTeamAccount(env.Ctx(), existing.Owner.ID, platformadmin.NewTeamAccount{Name: "Walnut", Slug: slug, OwnerEmail: existing.Owner.Email}); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("an account owner creates a team account for the platform: %v, want forbidden", err)
	}
	created, err := svc.CreateTeamAccount(env.Ctx(), adminID, platformadmin.NewTeamAccount{Name: "Walnut", Slug: slug, OwnerEmail: existing.Owner.Email})
	if err != nil {
		t.Fatal(err)
	}
	if created.Slug != slug || created.Personal || created.OwnerUserID != existing.Owner.ID || created.Members != 1 {
		t.Fatalf("the new team account: %+v", created)
	}
	trail := env.Count(`SELECT count(*) FROM audit_events WHERE account_id = $1 AND action = 'platform.account.create' AND actor_user_id = $2`, created.ID, adminID)
	if trail != 1 {
		t.Fatalf("audit entries of the creation: %d, want 1", trail)
	}
	if _, err := svc.CreateTeamAccount(env.Ctx(), adminID, platformadmin.NewTeamAccount{Name: "Again", Slug: slug, OwnerEmail: existing.Owner.Email}); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("a slug in use: %v, want conflict", err)
	}
	if _, err := svc.CreateTeamAccount(env.Ctx(), adminID, platformadmin.NewTeamAccount{Name: "Ghost", Slug: slug + "-ghost", OwnerEmail: "nobody@example.test"}); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("an owner who is no user: %v, want invalid", err)
	}
	if _, err := svc.CreateTeamAccount(env.Ctx(), adminID, platformadmin.NewTeamAccount{Name: "Bad", Slug: "Bad Slug!", OwnerEmail: existing.Owner.Email}); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("a malformed slug: %v, want invalid", err)
	}
	// Issue #230: a slug shaped like an id is refused before the database function runs, naming the rule.
	uuidSlug := "3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9b"
	if _, err := svc.CreateTeamAccount(env.Ctx(), adminID, platformadmin.NewTeamAccount{Name: "Id", Slug: uuidSlug, OwnerEmail: existing.Owner.Email}); !errors.Is(err, core.ErrInvalid) || !strings.Contains(err.Error(), core.NameIsNoIDRule) {
		t.Fatalf("a slug like an id: %v, want invalid naming the rule", err)
	}
	if n := env.Count(`SELECT count(*) FROM accounts WHERE slug = $1`, uuidSlug); n != 0 {
		t.Fatalf("a refused slug wrote %d accounts", n)
	}

	if _, _, err := svc.Invite(env.Ctx(), existing.Owner.ID, created.ID, "new.person@example.test", "developer"); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("an account owner invites through the platform: %v, want forbidden", err)
	}
	invitation, token, err := svc.Invite(env.Ctx(), adminID, created.ID, "New.Person@Example.test", "developer")
	if err != nil {
		t.Fatal(err)
	}
	if token == "" || invitation.Email != "new.person@example.test" || invitation.Role != "developer" || invitation.AccountID != created.ID || invitation.ExpiresAt.IsZero() {
		t.Fatalf("the invitation: %+v token %q", invitation, token)
	}
	// The raw token is what the person is given; only its hash is stored, and the account's own preview accepts it.
	accountsSvc, err := accounts.New(env.App)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := accountsSvc.GetInvitation(env.Ctx(), token)
	if err != nil || preview.AccountID != created.ID || preview.Role != "developer" {
		t.Fatalf("the preview of the invitation by its token: %+v, %v", preview, err)
	}
	// Inviting the same email again replaces the pending invitation.
	again, token2, err := svc.Invite(env.Ctx(), adminID, created.ID, "new.person@example.test", "maintainer")
	if err != nil || token2 == token || again.Role != "maintainer" {
		t.Fatalf("a second invitation: %+v, %v", again, err)
	}
	if pending := env.Count(`SELECT count(*) FROM invitations WHERE account_id = $1 AND status = 'pending'`, created.ID); pending != 1 {
		t.Fatalf("pending invitations: %d, want 1", pending)
	}
	if _, _, err := svc.Invite(env.Ctx(), adminID, created.ID, "x@example.test", "emperor"); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("an unknown role: %v, want invalid", err)
	}
	if _, _, err := svc.Invite(env.Ctx(), adminID, created.ID, "not-an-email", "developer"); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("an email that is none: %v, want invalid", err)
	}
	if _, _, err := svc.Invite(env.Ctx(), adminID, "00000000-0000-0000-0000-00000000dead", "x@example.test", "developer"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("an account that does not exist: %v, want not found", err)
	}
}

func TestAdministratorsChangeTheRoleOfAMember(t *testing.T) {
	env := platformtest.New(t)
	svc := platformadmin.New(env.Control, func(id string) bool { return id == adminID })
	account := env.NewAccount()
	developer := account.NewMember("developer")

	if err := svc.UpdateMemberRole(env.Ctx(), account.Owner.ID, account.ID, developer.ID, "maintainer"); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("an account owner changes a role through the platform: %v, want forbidden", err)
	}
	if err := svc.UpdateMemberRole(env.Ctx(), adminID, account.ID, developer.ID, "maintainer"); err != nil {
		t.Fatal(err)
	}
	detail, err := svc.Account(env.Ctx(), adminID, account.ID)
	if err != nil {
		t.Fatal(err)
	}
	roles := map[string]string{}
	for _, m := range detail.Members {
		roles[m.UserID] = m.Role
	}
	if roles[developer.ID] != "maintainer" || roles[account.Owner.ID] != "owner" {
		t.Fatalf("roles after the change: %v", roles)
	}
	if n := env.Count(`SELECT count(*) FROM audit_events WHERE account_id = $1 AND action = 'platform.account.member_role' AND actor_user_id = $2`, account.ID, adminID); n != 1 {
		t.Fatalf("audit entries of the change: %d, want 1", n)
	}
	if err := svc.UpdateMemberRole(env.Ctx(), adminID, account.ID, account.Owner.ID, "developer"); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("the primary owner is demoted: %v, want invalid", err)
	}
	if err := svc.UpdateMemberRole(env.Ctx(), adminID, account.ID, developer.ID, "emperor"); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("an unknown role: %v, want invalid", err)
	}
	if err := svc.UpdateMemberRole(env.Ctx(), adminID, account.ID, "00000000-0000-0000-0000-00000000dead", "developer"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("someone who is not a member: %v, want not found", err)
	}
	if err := svc.UpdateMemberRole(env.Ctx(), adminID, "00000000-0000-0000-0000-00000000dead", developer.ID, "developer"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("an account that does not exist: %v, want not found", err)
	}
	if err := svc.UpdateMemberRole(env.Ctx(), adminID, account.ID, "not-a-uuid", "developer"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("a user id that is not a uuid: %v, want not found", err)
	}
}

func TestAdministratorsDeleteATeamAccountThatOwnsNothing(t *testing.T) {
	env := platformtest.New(t)
	svc := platformadmin.New(env.Control, func(id string) bool { return id == adminID })
	account := env.NewAccount()
	member := account.NewMember("developer")
	other := env.NewAccount()
	detail, err := svc.Account(env.Ctx(), adminID, account.ID)
	if err != nil {
		t.Fatal(err)
	}
	slug := detail.Account.Slug

	if err := svc.DeleteAccount(env.Ctx(), account.Owner.ID, account.ID, slug); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("an account owner deletes the account through the platform: %v, want forbidden", err)
	}
	if err := svc.DeleteAccount(env.Ctx(), adminID, account.ID, "another-slug"); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("the wrong slug: %v, want invalid", err)
	}
	if err := svc.DeleteAccount(env.Ctx(), adminID, "not-a-uuid", slug); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("an id that is not a uuid: %v, want not found", err)
	}
	if err := svc.DeleteAccount(env.Ctx(), adminID, "00000000-0000-0000-0000-00000000dead", slug); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("an account that does not exist: %v, want not found", err)
	}
	if err := svc.DeleteAccount(env.Ctx(), adminID, account.ID, slug); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Account(env.Ctx(), adminID, account.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("the deleted account: %v, want not found", err)
	}
	for _, table := range []string{"accounts_memberships", "environments", "workspace_channels", "audit_events"} {
		if n := env.Count(`SELECT count(*) FROM `+table+` WHERE account_id = $1`, account.ID); n != 0 {
			t.Errorf("%s still holds %d rows of the deleted account", table, n)
		}
	}
	if n := env.Count(`SELECT count(*) FROM audit_events WHERE account_id IS NULL AND action = 'platform.account.delete' AND resource_id = $1 AND actor_user_id = $2`, account.ID, adminID); n != 1 {
		t.Fatalf("platform trail entries of the deletion: %d, want 1", n)
	}
	// Another account, and the user who was a member, are untouched.
	if _, err := svc.Account(env.Ctx(), adminID, other.ID); err != nil {
		t.Fatalf("another account after the deletion: %v", err)
	}
	if n := env.Count(`SELECT count(*) FROM robotelos_users WHERE user_id = $1`, member.ID); n != 1 {
		t.Fatalf("the member's user after the deletion: %d rows, want 1", n)
	}
}

func TestAnAccountThatOwnsSomethingIsNotDeletedAndSaysWhat(t *testing.T) {
	s := stack.New(t)
	svc := platformadmin.New(s.Env.Control, func(id string) bool { return id == adminID })
	tn := s.NewTenant()
	s.Publish(t, tn, "support")
	detail, err := svc.Account(s.Env.Ctx(), adminID, tn.Account.ID)
	if err != nil {
		t.Fatal(err)
	}
	err = svc.DeleteAccount(s.Env.Ctx(), adminID, tn.Account.ID, detail.Account.Slug)
	if !errors.Is(err, core.ErrFailedPrecondition) || !strings.Contains(err.Error(), "agents") || !strings.Contains(err.Error(), "prompts") {
		t.Fatalf("an account with an agent and a prompt: %v, want failed precondition naming both", err)
	}
	if _, err := svc.Account(s.Env.Ctx(), adminID, tn.Account.ID); err != nil {
		t.Fatalf("the account after the refusal: %v", err)
	}
}
