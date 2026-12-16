//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package stack

import (
	"context"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/auth"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/controlplane/apiserver"
	"github.com/robotelos/robotelos/runtime/controlplane/fleets"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/fleetstatus"
	"github.com/robotelos/robotelos/runtime/controlplane/platformapi"
	"github.com/robotelos/robotelos/runtime/internal/domain/apiidentity"
)

// API is the real Platform API (gRPC) served over the stack's services on a loopback port.
// It authenticates the test way: the bearer token is "user:" and a user id, so a test acts as
// any member of any account. Never use this authentication outside tests.
type API struct {
	Addr string
	// Stop stops the server and waits for it to end. It is safe to call twice, and a test cleanup
	// calls it too. ServeAPI(t, api.Addr) then starts a new server on the same address.
	Stop func()
	// AdminID is the platform administrator that may manage fleets and pools.
	AdminID string
	Fleets  *fleets.Service
}

// Token returns the bearer token that authenticates as the user.
func Token(userID string) string { return "user:" + userID }

// ServeAPI starts the Platform API on addr (127.0.0.1:0 when empty) and stops it with the test.
func (s *Stack) ServeAPI(t testing.TB, addr string) *API {
	t.Helper()
	if addr == "" {
		addr = "127.0.0.1:0"
	}
	adminID := uuid.NewString()
	s.SetPlatformAdmin(adminID)
	fleetSvc, err := fleets.New(s.Env.Control, func(id string) bool { return id == adminID })
	if err != nil {
		t.Fatal(err)
	}
	accountFleets, err := fleetstatus.New(s.Env.App)
	if err != nil {
		t.Fatal(err)
	}
	authenticate := func(ctx context.Context) (context.Context, error) {
		token, err := auth.AuthFromMD(ctx, "bearer")
		if err != nil || !strings.HasPrefix(token, "user:") {
			return nil, status.Error(codes.Unauthenticated, "authentication required")
		}
		return apiidentity.WithPrincipal(ctx, apiidentity.Principal{UserID: strings.TrimPrefix(token, "user:")}), nil
	}
	logger := s.Log
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	server := apiserver.New(authenticate, controlplanev1.UnimplementedAccountsServer{}, logger)
	platformapi.Services{
		Agents: s.Agents, Deploy: s.Deploy, Audit: s.Audit, FleetEvents: s.FleetEvents, AccountFleets: accountFleets, Fleets: fleetSvc, Models: s.Models,
		Prompts: s.Prompts, Skills: s.Skills, McpServers: s.McpServers, TestFixtures: s.TestFixtures, Channels: s.Channels, VoiceCatalog: s.VoiceCatalog,
		Usage: s.Usage, CredentialLinks: s.Intake, Secrets: s.SecretVersions, IntakeGrants: s.IntakeGrants, Logger: logger,
	}.Register(server)
	l, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); _ = server.Serve(l) }()
	var once sync.Once
	stop := func() { once.Do(func() { server.Stop(); wg.Wait() }) }
	t.Cleanup(stop)
	return &API{Addr: l.Addr().String(), Stop: stop, AdminID: adminID, Fleets: fleetSvc}
}
