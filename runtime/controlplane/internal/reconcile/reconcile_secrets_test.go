//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package reconcile_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/robotelos/robotelos/runtime/controlplane/internal/secrets"
	"github.com/robotelos/robotelos/runtime/controlplane/models"
	"github.com/robotelos/robotelos/runtime/controlplane/platformtest/stack"
)

// A revocation advances the revision of every active fleet that holds the version, and of no other fleet
// (plan-secrets-3b.md D4): the outbox row of the revocation is all robotelos_app writes.
func TestARevocationAdvancesOnlyTheFleetsThatHoldTheVersion(t *testing.T) {
	s := stack.New(t)
	tn, other := s.NewTenant(), s.NewTenant()
	holder, holder2 := s.Env.NewFleet("nonprod", tn.Account), s.Env.NewFleet("nonprod", tn.Account)
	bystander := s.Env.NewFleet("nonprod", tn.Account) // granted the account, does not hold the version
	disabled := s.Env.NewFleet("nonprod", tn.Account)
	strangers := s.Env.NewFleet("nonprod", other.Account)
	modelID, version := uuid.NewString(), uuid.NewString()
	for _, f := range []string{holder.ID, holder2.ID, disabled.ID} {
		s.Env.Exec(`INSERT INTO secret_versions (account_id, fleet_id, environment, secret_ref, version_id) VALUES ($1, $2, 'dev', $3, $4)`,
			tn.Account.ID, f, models.SecretRefOf(modelID), version)
	}
	s.Env.Exec(`UPDATE fleets SET status = 'disabled' WHERE id = $1`, disabled.ID)
	svc, err := secrets.New(s.Env.App, models.CredentialKind{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Revoke(s.Env.Ctx(), tn.Owner, modelID, version); err != nil {
		t.Fatal(err)
	}
	before := map[string]int64{}
	for _, f := range []string{holder.ID, holder2.ID, bystander.ID, disabled.ID, strangers.ID} {
		before[f] = revision(s, f)
	}
	res, err := s.Reconciler.Dispatch(s.Env.Ctx())
	if err != nil {
		t.Fatal(err)
	}
	if res.Failed != 0 || res.FleetsAdvanced != 2 {
		t.Fatalf("Dispatch = %+v, want the two holding fleets advanced", res)
	}
	for _, f := range []string{holder.ID, holder2.ID} {
		if revision(s, f) != before[f]+1 {
			t.Errorf("holding fleet %s: revision %d -> %d, want one more", f, before[f], revision(s, f))
		}
	}
	for name, f := range map[string]string{"a fleet that does not hold it": bystander.ID, "a disabled holder": disabled.ID, "another account's fleet": strangers.ID} {
		if revision(s, f) != before[f] {
			t.Errorf("%s: revision %d -> %d, want unchanged", name, before[f], revision(s, f))
		}
	}
	if n := pending(s); n != 0 {
		t.Errorf("%d events still pending", n)
	}
}
