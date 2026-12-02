// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"net"
	"strings"
	"sync"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

const (
	goodToken  = "t-member"
	adminToken = "t-admin"
	acct       = "acct-1"
)

// fakeAPI is a Platform API with canned answers. It stands in for the real control plane, which
// the integration tests of the platform package exercise against PostgreSQL.
type fakeAPI struct {
	controlplanev1.UnimplementedAgentsServer
	controlplanev1.UnimplementedDeploymentsServer
	controlplanev1.UnimplementedPromotionsServer
	controlplanev1.UnimplementedFleetsServer
	mu      sync.Mutex
	calls   []string
	lastDep *controlplanev1.DeployAgentReleaseRequest
	lastRB  *controlplanev1.RollbackDeploymentRequest
}

func (f *fakeAPI) record(s string) { f.mu.Lock(); f.calls = append(f.calls, s); f.mu.Unlock() }

func (f *fakeAPI) ListEnvironments(context.Context, *controlplanev1.ListEnvironmentsRequest) (*controlplanev1.ListEnvironmentsResponse, error) {
	return &controlplanev1.ListEnvironmentsResponse{Environments: []*controlplanev1.Environment{{Name: "dev", Enabled: true}, {Name: "stg"}, {Name: "prod", Enabled: true}}}, nil
}

func (f *fakeAPI) ListAgents(context.Context, *controlplanev1.ListAgentsRequest) (*controlplanev1.ListAgentsResponse, error) {
	return &controlplanev1.ListAgentsResponse{Agents: []*controlplanev1.Agent{{Id: "a1", Name: "support"}, {Id: "a2", Name: "billing"}}}, nil
}

func (f *fakeAPI) ListAgentReleases(_ context.Context, r *controlplanev1.ListAgentReleasesRequest) (*controlplanev1.ListAgentReleasesResponse, error) {
	if r.GetAgentId() == "a1" {
		return &controlplanev1.ListAgentReleasesResponse{Releases: []*controlplanev1.AgentRelease{{Number: 1, Status: "published", Digest: "sha256:a"}, {Number: 2, Status: "published", Digest: "sha256:b"}}}, nil
	}
	return &controlplanev1.ListAgentReleasesResponse{}, nil
}

func (f *fakeAPI) GetAgentDraft(context.Context, *controlplanev1.GetAgentDraftRequest) (*controlplanev1.AgentDraft, error) {
	return &controlplanev1.AgentDraft{Revision: 7, ChangedSinceVersion: true}, nil
}

func (f *fakeAPI) CreateAgentRelease(_ context.Context, r *controlplanev1.CreateAgentReleaseRequest) (*controlplanev1.AgentRelease, error) {
	f.record("publish:" + r.GetAgentId())
	return &controlplanev1.AgentRelease{Number: 3}, nil
}

func (f *fakeAPI) GetDeploymentStatus(_ context.Context, r *controlplanev1.GetDeploymentStatusRequest) (*controlplanev1.DeploymentStatus, error) {
	if r.GetAgentId() == "a1" && r.GetEnvironment() == "dev" {
		return &controlplanev1.DeploymentStatus{
			AgentId: "a1", Environment: "dev", Version: 1, Digest: "sha256:a", DesiredGeneration: 4, DesiredState: "ACTIVE", Phase: "Progressing",
			Observations: []*controlplanev1.FleetObservation{{FleetId: "eu", Generation: 4, Phase: "Ready", Digest: "sha256:a"}, {FleetId: "us", Generation: 3, Phase: "Ready", Digest: "sha256:x"}},
		}, nil
	}
	return nil, status.Error(codes.NotFound, "nothing is deployed")
}

// ListDeployments is as strict as the real API: it lists one environment's history, and an
// empty environment is refused (found by running the UI against the real control plane).
func (f *fakeAPI) ListDeployments(_ context.Context, r *controlplanev1.ListDeploymentsRequest) (*controlplanev1.ListDeploymentsResponse, error) {
	if r.GetEnvironment() == "" {
		return nil, status.Error(codes.InvalidArgument, `unknown environment "" (dev, stg or prod)`)
	}
	if r.GetEnvironment() != "dev" {
		return &controlplanev1.ListDeploymentsResponse{}, nil
	}
	return &controlplanev1.ListDeploymentsResponse{Deployments: []*controlplanev1.Deployment{{Id: "d1", Environment: "dev", Kind: "deploy", Status: "applying", Version: 1, Generation: 4}}}, nil
}

func (f *fakeAPI) DeployAgentRelease(_ context.Context, r *controlplanev1.DeployAgentReleaseRequest) (*controlplanev1.Deployment, error) {
	f.mu.Lock()
	f.lastDep = r
	f.mu.Unlock()
	if r.GetExpectedGeneration() == 99 {
		return nil, status.Error(codes.Aborted, "generation moved")
	}
	return &controlplanev1.Deployment{Id: "d2", Generation: r.GetExpectedGeneration() + 1}, nil
}

func (f *fakeAPI) RollbackDeployment(_ context.Context, r *controlplanev1.RollbackDeploymentRequest) (*controlplanev1.Deployment, error) {
	f.mu.Lock()
	f.lastRB = r
	f.mu.Unlock()
	return &controlplanev1.Deployment{Id: "d3"}, nil
}

func (f *fakeAPI) ListPromotions(context.Context, *controlplanev1.ListPromotionsRequest) (*controlplanev1.ListPromotionsResponse, error) {
	return &controlplanev1.ListPromotionsResponse{Promotions: []*controlplanev1.Promotion{{Id: "p1", AgentId: "a1", Version: 2, FromEnvironment: "dev", ToEnvironment: "prod", State: "awaiting_approval", RequiresApproval: true}}}, nil
}

func (f *fakeAPI) ApprovePromotion(_ context.Context, r *controlplanev1.DecidePromotionRequest) (*controlplanev1.Promotion, error) {
	f.record("approve:" + r.GetPromotionId())
	return &controlplanev1.Promotion{Id: r.GetPromotionId(), State: "approved"}, nil
}

func (f *fakeAPI) RejectPromotion(_ context.Context, r *controlplanev1.DecidePromotionRequest) (*controlplanev1.Promotion, error) {
	f.record("reject:" + r.GetPromotionId())
	return &controlplanev1.Promotion{Id: r.GetPromotionId(), State: "rejected"}, nil
}

func (f *fakeAPI) ListFleets(ctx context.Context, _ *controlplanev1.ListFleetsRequest) (*controlplanev1.ListFleetsResponse, error) {
	if md, _ := metadata.FromIncomingContext(ctx); !strings.Contains(strings.Join(md.Get("authorization"), ""), adminToken) {
		return nil, status.Error(codes.PermissionDenied, "administered by the platform")
	}
	return &controlplanev1.ListFleetsResponse{Fleets: []*controlplanev1.Fleet{{Id: "f1", Name: "eu-dev", FleetClass: "nonprod", Status: "active"}}}, nil
}

func (f *fakeAPI) ListRuntimePools(context.Context, *controlplanev1.ListRuntimePoolsRequest) (*controlplanev1.ListRuntimePoolsResponse, error) {
	return &controlplanev1.ListRuntimePoolsResponse{Pools: []*controlplanev1.RuntimePool{{Name: "shared", Generation: 2, ObservedGeneration: 1, ReplicasMin: 1, ReplicasMax: 3, ReadyReplicas: 1, InSync: false}}}, nil
}

func startFake(t *testing.T) (*fakeAPI, string) {
	t.Helper()
	f := &fakeAPI{}
	srv := grpc.NewServer(grpc.UnaryInterceptor(func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
		md, _ := metadata.FromIncomingContext(ctx)
		got := strings.Join(md.Get("authorization"), "")
		if got != "Bearer "+goodToken && got != "Bearer "+adminToken {
			return nil, status.Error(codes.Unauthenticated, "bad token")
		}
		return next(ctx, req)
	}))
	controlplanev1.RegisterAgentsServer(srv, f)
	controlplanev1.RegisterDeploymentsServer(srv, f)
	controlplanev1.RegisterPromotionsServer(srv, f)
	controlplanev1.RegisterFleetsServer(srv, f)
	l, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(srv.Stop)
	return f, l.Addr().String()
}

func connected(t *testing.T, token string) (*Control, *fakeAPI) {
	t.Helper()
	f, addr := startFake(t)
	c := NewControl()
	t.Cleanup(func() { _ = c.ControlDisconnect() })
	if _, err := c.ControlConnect(ControlConnection{Address: addr, Token: token, AccountID: acct}); err != nil {
		t.Fatalf("connect: %v", err)
	}
	return c, f
}

func TestControlRefusesEverythingBeforeItIsConnected(t *testing.T) {
	c := NewControl()
	if _, err := c.ControlOverview(); err == nil || !strings.Contains(err.Error(), "not connected") {
		t.Fatalf("overview before connect = %v", err)
	}
	if err := c.ControlDeploy("a1", "dev", 1, 0); err == nil {
		t.Fatal("deploy before connect succeeded")
	}
	if _, err := c.ControlConnect(ControlConnection{Address: "", Token: "x", AccountID: acct}); err == nil {
		t.Fatal("connect without an address succeeded")
	}
}

func TestAPlatformAdministratorCanConnectWithoutAnAccountAndSeesOnlyFleets(t *testing.T) {
	_, addr := startFake(t)
	admin := NewControl()
	t.Cleanup(func() { _ = admin.ControlDisconnect() })
	info, err := admin.ControlConnect(ControlConnection{Address: addr, Token: adminToken})
	if err != nil || info.AccountID != "" {
		t.Fatalf("an administrator without an account = %+v, %v", info, err)
	}
	if f, err := admin.ControlFleets(); err != nil || !f.Allowed || len(f.Fleets) != 1 {
		t.Fatalf("fleets = %+v, %v", f, err)
	}
	if _, err := admin.ControlOverview(); err == nil || !strings.Contains(err.Error(), "account") {
		t.Fatalf("an overview without an account = %v, want a message that asks for one", err)
	}
	// A member who is not an administrator needs an account: without one there is nothing to show.
	member := NewControl()
	if _, err := member.ControlConnect(ControlConnection{Address: addr, Token: goodToken}); err == nil || !strings.Contains(err.Error(), "account") {
		t.Fatalf("a member without an account = %v, want a message that asks for one", err)
	}
}

func TestControlConnectChecksTheCredentialAndNeverEchoesIt(t *testing.T) {
	_, addr := startFake(t)
	c := NewControl()
	_, err := c.ControlConnect(ControlConnection{Address: addr, Token: "wrong-secret-token", AccountID: acct})
	if err == nil || strings.Contains(err.Error(), "wrong-secret-token") {
		t.Fatalf("a wrong token = %v, want a refusal that does not repeat the token", err)
	}
	info, err := c.ControlConnect(ControlConnection{Address: addr, Token: goodToken, AccountID: acct})
	if err != nil || info.AccountID != acct || len(info.Environments) != 3 {
		t.Fatalf("connect = %+v, %v", info, err)
	}
	if strings.Contains(strings.ToLower(info.Address+info.AccountID), goodToken) {
		t.Fatal("the connection info repeats the token")
	}
}

func TestControlOverviewMapsSyncHealthAndWhatIsBehind(t *testing.T) {
	c, _ := connected(t, goodToken)
	o, err := c.ControlOverview()
	if err != nil {
		t.Fatal(err)
	}
	if len(o.Agents) != 2 || o.Agents[0].Name != "billing" || o.Agents[1].Name != "support" {
		t.Fatalf("agents = %+v", o.Agents)
	}
	support := o.Agents[1]
	if support.LatestVersion != 2 || !support.OutOfDate {
		t.Fatalf("support = %+v, want latest 2 and out of date", support)
	}
	dev := support.Cells[0]
	if dev.Environment != "dev" || !dev.Deployed || dev.Sync != "OutOfSync" || dev.Health != "Progressing" || len(dev.Fleets) != 2 || dev.Fleets[1].InSync {
		t.Fatalf("support in dev = %+v", dev)
	}
	if o.Counts.OutOfSync != 1 || o.Counts.Deployed != 1 || o.Counts.AgentsOutOfDate != 1 {
		t.Fatalf("counts = %+v", o.Counts)
	}
}

func TestControlFleetsAreForPlatformAdministratorsOnlyAndSaysSoInsteadOfFailing(t *testing.T) {
	member, _ := connected(t, goodToken)
	got, err := member.ControlFleets()
	if err != nil || got.Allowed || got.Reason == "" {
		t.Fatalf("a member = %+v, %v, want not allowed with a reason", got, err)
	}
	admin, _ := connected(t, adminToken)
	got, err = admin.ControlFleets()
	if err != nil || !got.Allowed || len(got.Fleets) != 1 || got.Fleets[0].Pools[0].InSync || !got.Fleets[0].OutOfSync || got.Counts.PoolsOutOfSync != 1 {
		t.Fatalf("an administrator = %+v, %v", got, err)
	}
}

func TestControlDeployAndRollbackCarryTheGenerationTheUserSaw(t *testing.T) {
	c, f := connected(t, goodToken)
	if err := c.ControlDeploy("a1", "dev", 2, 4); err != nil {
		t.Fatal(err)
	}
	if r := f.lastDep; r.GetAccountId() != acct || r.GetAgentId() != "a1" || r.GetEnvironment() != "dev" || r.GetVersion() != 2 || r.GetExpectedGeneration() != 4 {
		t.Fatalf("deploy request = %+v", r)
	}
	if err := c.ControlRollback("a1", "dev", 5); err != nil || f.lastRB.GetExpectedGeneration() != 5 {
		t.Fatalf("rollback = %v, %+v", err, f.lastRB)
	}
	// A change made by someone else meanwhile is reported as a conflict the user can act on.
	if err := c.ControlDeploy("a1", "dev", 2, 99); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("a stale generation = %v, want a message that says it changed", err)
	}
}

func TestControlAgentDetailPromotionsAndPublish(t *testing.T) {
	c, f := connected(t, goodToken)
	d, err := c.ControlAgent("a1")
	if err != nil || len(d.Versions) != 2 || d.Versions[0].Number != 2 || !d.DraftChanged || len(d.Deployments) != 1 {
		t.Fatalf("detail = %+v, %v, want newest version first", d, err)
	}
	p, err := c.ControlPromotions("")
	if err != nil || len(p) != 1 || !p[0].RequiresApproval || p[0].State != "awaiting_approval" {
		t.Fatalf("promotions = %+v, %v", p, err)
	}
	if err := c.ControlDecidePromotion("p1", true, "ok"); err != nil {
		t.Fatal(err)
	}
	if err := c.ControlDecidePromotion("p1", false, "no"); err != nil {
		t.Fatal(err)
	}
	if v, err := c.ControlPublish("a1"); err != nil || v != 3 {
		t.Fatalf("publish = %d, %v", v, err)
	}
	if got := strings.Join(f.calls, ","); got != "approve:p1,reject:p1,publish:a1" {
		t.Fatalf("calls = %s", got)
	}
}
