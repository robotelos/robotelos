// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package bearerauth

import (
	"context"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/domain/apiidentity"
)

func TestCallerFromContextReturnsTheCallerTheAuthFuncAttached(t *testing.T) {
	want := Caller{UserID: "user-1", Email: "a@example.com", DisplayName: "A"}
	got, ok := CallerFromContext(apiidentity.WithPrincipal(context.Background(), want))
	if !ok || got != want {
		t.Fatalf("CallerFromContext() = %+v, %v; want %+v, true", got, ok, want)
	}
}

func TestCallerFromContextReportsNoCaller(t *testing.T) {
	for name, ctx := range map[string]context.Context{
		"empty context": context.Background(),
		"no user id":    apiidentity.WithPrincipal(context.Background(), Caller{Email: "a@example.com"}),
	} {
		t.Run(name, func(t *testing.T) {
			if got, ok := CallerFromContext(ctx); ok {
				t.Fatalf("CallerFromContext() = %+v, true; want false", got)
			}
		})
	}
}
