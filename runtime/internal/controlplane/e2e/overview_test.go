//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"testing"

	"google.golang.org/protobuf/types/known/structpb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/platform"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/deploy"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/stack"
)

func dialAPI(t *testing.T, api *stack.API, userID string) *platform.Client {
	t.Helper()
	c, err := platform.Dial(platform.Options{Address: api.Addr, Token: stack.Token(userID)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func cell(t *testing.T, o platform.Overview, agent, env string) platform.Cell {
	t.Helper()
	for _, r := range o.Agents {
		if r.Name != agent {
			continue
		}
		for _, c := range r.Cells {
			if c.Environment == env {
				return c
			}
		}
	}
	t.Fatalf("no cell for %s in %s: %+v", agent, env, o)
	return platform.Cell{}
}

func row(t *testing.T, o platform.Overview, agent string) platform.Row {
	t.Helper()
	for _, r := range o.Agents {
		if r.Name == agent {
			return r
		}
	}
	t.Fatalf("no row for %s", agent)
	return platform.Row{}
}

func TestTheOverviewShowsWhatIsDeployedWhatIsSyncedAndWhatIsNotUpToDate(t *testing.T) {
	s := stack.New(t)
	api := s.ServeAPI(t, "")
	tn := s.NewTenant()
	st := newSite(t, s, "nonprod", tn.Account)
	client := dialAPI(t, api, tn.Developer.UserID)
	ctx := s.Env.Ctx()

	support, _ := s.Publish(t, tn, "support")
	s.Publish(t, tn, "billing")

	// Nothing is deployed: both agents are published and neither is in any environment.
	o, err := client.Overview(ctx, tn.Account.ID)
	if err != nil {
		t.Fatalf("Overview: %v", err)
	}
	if len(o.Agents) != 2 || len(o.Environments) != 3 {
		t.Fatalf("overview = %d agents, %d environments, want 2 and 3", len(o.Agents), len(o.Environments))
	}
	if c := cell(t, o, "support", "dev"); c.Sync != platform.NotDeployed || c.Deployed {
		t.Fatalf("an undeployed cell = %+v", c)
	}
	if o.Counts.Deployed != 0 || o.Counts.NotDeployed < 2 {
		t.Fatalf("counts = %+v", o.Counts)
	}

	// Deployed, but no fleet has acted: desired state exists, nothing is known to run it.
	if _, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: support.ID, VersionNumber: 1, Environment: "dev"}); err != nil {
		t.Fatal(err)
	}
	o, _ = client.Overview(ctx, tn.Account.ID)
	if c := cell(t, o, "support", "dev"); !c.Deployed || c.Version != 1 || c.Sync != platform.Unknown || c.Health != platform.Progressing {
		t.Fatalf("deployed and unreported = %+v, want Unknown and Progressing", c)
	}

	// The fleet applies it and reports Ready.
	converge(t, s, st)
	o, _ = client.Overview(ctx, tn.Account.ID)
	if c := cell(t, o, "support", "dev"); c.Sync != platform.Synced || c.Health != platform.Healthy || len(c.Fleets) != 1 || !c.Fleets[0].InSync {
		t.Fatalf("after the fleet applied it = %+v, want Synced and Healthy", c)
	}
	if o.Counts.Synced != 1 || o.Counts.Healthy != 1 || o.Counts.OutOfSync != 0 {
		t.Fatalf("counts = %+v", o.Counts)
	}

	// A new version is deployed: until the fleet acts, the environment is out of sync.
	s.Republish(t, tn, support.ID, 0.3)
	if _, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: support.ID, VersionNumber: 2, Environment: "dev", ExpectedGeneration: 1}); err != nil {
		t.Fatal(err)
	}
	for {
		res, err := s.Reconciler.Dispatch(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if res.Events == 0 {
			break
		}
	}
	o, _ = client.Overview(ctx, tn.Account.ID)
	if c := cell(t, o, "support", "dev"); c.Sync != platform.OutOfSync || c.Version != 2 || c.Generation != 2 || c.Fleets[0].InSync {
		t.Fatalf("a fleet that has not applied generation 2 = %+v, want OutOfSync", c)
	}
	if o.Counts.OutOfSync != 1 {
		t.Fatalf("counts = %+v", o.Counts)
	}
	converge(t, s, st)
	o, _ = client.Overview(ctx, tn.Account.ID)
	if c := cell(t, o, "support", "dev"); c.Sync != platform.Synced || c.Health != platform.Healthy {
		t.Fatalf("after the fleet converged = %+v", c)
	}

	// A newer version exists that nothing runs: the cell is synced and the agent is behind its latest version.
	s.Republish(t, tn, support.ID, 0.4)
	o, _ = client.Overview(ctx, tn.Account.ID)
	if r := row(t, o, "support"); r.LatestVersion != 3 || !r.OutOfDate || cell(t, o, "support", "dev").Sync != platform.Synced {
		t.Fatalf("a newer version not deployed = %+v, want the row out of date and the cell still synced", r)
	}
	if r := row(t, o, "billing"); r.OutOfDate {
		t.Fatalf("an agent that is deployed nowhere is not out of date: %+v", r)
	}
}

func TestTheOverviewShowsADegradedReleaseAsSyncedButNotHealthy(t *testing.T) {
	s := stack.New(t)
	api := s.ServeAPI(t, "")
	tn := s.NewTenant()
	st := newSite(t, s, "nonprod", tn.Account)
	client := dialAPI(t, api, tn.Developer.UserID)
	ctx := s.Env.Ctx()

	a, v1 := s.Publish(t, tn, "support")
	st.runtime.RejectDigest(v1.Digest) // the data plane refuses this release
	if _, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"}); err != nil {
		t.Fatal(err)
	}
	converge(t, s, st)
	o, err := client.Overview(ctx, tn.Account.ID)
	if err != nil {
		t.Fatal(err)
	}
	c := cell(t, o, "support", "dev")
	if c.Health != platform.Degraded {
		t.Fatalf("a refused release = %+v, want Degraded", c)
	}
	if o.Counts.Degraded != 1 {
		t.Fatalf("counts = %+v", o.Counts)
	}
}

func TestTheOverviewIsLimitedToTheAccountAndItsMembers(t *testing.T) {
	s := stack.New(t)
	api := s.ServeAPI(t, "")
	mine, other := s.NewTenant(), s.NewTenant()
	s.Publish(t, other, "secret-agent")
	client := dialAPI(t, api, mine.Developer.UserID)
	if _, err := client.Overview(s.Env.Ctx(), other.Account.ID); err == nil {
		t.Fatal("a member of one account read another account's overview")
	}
	o, err := client.Overview(s.Env.Ctx(), mine.Account.ID)
	if err != nil || len(o.Agents) != 0 {
		t.Fatalf("own overview = %+v, %v, want empty", o, err)
	}
}

func TestTheFleetOverviewShowsPoolsThatTheirFleetHasNotYetCaughtUpWith(t *testing.T) {
	s := stack.New(t)
	api := s.ServeAPI(t, "")
	tn := s.NewTenant()
	st := newSite(t, s, "nonprod", tn.Account)
	admin := dialAPI(t, api, api.AdminID)
	ctx := s.Env.Ctx()

	// Only a platform administrator may see fleets.
	if _, err := dialAPI(t, api, tn.Owner.UserID).FleetOverview(ctx); err == nil {
		t.Fatal("an account owner read the platform's fleets")
	}

	profile, _ := structpb.NewStruct(map[string]any{"image": "runtime:1"})
	if _, err := admin.Fleets.PutRuntimePool(ctx, &controlplanev1.PutRuntimePoolRequest{FleetId: st.fleet.ID, Name: "shared", Profile: profile, ReplicasMin: 1, ReplicasMax: 3}); err != nil {
		t.Fatal(err)
	}
	f, err := admin.FleetOverview(ctx)
	if err != nil {
		t.Fatalf("FleetOverview: %v", err)
	}
	var got *platform.FleetRow
	for i := range f.Fleets {
		if f.Fleets[i].ID == st.fleet.ID {
			got = &f.Fleets[i]
		}
	}
	if got == nil || len(got.Pools) != 1 || got.Pools[0].InSync || !got.OutOfSync || f.Counts.PoolsOutOfSync != 1 {
		t.Fatalf("a pool the fleet has not seen = %+v, counts %+v, want it out of sync", got, f.Counts)
	}

	converge(t, s, st)
	f, _ = admin.FleetOverview(ctx)
	for _, fl := range f.Fleets {
		if fl.ID == st.fleet.ID && (fl.OutOfSync || !fl.Pools[0].InSync) {
			t.Fatalf("after the fleet converged = %+v, want in sync", fl)
		}
	}
	if f.Counts.PoolsOutOfSync != 0 || f.Counts.Pools != 1 {
		t.Fatalf("counts = %+v", f.Counts)
	}
}
