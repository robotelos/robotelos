// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package accounts

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestAcceptInvitationAddsTheInvitedUserToTheTeam(t *testing.T) {
	env := newLockEnv(t, testBound)
	ctx := t.Context()
	owner, err := env.svc.ProvisionIdentity(ctx, testIssuer, "inv-owner", "inv-owner@example.test", "Owner")
	if err != nil {
		t.Fatal(err)
	}
	team, err := env.svc.CreateTeamAccount(ctx, owner.ID, "Invite Team", "")
	if err != nil {
		t.Fatal(err)
	}
	inv, token, err := env.svc.CreateInvitation(ctx, owner.ID, team.ID, "Guest@Example.test", "developer")
	if err != nil {
		t.Fatal(err)
	}
	guest, err := env.svc.ProvisionIdentity(ctx, testIssuer, "inv-guest", "guest@example.test", "Guest")
	if err != nil {
		t.Fatal(err)
	}
	other, err := env.svc.ProvisionIdentity(ctx, testIssuer, "inv-other", "other@example.test", "Other")
	if err != nil {
		t.Fatal(err)
	}

	preview, err := env.svc.GetInvitation(ctx, token)
	if err != nil {
		t.Fatalf("GetInvitation: %v", err)
	}
	if preview.ID != inv.ID || preview.AccountID != team.ID || preview.Email != "guest@example.test" || preview.Role != "developer" || preview.Name != "Invite Team" {
		t.Fatalf("preview = %+v, want invitation %s to team %s", preview, inv.ID, team.ID)
	}
	if _, err := env.svc.GetInvitation(ctx, "not-a-token"); !errors.Is(err, ErrInvitationNotFound) {
		t.Fatalf("GetInvitation with a malformed token: err = %v, want ErrInvitationNotFound", err)
	}

	if _, err := env.svc.AcceptInvitation(ctx, token, other.ID, "other@example.test"); !errors.Is(err, ErrInvitationEmailMatch) {
		t.Fatalf("accept with another email: err = %v, want ErrInvitationEmailMatch", err)
	}
	if _, err := env.svc.AcceptInvitation(ctx, "not-a-token", guest.ID, "guest@example.test"); !errors.Is(err, ErrInvitationNotFound) {
		t.Fatalf("accept with a malformed token: err = %v, want ErrInvitationNotFound", err)
	}
	if _, err := env.svc.AcceptInvitation(ctx, token, " ", "guest@example.test"); !errors.Is(err, ErrInvitationNotAllowed) {
		t.Fatalf("accept without a user: err = %v, want ErrInvitationNotAllowed", err)
	}

	joined, err := env.svc.AcceptInvitation(ctx, token, guest.ID, " GUEST@example.test ")
	if err != nil {
		t.Fatalf("AcceptInvitation: %v", err)
	}
	if joined.ID != team.ID || joined.AccountRole != "developer" || joined.IsPersonalAccount {
		t.Fatalf("joined = %+v, want team %s as developer", joined, team.ID)
	}
	accounts, err := env.svc.List(ctx, guest.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(accounts, func(a Account) bool { return a.ID == team.ID && a.AccountRole == "developer" }) {
		t.Fatalf("guest accounts = %+v, want team %s", accounts, team.ID)
	}

	// Accepting again as the same user returns the same account; the preview is gone.
	again, err := env.svc.AcceptInvitation(ctx, token, guest.ID, "guest@example.test")
	if err != nil {
		t.Fatalf("second AcceptInvitation: %v", err)
	}
	if !reflect.DeepEqual(again, joined) {
		t.Fatalf("second accept = %+v, want %+v", again, joined)
	}
	if _, err := env.svc.GetInvitation(ctx, token); !errors.Is(err, ErrInvitationNotFound) {
		t.Fatalf("GetInvitation after acceptance: err = %v, want ErrInvitationNotFound", err)
	}
}

func TestInvitationCallsReportAFailedBegin(t *testing.T) {
	env := newLockEnv(t, testBound)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	token := strings.Repeat("A", 43) // 32 zero bytes, a well-formed token
	id := uuid.NewString()

	_, _, err := env.svc.CreateInvitation(ctx, id, uuid.NewString(), "guest@example.test", "developer")
	assertBeginFailed(t, "CreateInvitation", err, "begin invitation transaction")
	_, err = env.svc.GetInvitation(ctx, token)
	assertBeginFailed(t, "GetInvitation", err, "begin invitation lookup")
	_, err = env.svc.AcceptInvitation(ctx, token, id, "guest@example.test")
	assertBeginFailed(t, "AcceptInvitation", err, "begin invitation acceptance")
}

func assertBeginFailed(t *testing.T, op string, err error, prefix string) {
	t.Helper()
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("%s: err = %v, want context.Canceled", op, err)
	}
	if !strings.HasPrefix(err.Error(), prefix+": ") {
		t.Fatalf("%s: err = %q, want prefix %q", op, err, prefix)
	}
}
