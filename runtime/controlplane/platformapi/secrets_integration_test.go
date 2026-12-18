//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/auth"
	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/controlplane/apiserver"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/intakegrants"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/mcpservers"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/secretintake"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/secrets"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/signingkeys"
	"github.com/robotelos/robotelos/runtime/controlplane/models"
	"github.com/robotelos/robotelos/runtime/controlplane/platformapi"
	"github.com/robotelos/robotelos/runtime/controlplane/platformtest/stack"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/domain/apiidentity"
	"github.com/robotelos/robotelos/runtime/internal/domain/intakegrant"
)

type secretsAPI struct {
	s       *stack.Stack
	tn      stack.Tenant
	ring    *signingkeys.Ring
	client  controlplanev1.SecretsClient
	gateway http.Handler
	model   models.Model
	fleet   platformtest.Fleet
}

// newSecretsAPI serves the Secrets API the way the server registers it (platformapi.Services), with or without a signer.
func newSecretsAPI(t *testing.T, withSigner bool) *secretsAPI {
	t.Helper()
	s := stack.New(t)
	tn := s.NewTenant()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ring, err := signingkeys.New(key)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := secrets.New(s.Env.App, models.CredentialKind{}, mcpservers.CredentialKind{})
	if err != nil {
		t.Fatal(err)
	}
	services := platformapi.Services{Secrets: svc}
	if withSigner {
		services.IntakeGrants, err = intakegrants.New(intakegrants.Config{Pool: s.Env.App, Signer: ring, Kinds: []secretintake.Kind{models.CredentialKind{}, mcpservers.CredentialKind{}}})
		if err != nil {
			t.Fatal(err)
		}
	}
	authenticate := func(ctx context.Context) (context.Context, error) {
		token, err := auth.AuthFromMD(ctx, "bearer")
		if err != nil || !strings.HasPrefix(token, "user:") {
			return nil, status.Error(codes.Unauthenticated, "authentication required")
		}
		return apiidentity.WithPrincipal(ctx, apiidentity.Principal{UserID: strings.TrimPrefix(token, "user:")}), nil
	}
	server := apiserver.New(authenticate, controlplanev1.UnimplementedAccountsServer{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	services.Register(server)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)
	conn, err := grpc.NewClient(listener.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	mux := runtime.NewServeMux(apiserver.GatewayOptions()...)
	if err := services.RegisterGateway(context.Background(), mux, conn); err != nil {
		t.Fatal(err)
	}
	model, err := s.Models.Create(s.Env.Ctx(), tn.Owner, models.Spec{Name: "gpt", Provider: "openai", ProviderModelID: "gpt-4.1", AuthStrategy: "api_key"})
	if err != nil {
		t.Fatal(err)
	}
	return &secretsAPI{s: s, tn: tn, ring: ring, client: controlplanev1.NewSecretsClient(conn), gateway: mux, model: model, fleet: s.Env.NewFleet("nonprod", tn.Account)}
}

func (a *secretsAPI) issueRequest() *controlplanev1.IssueSecretIntakeGrantRequest {
	return &controlplanev1.IssueSecretIntakeGrantRequest{AccountId: a.tn.Account.ID, FleetId: a.fleet.ID, Environment: "dev", SecretRef: a.model.SecretRef}
}

// The issue RPC is the production caller of intakegrants.Issue: a member who manages models gets a grant the fleet's
// verifier accepts, and the version is recorded for the fleet.
func TestTheIssueRPCHandsOutAVerifiableGrantAndRecordsTheVersion(t *testing.T) {
	a := newSecretsAPI(t, true)
	got, err := a.client.IssueSecretIntakeGrant(as(a.tn.Owner.UserID), a.issueRequest())
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := intakegrant.NewVerifier(func(context.Context) ([]byte, error) { return a.ring.JWKS(), nil }, a.fleet.ID)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := verifier.Verify(context.Background(), got.GetToken())
	if err != nil {
		t.Fatalf("the fleet refuses the grant: %v", err)
	}
	if claims.VersionID != got.GetVersionId() || got.GetFleetId() != a.fleet.ID || got.GetEnvironment() != "dev" || got.GetSecretRef() != a.model.SecretRef || got.GetExpiresAt() == nil {
		t.Errorf("response %v does not match the claims %+v", got, claims)
	}
	if n := a.s.Env.Count(`SELECT count(*) FROM secret_versions WHERE fleet_id = $1 AND version_id = $2`, a.fleet.ID, got.GetVersionId()); n != 1 {
		t.Errorf("%d grant records, want 1", n)
	}
	if n := a.s.Env.Count(`SELECT count(*) FROM audit_events WHERE audit_events::text LIKE '%' || $1 || '%'`, got.GetToken()); n != 0 {
		t.Errorf("the token is in %d audit rows", n)
	}
}

func TestTheIssueRPCRefusesWhatIssueRefuses(t *testing.T) {
	a := newSecretsAPI(t, true)
	if _, err := a.client.IssueSecretIntakeGrant(as(a.tn.Reporter.UserID), a.issueRequest()); status.Code(err) != codes.PermissionDenied {
		t.Errorf("a reporter: %v, want PermissionDenied", err)
	}
	foreign := a.issueRequest()
	foreign.FleetId = a.s.Env.NewFleet("nonprod").ID
	if _, err := a.client.IssueSecretIntakeGrant(as(a.tn.Owner.UserID), foreign); status.Code(err) != codes.NotFound {
		t.Errorf("a fleet not granted to the account: %v, want NotFound", err)
	}
	bad := a.issueRequest()
	bad.SecretRef = "secret://other/x"
	if _, err := a.client.IssueSecretIntakeGrant(as(a.tn.Owner.UserID), bad); status.Code(err) != codes.InvalidArgument {
		t.Errorf("a reference of no kind: %v, want InvalidArgument", err)
	}
	if _, err := a.client.IssueSecretIntakeGrant(context.Background(), a.issueRequest()); status.Code(err) != codes.Unauthenticated {
		t.Errorf("no credential: %v, want Unauthenticated", err)
	}
	if n := a.s.Env.Count(`SELECT count(*) FROM secret_versions WHERE account_id = $1`, a.tn.Account.ID); n != 0 {
		t.Errorf("%d grant records after refusals", n)
	}
}

func TestWithoutASignerTheIssueRPCIsAFailedPrecondition(t *testing.T) {
	a := newSecretsAPI(t, false)
	if _, err := a.client.IssueSecretIntakeGrant(as(a.tn.Owner.UserID), a.issueRequest()); status.Code(err) != codes.FailedPrecondition {
		t.Errorf("err = %v, want FailedPrecondition", err)
	}
}

// Revoke and read over the REST routes of the gateway: POST .../secrets/{id}/versions/{version_id}:revoke and
// GET .../secrets/{id}. The bodies hold the version id, the environment and the state, nothing else.
func TestRevokeAndGetOverTheRESTRoutes(t *testing.T) {
	a := newSecretsAPI(t, true)
	grant, err := a.client.IssueSecretIntakeGrant(as(a.tn.Owner.UserID), a.issueRequest())
	if err != nil {
		t.Fatal(err)
	}
	modelID := strings.TrimPrefix(a.model.SecretRef, models.SecretRefPrefix)
	base := "/api/v1/accounts/" + a.tn.Account.ID + "/secrets/" + modelID
	call := func(method, path string) (int, map[string]any) {
		req := httptest.NewRequest(method, path, strings.NewReader("{}"))
		req.Header.Set("Authorization", "Bearer user:"+a.tn.Owner.UserID)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		a.gateway.ServeHTTP(rec, req)
		var body map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if strings.Contains(rec.Body.String(), grant.GetToken()) {
			t.Errorf("%s %s returns the grant's token", method, path)
		}
		return rec.Code, body
	}
	code, body := call(http.MethodGet, base)
	if code != http.StatusOK || !strings.Contains(asJSON(body), "SECRET_VERSION_STATE_GRANTED") {
		t.Fatalf("GET before the revocation: %d %v", code, body)
	}
	code, body = call(http.MethodPost, base+"/versions/"+grant.GetVersionId()+":revoke")
	if code != http.StatusOK || body["versionId"] != grant.GetVersionId() || body["environment"] != "dev" || body["state"] != "SECRET_VERSION_STATE_PENDING" {
		t.Fatalf("revoke: %d %v", code, body)
	}
	if len(body) != 3 {
		t.Errorf("the revoke response holds more than version, environment and state: %v", body)
	}
	if code, _ := call(http.MethodPost, base+"/versions/"+grant.GetVersionId()+":revoke"); code != http.StatusOK {
		t.Errorf("a repeated revoke: %d", code)
	}
	if code, _ := call(http.MethodPost, "/api/v1/accounts/"+a.tn.Account.ID+"/secrets/"+modelID+"/versions/not-an-id:revoke"); code != http.StatusNotFound {
		t.Errorf("a malformed version: %d, want 404", code)
	}
	code, body = call(http.MethodGet, base)
	if code != http.StatusOK || !strings.Contains(asJSON(body), "SECRET_VERSION_STATE_PENDING") {
		t.Errorf("GET after the revocation: %d %v", code, body)
	}
}

func asJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
