// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package audit_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/audit"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
)

// A filter that cannot be right is refused before the database is asked anything: the pool below connects to
// nothing, and a call that reached it would fail with a connection error instead of an invalid-argument one.
func TestAFilterThatCannotBeRightIsRefusedBeforeTheDatabaseIsAsked(t *testing.T) {
	pool, err := pgxpool.New(context.Background(), "postgres://nobody@127.0.0.1:1/none?connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	svc, err := audit.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	actor := core.Actor{UserID: "00000000-0000-0000-0000-000000000001", AccountID: "00000000-0000-0000-0000-00000000aaa1"}
	for name, f := range map[string]audit.Filter{
		"an action that is too long":         {Action: strings.Repeat("a", 129)},
		"a resource type with a NUL":         {ResourceType: "agent\x00"},
		"a resource that is not valid UTF-8": {ResourceID: "\xff\xfe"},
		"an agent that is too long":          {AgentID: strings.Repeat("x", 200)},
		"an actor that is not a user id":     {ActorUserID: "somebody"},
		"a negative page size":               {Limit: -1},
		"a negative cursor":                  {Before: -5},
	} {
		if _, _, err := svc.List(context.Background(), actor, f); !errors.Is(err, core.ErrInvalid) {
			t.Errorf("%s: err = %v, want an invalid-argument error", name, err)
		}
	}
}

func TestTheTrailNeedsAPool(t *testing.T) {
	if _, err := audit.New(nil); err == nil {
		t.Fatal("a service without a pool was built")
	}
}
