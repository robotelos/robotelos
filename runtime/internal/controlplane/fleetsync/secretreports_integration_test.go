//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsync_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/fleetsync"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
)

func recordSecretVersion(e *platformtest.Env, accountID, fleetID, ref, versionID string) {
	e.T.Helper()
	e.Exec(`INSERT INTO secret_versions (account_id, fleet_id, environment, secret_ref, version_id) VALUES ($1, $2, 'dev', $3, $4)`,
		accountID, fleetID, ref, versionID)
}

// loadAsFleet reads what was delivered to the fleet for the version ids the way the coordinator does: as robotelos_fleet,
// scoped to the fleet.
func loadAsFleet(t *testing.T, e *platformtest.Env, fleetID string, versionIDs ...string) []fleetsync.SecretGrant {
	t.Helper()
	var grants []fleetsync.SecretGrant
	err := pgx.BeginFunc(e.Ctx(), e.Fleet, func(tx pgx.Tx) error {
		if _, err := tx.Exec(e.Ctx(), `SELECT set_config('robotelos.fleet_id', $1, true)`, fleetID); err != nil {
			return fmt.Errorf("set fleet context: %w", err)
		}
		var err error
		grants, err = fleetsync.LoadSecretGrants(e.Ctx(), tx, fleetID, versionIDs)
		return err
	})
	if err != nil {
		t.Fatalf("load the secret grants of fleet %s: %v", fleetID, err)
	}
	return grants
}

func TestSecretReportIsValidatedAgainstTheFleetsGrantRecords(t *testing.T) {
	e := platformtest.New(t)
	one, two := e.NewAccount(), e.NewAccount()
	shared := e.NewFleet("nonprod", one, two)
	onlyOne := e.NewFleet("nonprod", one)
	v1, v2, v3 := uuid.NewString(), uuid.NewString(), uuid.NewString()
	recordSecretVersion(e, one.ID, shared.ID, "secret://models/m1", v1)
	recordSecretVersion(e, two.ID, shared.ID, "secret://models/m2", v2)
	recordSecretVersion(e, one.ID, onlyOne.ID, "secret://models/m3", v3)

	grants := loadAsFleet(t, e, shared.ID, v1, v2, v3)
	if len(grants) != 2 {
		t.Fatalf("the shared fleet loaded %d grant records (%+v), want its own two", len(grants), grants)
	}
	accepted, refused := fleetsync.ValidateSecretReport(shared.ID, grants, []fleetsync.SecretReportEntry{
		{AccountID: one.ID, Environment: "dev", SecretRef: "secret://models/m1", VersionID: v1, State: fleetsync.SecretStateApplied},
		{AccountID: two.ID, Environment: "dev", SecretRef: "secret://models/m2", VersionID: v2, State: fleetsync.SecretStateUnresolved},
		// Granted to the other fleet: the fleet role cannot even see it, so it is refused as never granted here.
		{AccountID: one.ID, Environment: "dev", SecretRef: "secret://models/m3", VersionID: v3, State: fleetsync.SecretStateApplied},
		// Account two's name on account one's version.
		{AccountID: two.ID, Environment: "dev", SecretRef: "secret://models/m1", VersionID: v1, State: fleetsync.SecretStateApplied},
		// Another fleet named in the entry.
		{AccountID: one.ID, FleetID: onlyOne.ID, Environment: "dev", SecretRef: "secret://models/m1", VersionID: v1, State: fleetsync.SecretStateApplied},
	})
	if len(accepted) != 2 {
		t.Fatalf("accepted %+v, want the two delivered versions", accepted)
	}
	want := []fleetsync.SecretRefusalReason{fleetsync.SecretRefusedNotGranted, fleetsync.SecretRefusedForeignAccount, fleetsync.SecretRefusedForeignFleet}
	if len(refused) != len(want) {
		t.Fatalf("refused %+v, want %v", refused, want)
	}
	for i, r := range refused {
		if r.Reason != want[i] {
			t.Errorf("refusal %d = %s, want %s", i, r.Reason, want[i])
		}
	}

	// The fleet that holds only account one's other version sees that one and nothing of the shared fleet.
	if g := loadAsFleet(t, e, onlyOne.ID, v1, v2, v3); len(g) != 1 || g[0].VersionID != v3 || g[0].FleetID != onlyOne.ID {
		t.Fatalf("the second fleet loaded %+v, want only version %s", g, v3)
	}
}

func TestLoadSecretGrantsSeesNothingOfAnAccountNoLongerGranted(t *testing.T) {
	e := platformtest.New(t)
	one := e.NewAccount()
	f := e.NewFleet("nonprod", one)
	v := uuid.NewString()
	recordSecretVersion(e, one.ID, f.ID, "secret://models/m1", v)
	e.Exec(`DELETE FROM fleet_account_grants WHERE fleet_id = $1 AND account_id = $2`, f.ID, one.ID)
	if g := loadAsFleet(t, e, f.ID, v); len(g) != 0 {
		t.Fatalf("a fleet no longer granted the account loaded %+v", g)
	}
}

func TestLoadSecretGrantsReportsAFailedQuery(t *testing.T) {
	e := platformtest.New(t)
	ctx, cancel := context.WithCancel(e.Ctx())
	cancel()
	if _, err := fleetsync.LoadSecretGrants(ctx, e.Fleet, uuid.NewString(), []string{uuid.NewString()}); err == nil {
		t.Fatal("a cancelled load returned no error")
	}
}

// Only the grant records of the versions a report names are read, and an id that is not a UUID never reaches the query.
func TestLoadSecretGrantsReadsOnlyTheReportedVersions(t *testing.T) {
	e := platformtest.New(t)
	one := e.NewAccount()
	f := e.NewFleet("nonprod", one)
	v1, v2 := uuid.NewString(), uuid.NewString()
	recordSecretVersion(e, one.ID, f.ID, "secret://models/m1", v1)
	recordSecretVersion(e, one.ID, f.ID, "secret://models/m2", v2)
	if g := loadAsFleet(t, e, f.ID, v2, "not-a-uuid"); len(g) != 1 || g[0].VersionID != v2 {
		t.Fatalf("loaded %+v, want only version %s", g, v2)
	}
	if g := loadAsFleet(t, e, f.ID); len(g) != 0 {
		t.Fatalf("loaded %+v without a version id, want nothing", g)
	}
}
