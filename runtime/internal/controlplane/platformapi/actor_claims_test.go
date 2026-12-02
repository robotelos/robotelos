// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi

import (
	"context"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/apiidentity"
)

// The point where a claim becomes authority: the actor of a call. A token's role is used only for the account of the token,
// and only a verified token ever sets it.
func TestTheActorOfAClaimedCallCarriesTheRoleOfTheTokenForItsAccountOnly(t *testing.T) {
	const acct, other = "00000000-0000-0000-0000-0000000000a1", "00000000-0000-0000-0000-0000000000a2"
	claimed := apiidentity.WithPrincipal(context.Background(), apiidentity.Principal{UserID: "u1", Account: acct, Role: "developer", Scope: "agents:read"})
	actor, err := actorFrom(claimed, acct)
	if err != nil || actor.UserID != "u1" || actor.AccountID != acct || actor.ClaimedRole != "developer" {
		t.Fatalf("actor = %+v, %v; want the role of the token", actor, err)
	}
	if _, err := actorFrom(claimed, other); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("another account = %v, want PermissionDenied: the claim is for one account", err)
	}
	// Not claimed: nothing is carried, and the database looks the membership up.
	plain := apiidentity.WithPrincipal(context.Background(), apiidentity.Principal{UserID: "u1"})
	actor, err = actorFrom(plain, other)
	if err != nil || actor.ClaimedRole != "" || actor.AccountID != other {
		t.Fatalf("actor = %+v, %v; want no claimed role", actor, err)
	}
}
