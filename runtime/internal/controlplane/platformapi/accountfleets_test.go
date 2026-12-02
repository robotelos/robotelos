//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"google.golang.org/grpc/codes"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/stack"
)

// observe records what a fleet's observation stream would have stored: a session last heard of secondsAgo ago.
func observe(a *api, f platformtest.Fleet, secondsAgo int, version string) {
	a.s.Env.Exec(`INSERT INTO fleet_observation_sessions (fleet_id, epoch, last_seq, agent_version, first_seen_at, last_seen_at)
		VALUES ($1, 'e1', 3, $2, now() - interval '1 hour', now() - make_interval(secs => $3))`, f.ID, version, secondsAgo)
}

func observeObject(a *api, f platformtest.Fleet, kind, name, phase string, ready int) {
	a.s.Env.Exec(`INSERT INTO fleet_observed_objects (fleet_id, kind, name, generation, phase, message, ready_replicas, epoch, seq)
		VALUES ($1, $2, $3, 1, $4, 'secret detail of the fleet', $5, 'e1', 1)`, f.ID, kind, name, phase, ready)
}

func fleetNames(list *controlplanev1.ListAccountFleetsResponse) []string {
	var names []string
	for _, f := range list.GetFleets() {
		names = append(names, f.GetName())
	}
	return names
}

func TestAnAccountSeesTheFleetsGrantedToItWithTheirConnectionAndNothingOfOtherAccounts(t *testing.T) {
	a := newAPI(t)
	tnA, tnB := a.tn, a.s.NewTenant()
	shared := a.s.Env.NewFleet("nonprod", tnA.Account, tnB.Account)
	onlyA := a.s.Env.NewFleet("prod", tnA.Account)
	onlyB := a.s.Env.NewFleet("nonprod", tnB.Account)
	never := a.s.Env.NewFleet("nonprod", tnA.Account)

	observe(a, shared, 4, "v0.9.1")
	observe(a, onlyA, 300, "v0.9.0")
	observe(a, onlyB, 1, "v0.9.1")
	observeObject(a, shared, "release", tnA.Account.ID+"/00000000-0000-0000-0000-0000000000a1/dev", "Ready", 0)
	observeObject(a, shared, "release", tnA.Account.ID+"/00000000-0000-0000-0000-0000000000a2/dev", "Ready", 0)
	observeObject(a, shared, "release", tnB.Account.ID+"/00000000-0000-0000-0000-0000000000b1/dev", "Degraded", 0)
	observeObject(a, shared, "pool", "pool-1", "", 2)
	observeObject(a, shared, "pool", "pool-2", "", 0)
	observeObject(a, onlyB, "pool", "pool-b", "", 9)

	ctx := as(tnA.Reporter.UserID)
	got, err := a.accountFleets.ListAccountFleets(ctx, &controlplanev1.ListAccountFleetsRequest{AccountId: tnA.Account.ID})
	if err != nil {
		t.Fatal(err)
	}
	names := fleetNames(got)
	if len(names) != 3 || names[0] != min(shared.Name, onlyA.Name, never.Name) {
		t.Fatalf("account A sees %v, want exactly its three granted fleets by name", names)
	}
	byName := map[string]*controlplanev1.Fleet{}
	for _, f := range got.GetFleets() {
		byName[f.GetName()] = f
	}
	if _, leaked := byName[onlyB.Name]; leaked {
		t.Fatalf("account A sees the fleet of account B: %v", names)
	}
	s := byName[shared.Name].GetObservation()
	if !s.GetConnected() || s.GetAgentVersion() != "v0.9.1" || s.GetLastSeenTime() == nil || s.GetFirstSeenTime() == nil {
		t.Fatalf("the shared fleet = %+v, want connected with a version and times", s)
	}
	if len(s.GetReleasesByPhase()) != 1 || s.GetReleasesByPhase()["Ready"] != 2 {
		t.Fatalf("account A's releases on the shared fleet = %v, want only its two Ready ones (not B's Degraded)", s.GetReleasesByPhase())
	}
	if s.GetPools() != 2 || s.GetPoolsReady() != 1 || s.GetReadyReplicas() != 2 {
		t.Fatalf("pools = %d ready %d replicas %d, want 2, 1, 2", s.GetPools(), s.GetPoolsReady(), s.GetReadyReplicas())
	}
	if o := byName[onlyA.Name].GetObservation(); o.GetConnected() || o.GetLastSeenTime() == nil {
		t.Fatalf("a fleet last seen five minutes ago = %+v, want not connected with a last seen time", o)
	}
	if o := byName[never.Name].GetObservation(); o == nil || o.GetConnected() || o.GetLastSeenTime() != nil || o.GetAgentVersion() != "" {
		t.Fatalf("a fleet that never connected = %+v, want not connected and no times", o)
	}

	// Account B sees the same shared fleet, with its own release only.
	gotB, err := a.accountFleets.ListAccountFleets(as(tnB.Reporter.UserID), &controlplanev1.ListAccountFleetsRequest{AccountId: tnB.Account.ID})
	if err != nil || len(gotB.GetFleets()) != 2 {
		t.Fatalf("account B sees %v, %v, want its two fleets", fleetNames(gotB), err)
	}
	for _, f := range gotB.GetFleets() {
		switch f.GetName() {
		case shared.Name:
			if r := f.GetObservation().GetReleasesByPhase(); len(r) != 1 || r["Degraded"] != 1 {
				t.Fatalf("account B's releases on the shared fleet = %v, want its one Degraded release", r)
			}
		case onlyB.Name:
			if f.GetObservation().GetReadyReplicas() != 9 {
				t.Fatalf("account B's own fleet = %+v", f.GetObservation())
			}
		default:
			t.Fatalf("account B sees %q, which is not granted to it", f.GetName())
		}
	}

	// The platform's administrator sees every fleet and every release.
	all, err := a.fleets.ListFleets(as(platformAdmin), &controlplanev1.ListFleetsRequest{})
	if err != nil || len(all.GetFleets()) != 4 {
		t.Fatalf("ListFleets = %d fleets, %v, want all four", len(all.GetFleets()), err)
	}
	for _, f := range all.GetFleets() {
		if f.GetName() == shared.Name {
			if r := f.GetObservation().GetReleasesByPhase(); r["Ready"] != 2 || r["Degraded"] != 1 {
				t.Fatalf("the administrator sees %v on the shared fleet, want Ready 2 and Degraded 1", r)
			}
		}
	}

	// A person who is no member, and a member without the permission's role, are refused.
	if _, err := a.accountFleets.ListAccountFleets(as("00000000-0000-0000-0000-00000000dead"), &controlplanev1.ListAccountFleetsRequest{AccountId: tnA.Account.ID}); code(err) != codes.PermissionDenied {
		t.Fatalf("a non-member = %v, want PERMISSION_DENIED", err)
	}
	if _, err := a.accountFleets.ListAccountFleets(as(tnB.Reporter.UserID), &controlplanev1.ListAccountFleetsRequest{AccountId: tnA.Account.ID}); code(err) != codes.PermissionDenied {
		t.Fatalf("a member of another account = %v, want PERMISSION_DENIED", err)
	}
}

func TestListAccountFleetsOverRESTAnswersWithFlatJSON(t *testing.T) {
	a := newAPI(t)
	f := a.s.Env.NewFleet("nonprod", a.tn.Account)
	observe(a, f, 2, "v0.9.1")
	observeObject(a, f, "release", a.tn.Account.ID+"/00000000-0000-0000-0000-0000000000a1/dev", "Ready", 0)
	observeObject(a, f, "pool", "pool-1", "", 2)
	status, out := a.rest(t, http.MethodGet, "/api/v1/accounts/"+a.tn.Account.ID+"/fleets", a.tn.Reporter.UserID, nil)
	if status != http.StatusOK {
		t.Fatalf("GET fleets = %d %v", status, out)
	}
	fleets := out["fleets"].([]any)
	obs := fleets[0].(map[string]any)["observation"].(map[string]any)
	if len(fleets) != 1 || obs["connected"] != true || obs["agentVersion"] != "v0.9.1" || obs["releasesByPhase"].(map[string]any)["Ready"] != float64(1) {
		t.Fatalf("response = %v", out)
	}
	for _, key := range []string{"firstSeenTime", "lastSeenTime"} {
		obs[key] = "<time>" // the response of every run differs in its times only
	}
	fleets[0].(map[string]any)["id"], fleets[0].(map[string]any)["name"] = "<id>", "<name>"
	pretty, _ := json.MarshalIndent(out, "", "  ")
	t.Logf("GET /api/v1/accounts/{account_id}/fleets:\n%s", pretty)
}

// The account's login reads the least that the view needs: no credential, no creation time, no message of what a fleet
// reports, and no grant of another account. The pgTAP suite proves the same against the roles directly.
func TestTheAccountRoleCannotReadWhatTheViewDoesNotNeed(t *testing.T) {
	a := newAPI(t)
	f := a.s.Env.NewFleet("nonprod", a.tn.Account)
	other := a.s.NewTenant()
	a.s.Env.Grant(f, other.Account)
	observe(a, f, 1, "v1")
	observeObject(a, f, "pool", "pool-1", "", 1)
	ctx := a.s.Env.Ctx()
	for _, q := range []string{
		`SELECT credential_hash FROM fleet_registrations`,
		`SELECT created_at FROM fleets`,
		`SELECT message FROM fleet_observed_objects`,
		`SELECT digest FROM fleet_observed_objects`,
		`SELECT epoch FROM fleet_observation_sessions`,
	} {
		if _, err := a.s.Env.App.Exec(ctx, q); err == nil {
			t.Errorf("robotelos_app can run %q", q)
		}
	}
	var granted int
	tx, err := a.s.Env.App.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, a.tn.Account.ID); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM fleet_account_grants`).Scan(&granted); err != nil || granted != 1 {
		t.Fatalf("the account reads %d grants, %v, want only its own", granted, err)
	}
}

var _ = stack.Tenant{}
