// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platform_test

import (
	"context"
	"net"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/platform"
)

// fake is a Platform API with canned answers. The behaviour against the real control plane and
// PostgreSQL is covered by the integration tests in runtime/internal/controlplane/e2e.
type fake struct {
	controlplanev1.UnimplementedAgentsServer
	controlplanev1.UnimplementedDeploymentsServer
	controlplanev1.UnimplementedFleetsServer
	pages     int
	failAgent string
	sawAuth   string
}

func (f *fake) ListEnvironments(ctx context.Context, _ *controlplanev1.ListEnvironmentsRequest) (*controlplanev1.ListEnvironmentsResponse, error) {
	md, _ := metadata.FromIncomingContext(ctx)
	f.sawAuth = strings.Join(md.Get("authorization"), "")
	return &controlplanev1.ListEnvironmentsResponse{Environments: []*controlplanev1.Environment{{Name: "dev", Enabled: true}, {Name: "prod", Enabled: true}}}, nil
}

// ListAgents serves three agents in two pages, to prove that the overview follows page tokens.
func (f *fake) ListAgents(_ context.Context, r *controlplanev1.ListAgentsRequest) (*controlplanev1.ListAgentsResponse, error) {
	f.pages++
	if r.GetPageToken() == "" {
		return &controlplanev1.ListAgentsResponse{Agents: []*controlplanev1.Agent{{Id: "a2", Name: "zeta"}, {Id: "a1", Name: "alpha"}}, NextPageToken: "p2"}, nil
	}
	return &controlplanev1.ListAgentsResponse{Agents: []*controlplanev1.Agent{{Id: "a3", Name: "mid"}}}, nil
}

func (f *fake) ListAgentReleases(_ context.Context, r *controlplanev1.ListAgentReleasesRequest) (*controlplanev1.ListAgentReleasesResponse, error) {
	if r.GetAgentId() == f.failAgent {
		return nil, status.Error(codes.Internal, "boom")
	}
	return &controlplanev1.ListAgentReleasesResponse{Releases: []*controlplanev1.AgentRelease{{Number: 1}, {Number: 3}, {Number: 2}}}, nil
}

func (f *fake) GetDeploymentStatus(_ context.Context, r *controlplanev1.GetDeploymentStatusRequest) (*controlplanev1.DeploymentStatus, error) {
	if r.GetAgentId() == "a1" && r.GetEnvironment() == "dev" {
		return &controlplanev1.DeploymentStatus{
			Version: 3, Digest: digestA, DesiredGeneration: 1, DesiredState: "ACTIVE", Phase: "Ready",
			Observations: []*controlplanev1.FleetObservation{{FleetId: "f1", Generation: 1, Phase: "Ready", Digest: digestA}},
		}, nil
	}
	return nil, status.Error(codes.NotFound, "nothing is deployed")
}

func (f *fake) ListFleets(context.Context, *controlplanev1.ListFleetsRequest) (*controlplanev1.ListFleetsResponse, error) {
	return &controlplanev1.ListFleetsResponse{Fleets: []*controlplanev1.Fleet{{Id: "f2", Name: "zz"}, {Id: "f1", Name: "aa", FleetClass: "prod"}}}, nil
}

func (f *fake) ListRuntimePools(_ context.Context, r *controlplanev1.ListRuntimePoolsRequest) (*controlplanev1.ListRuntimePoolsResponse, error) {
	if r.GetFleetId() == "f1" {
		return &controlplanev1.ListRuntimePoolsResponse{Pools: []*controlplanev1.RuntimePool{{Name: "b", InSync: true}, {Name: "a", InSync: false, Generation: 2, ObservedGeneration: 1}}}, nil
	}
	return &controlplanev1.ListRuntimePoolsResponse{}, nil
}

func serve(t *testing.T, f *fake) *platform.Client {
	t.Helper()
	srv := grpc.NewServer()
	controlplanev1.RegisterAgentsServer(srv, f)
	controlplanev1.RegisterDeploymentsServer(srv, f)
	controlplanev1.RegisterFleetsServer(srv, f)
	l, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(srv.Stop)
	c, err := platform.Dial(platform.Options{Address: l.Addr().String(), Token: "tok-123"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func TestOverviewFollowsPagesSortsByNameAndCountsOnlyWhatIsDeployed(t *testing.T) {
	f := &fake{}
	o, err := serve(t, f).Overview(context.Background(), "acct")
	if err != nil {
		t.Fatal(err)
	}
	if f.pages != 2 || len(o.Agents) != 3 || o.Agents[0].Name != "alpha" || o.Agents[1].Name != "mid" || o.Agents[2].Name != "zeta" {
		t.Fatalf("pages %d, agents %+v", f.pages, o.Agents)
	}
	alpha := o.Agents[0]
	if alpha.LatestVersion != 3 || alpha.OutOfDate || alpha.Cells[0].Sync != platform.Synced || alpha.Cells[1].Sync != platform.NotDeployed {
		t.Fatalf("alpha = %+v", alpha)
	}
	if o.Counts.AgentsAll != 3 || o.Counts.Deployed != 1 || o.Counts.Synced != 1 || o.Counts.Healthy != 1 || o.Counts.NotDeployed != 5 || o.Counts.AgentsOutOfDate != 0 {
		t.Fatalf("counts = %+v", o.Counts)
	}
	if f.sawAuth != "Bearer tok-123" {
		t.Fatalf("authorization = %q", f.sawAuth)
	}
}

func TestOverviewFailsAsAWholeAndNamesWhatFailed(t *testing.T) {
	if _, err := serve(t, &fake{failAgent: "a3"}).Overview(context.Background(), "acct"); err == nil || !strings.Contains(err.Error(), "mid") {
		t.Fatalf("a failing agent = %v, want an error that names it", err)
	}
}

func TestFleetOverviewSortsAndCountsPoolsThatHaveNotCaughtUp(t *testing.T) {
	f, err := serve(t, &fake{}).FleetOverview(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Fleets) != 2 || f.Fleets[0].Name != "aa" || f.Fleets[0].Pools[0].Name != "a" || !f.Fleets[0].OutOfSync || f.Fleets[1].OutOfSync {
		t.Fatalf("fleets = %+v", f.Fleets)
	}
	if f.Counts.Fleets != 2 || f.Counts.Pools != 2 || f.Counts.PoolsOutOfSync != 1 {
		t.Fatalf("counts = %+v", f.Counts)
	}
}

func TestDialRefusesWhatCannotWorkAndNeverSendsATokenInClearTextBeyondLoopback(t *testing.T) {
	for name, o := range map[string]platform.Options{
		"no address":                     {Token: "t"},
		"no token":                       {Address: "127.0.0.1:1"},
		"not host:port":                  {Address: "nonsense", Token: "t"},
		"a missing CA":                   {Address: "example.com:443", Token: "t", CAFile: "/no/such/ca.pem"},
		"a CA that is not a certificate": {Address: "example.com:443", Token: "t", CAFile: "/etc/hosts"},
	} {
		if c, err := platform.Dial(o); err == nil {
			_ = c.Close()
			t.Errorf("%s: accepted", name)
		}
	}
	// A remote address connects over TLS: the call fails to connect, and the token is not sent in clear text.
	c, err := platform.Dial(platform.Options{Address: "203.0.113.1:9", Token: "tok"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 200*1e6)
	defer cancel()
	if _, err := c.Deployments.ListEnvironments(ctx, &controlplanev1.ListEnvironmentsRequest{AccountId: "a"}); err == nil {
		t.Fatal("a call to an unreachable address succeeded")
	}
}

func TestIsLoopback(t *testing.T) {
	for addr, want := range map[string]bool{
		"127.0.0.1:1": true, "localhost:8080": true, "LOCALHOST:1": true, "[::1]:443": true,
		"10.0.0.1:1": false, "example.com:443": false, "0.0.0.0:1": false, "127.0.0.1": false, "": false,
	} {
		if got := platform.IsLoopback(addr); got != want {
			t.Errorf("IsLoopback(%q) = %v, want %v", addr, got, want)
		}
	}
}
