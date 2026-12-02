//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetstatus_test

import (
	"errors"
	"os"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/fleetstatus"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/stack"
)

func TestMain(m *testing.M) { os.Exit(platformtest.Run(m)) }

// The window is decided by the database clock: just inside it a fleet is connected, just outside it is not, and its
// last report stays readable either way.
func TestAFleetIsConnectedWhileItWasHeardFromWithinTheWindow(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	svc, err := fleetstatus.New(s.Env.App)
	if err != nil {
		t.Fatal(err)
	}
	fresh := s.Env.NewFleet("nonprod", tn.Account)
	stale := s.Env.NewFleet("nonprod", tn.Account)
	for f, secs := range map[string]int{fresh.ID: 25, stale.ID: 35} {
		s.Env.Exec(`INSERT INTO fleet_observation_sessions (fleet_id, epoch, agent_version, last_seen_at) VALUES ($1, 'e', 'v1', now() - make_interval(secs => $2))`, f, secs)
	}
	list, err := svc.ListForAccount(s.Env.Ctx(), tn.Reporter)
	if err != nil || len(list) != 2 {
		t.Fatalf("ListForAccount = %v, %v", list, err)
	}
	for _, f := range list {
		want := f.ID == fresh.ID
		if f.Observed.Connected != want || f.Observed.LastSeen.IsZero() || f.Observed.AgentVersion != "v1" {
			t.Errorf("fleet %s: %+v, want connected=%v with its last report", f.Name, f.Observed, want)
		}
	}
}

func TestListForAccountNeedsTheDeploymentsReadPermission(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	outsider := s.NewTenant()
	svc, err := fleetstatus.New(s.Env.App)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ListForAccount(s.Env.Ctx(), core.Actor{UserID: outsider.Owner.UserID, AccountID: tn.Account.ID}); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("a member of another account = %v, want ErrForbidden", err)
	}
	if _, err := svc.ListForAccount(s.Env.Ctx(), core.Actor{}); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("no actor = %v, want ErrInvalid", err)
	}
}
