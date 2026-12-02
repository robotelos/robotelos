// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package accountapi

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/accounts"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/apiidentity"
)

func TestDeletePersonalAccountRequiresPrincipalAndMapsErrors(t *testing.T) {
	operations := &fakeAccountOperations{}
	server, err := New(operations, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	request := &controlplanev1.DeletePersonalAccountRequest{ConfirmEmail: "alex@example.test"}

	if _, err := server.DeletePersonalAccount(context.Background(), request); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("unauthenticated delete code = %v, want %v", status.Code(err), codes.Unauthenticated)
	}

	ctx := apiidentity.WithPrincipal(context.Background(), apiidentity.Principal{UserID: "user-1"})
	if _, err := server.DeletePersonalAccount(ctx, &controlplanev1.DeletePersonalAccountRequest{}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("empty confirm email code = %v, want %v", status.Code(err), codes.InvalidArgument)
	}

	if _, err := server.DeletePersonalAccount(ctx, request); err != nil {
		t.Fatalf("DeletePersonalAccount() error = %v", err)
	}
	if operations.listedFor != "user-1" || operations.deleteConfirmEmail != "alex@example.test" {
		t.Fatalf("unexpected delete scope: %+v", operations)
	}

	operations.deletePersonalErr = accounts.ErrDeleteEmailMismatch
	if _, err := server.DeletePersonalAccount(ctx, request); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("email mismatch code = %v, want %v", status.Code(err), codes.InvalidArgument)
	}

	operations.deletePersonalErr = accounts.ErrDeleteTeamOwner
	if _, err := server.DeletePersonalAccount(ctx, request); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("team owner code = %v, want %v", status.Code(err), codes.FailedPrecondition)
	}

	operations.deletePersonalErr = accounts.ErrDeleteBlockedByOwnedResource
	if _, err := server.DeletePersonalAccount(ctx, request); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("owned resource code = %v, want %v", status.Code(err), codes.FailedPrecondition)
	}

	operations.deletePersonalErr = accounts.ErrIdentityDeletionNotConfigured
	if _, err := server.DeletePersonalAccount(ctx, request); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("identity deletion code = %v, want %v", status.Code(err), codes.FailedPrecondition)
	}
}
