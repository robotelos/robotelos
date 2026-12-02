//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/structpb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/platform"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/deploy"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/stack"
)

// TestServeDemoControlPlane serves a real control plane (PostgreSQL, the reconciler, the fleet
// coordinator, live fleet agents and the Platform API) with seeded data, for the management UI
// and its browser tests. It is opt-in and runs until interrupted or ROBOTELOS_DEMO_FOR elapses:
//
//	ROBOTELOS_DEMO=1 go test -tags integration -run TestServeDemoControlPlane -timeout 0 -v ./runtime/internal/controlplane/e2e
//
// It prints one line, ROBOTELOS_DEMO_READY, with the API address, the account id and tokens. The
// tokens work only against this test server (the API authenticates "user:<id>" here) and open
// nothing else.
func TestServeDemoControlPlane(t *testing.T) {
	if os.Getenv("ROBOTELOS_DEMO") == "" {
		t.Skip("set ROBOTELOS_DEMO=1 to serve the demo control plane")
	}
	addr := os.Getenv("ROBOTELOS_DEMO_ADDR")
	if addr == "" {
		addr = "127.0.0.1:18080"
	}
	s := stack.New(t)
	s.Coordinator.SetPollInterval(50 * time.Millisecond)
	api := s.ServeAPI(t, addr)
	tn := s.NewTenant()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if d, err := time.ParseDuration(os.Getenv("ROBOTELOS_DEMO_FOR")); err == nil && d > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, d)
		defer cancel()
	}
	dbctx := s.Env.Ctx()

	// Three fleets. eu-dev follows the control plane live. us-dev follows it until its link is
	// cut, so later deployments show as out of sync there. eu-prod has no agent running at all.
	euDev := newSite(t, s, "nonprod", tn.Account)
	usDev := newSite(t, s, "nonprod", tn.Account)
	euProd := newSite(t, s, "prod", tn.Account)
	rename(t, s, euDev.fleet.ID, "eu-dev")
	rename(t, s, usDev.fleet.ID, "us-dev")
	rename(t, s, euProd.fleet.ID, "eu-prod")

	go func() { _ = s.Reconciler.Run(ctx, 100*time.Millisecond) }()
	go func() { _ = euDev.agent.Run(ctx) }()
	go func() { _ = usDev.agent.Run(ctx) }()

	// Agents: published at different points, deployed to different places.
	support, _ := s.Publish(t, tn, "support")
	s.Republish(t, tn, support.ID, 0.3)
	billing, _ := s.Publish(t, tn, "billing")
	s.Publish(t, tn, "triage")
	research, _ := s.Publish(t, tn, "research")
	s.Republish(t, tn, research.ID, 0.5)
	deployTo := func(agent string, version int, env string, expected int64) {
		t.Helper()
		if _, err := s.Deploy.Deploy(dbctx, tn.Developer, deploy.DeployInput{AgentID: agent, VersionNumber: version, Environment: env, ExpectedGeneration: expected}); err != nil {
			t.Fatalf("deploy %s v%d to %s: %v", agent, version, env, err)
		}
	}
	deployTo(support.ID, 1, "dev", 0)
	deployTo(billing.ID, 1, "dev", 0)
	deployTo(research.ID, 1, "dev", 0) // v2 exists and is not deployed: this agent is behind

	// Pools of the fleets.
	admin, err := platform.Dial(platform.Options{Address: api.Addr, Token: stack.Token(api.AdminID)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = admin.Close() }()
	profile, _ := structpb.NewStruct(map[string]any{"image": "robotelos/runtime:demo"})
	for _, f := range []string{euDev.fleet.ID, usDev.fleet.ID, euProd.fleet.ID} {
		if _, err := admin.Fleets.PutRuntimePool(dbctx, &controlplanev1.PutRuntimePoolRequest{FleetId: f, Name: "shared", Profile: profile, ReplicasMin: 2, ReplicasMax: 6}); err != nil {
			t.Fatal(err)
		}
	}

	// Let the live fleets settle, then cut us-dev off and deploy again: it now lags behind.
	waitFor(t, 30*time.Second, func() bool {
		st, err := s.Deploy.Status(dbctx, tn.Developer, support.ID, "dev")
		return err == nil && st.Phase == deploy.PhaseReady
	})
	usDev.link.SetDown(true)
	deployTo(support.ID, 2, "dev", 1)

	// A promotion that waits for an approval.
	if _, err := s.Deploy.RecordEvaluation(dbctx, tn.Developer, deploy.EvaluationInput{AgentID: support.ID, VersionNumber: 2, Environment: "dev", Name: "regression-suite", Passed: true}); err != nil {
		t.Logf("evaluation: %v", err)
	}
	if _, err := s.Deploy.RequestPromotion(dbctx, tn.Developer, deploy.PromotionInput{AgentID: support.ID, VersionNumber: 2, From: "dev", To: "prod"}); err != nil {
		t.Logf("promotion: %v", err)
	}

	fmt.Printf("ROBOTELOS_DEMO_READY addr=%s account=%s owner_token=%s developer_token=%s admin_token=%s\n",
		api.Addr, tn.Account.ID, stack.Token(tn.Owner.UserID), stack.Token(tn.Developer.UserID), stack.Token(api.AdminID))
	<-ctx.Done()
}

func rename(t *testing.T, s *stack.Stack, fleetID, name string) {
	t.Helper()
	s.Env.Exec(`UPDATE fleets SET name = $1 WHERE id = $2`, name, fleetID)
}
