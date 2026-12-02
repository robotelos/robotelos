// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetevents

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
)

func TestAFilterIsValidatedBeforeTheDatabaseIsAsked(t *testing.T) {
	for name, f := range map[string]Filter{
		"an agent that is not an id": {AgentID: "x"},
		"an unknown environment":     {Environment: "beta"},
		"a negative page":            {Limit: -1},
		"a negative cursor":          {Before: -1},
	} {
		if _, err := f.validate(); !errors.Is(err, core.ErrInvalid) {
			t.Errorf("%s: err = %v, want invalid", name, err)
		}
	}
	for name, tc := range map[string]struct {
		f    Filter
		want int
	}{
		"nothing":      {Filter{}, 50},
		"one agent":    {Filter{AgentID: "00000000-0000-0000-0000-000000000001", Environment: "prod"}, 50},
		"a page of 10": {Filter{Limit: 10}, 10},
	} {
		if got, err := tc.f.validate(); err != nil || got != tc.want {
			t.Errorf("%s: validate = %d, %v, want %d", name, got, err, tc.want)
		}
	}
}

func TestTheServiceNeedsAPoolAndRefusesABadFilterWithoutUsingIt(t *testing.T) {
	if _, err := New(nil); err == nil {
		t.Fatal("a service without a pool was built")
	}
	pool, err := pgxpool.New(context.Background(), "postgres://nobody@127.0.0.1:1/none?connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	svc, err := New(pool)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.List(context.Background(), core.Actor{}, Filter{Environment: "beta"}); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("err = %v, want an invalid-argument error before any connection", err)
	}
}
