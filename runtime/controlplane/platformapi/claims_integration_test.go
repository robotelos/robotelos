//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"io"
	"log/slog"
	"testing"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/controlplane/accounts"
	"github.com/robotelos/robotelos/runtime/controlplane/apiserver"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/accountapi"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/apiaccess"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/conversationaccess"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/signingkeys"
	"github.com/robotelos/robotelos/runtime/controlplane/platformtest/stack"
	"github.com/robotelos/robotelos/runtime/internal/domain/apiidentity"

	"github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/auth"
)

// roleSelector answers the issuer as the control plane would after reading a membership: this role, in this account.
type roleSelector struct{ account accounts.Account }

// oneFleet resolves every conversation token to one fleet.
type oneFleet struct{}

func (oneFleet) ResolveFleet(context.Context, string, string, string) (string, error) {
	return "6f1c2b9e-3a1d-4c55-9d0e-1a2b3c4d5e6f", nil
}

func (r roleSelector) SelectableAccount(context.Context, string, string) (accounts.Account, error) {
	return r.account, nil
}

type claimed struct {
	*api
	ring *signingkeys.Ring
}

func newClaimedAPI(t *testing.T) claimed {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ring, err := signingkeys.New(key)
	if err != nil {
		t.Fatal(err)
	}
	verifier := apiaccess.NewVerifier(ring.JWKS)
	a := newAPIWith(t, nil, func(_ stack.Tenant, next auth.AuthFunc) (auth.AuthFunc, []grpc.ServerOption) {
		return apiserver.Claimed(next, verifier)
	})
	return claimed{api: a, ring: ring}
}

// token is what the control plane would hand a caller of this role in this account, for the scopes.
func (c claimed) token(t *testing.T, userID, accountID, role string, scopes ...string) context.Context {
	t.Helper()
	issuer, err := apiaccess.NewIssuer(roleSelector{account: accounts.Account{ID: accountID, AccountRole: role}}, c.ring)
	if err != nil {
		t.Fatal(err)
	}
	tok, err := issuer.Issue(context.Background(), apiidentity.Principal{UserID: userID}, accountID, scopes)
	if err != nil {
		t.Fatal(err)
	}
	return metadata.AppendToOutgoingContext(context.Background(), "authorization", "Bearer "+tok.AccessToken)
}

func (c claimed) agentCount(name string) int64 {
	return c.s.Env.Count(`SELECT count(*) FROM agents WHERE account_id = $1 AND name = $2`, c.tn.Account.ID, name)
}

// The proof that membership is a claim: a user who has no membership row at all acts in the account because a token the
// control plane signed says they hold the developer role there.
func TestAUserWithNoMembershipRowActsThroughTheRoleOfAVerifiedToken(t *testing.T) {
	c := newClaimedAPI(t)
	stranger := uuid.NewString()
	if n := c.s.Env.Count(`SELECT count(*) FROM accounts_memberships WHERE user_id = $1`, stranger); n != 0 {
		t.Fatalf("setup: the user has %d memberships", n)
	}
	// The user must exist for the audit and the creator columns; they are not a member of anything.
	c.s.Env.Exec(`INSERT INTO robotelos_users (user_id, email) VALUES ($1, $2)`, stranger, stranger+"@example.test")

	ctx := c.token(t, stranger, c.tn.Account.ID, "developer", "agents:create", "agents:read")
	created, err := c.agents.CreateAgent(ctx, &controlplanev1.CreateAgentRequest{AccountId: c.tn.Account.ID, Name: "claim-only", Spec: c.spec()})
	if err != nil {
		t.Fatalf("CreateAgent with a developer claim: %v", err)
	}
	if got := c.agentCount("claim-only"); got != 1 {
		t.Fatalf("agents = %d, want 1", got)
	}
	if _, err := c.agents.GetAgentDraft(ctx, &controlplanev1.GetAgentDraftRequest{AccountId: c.tn.Account.ID, AgentId: created.GetAgent().GetId()}); err != nil {
		t.Fatalf("GetAgentDraft with the same claim: %v", err)
	}
}

func TestTheRoleOfTheTokenLimitsWhatItCanDoAndTheScopeLimitsWhichMethods(t *testing.T) {
	c := newClaimedAPI(t)
	user := c.tn.Developer.UserID
	create := func(ctx context.Context, name string) error {
		_, err := c.agents.CreateAgent(ctx, &controlplanev1.CreateAgentRequest{AccountId: c.tn.Account.ID, Name: name, Spec: c.spec()})
		return err
	}
	// A reporter may read, not create: the scope is there, the role does not hold agents.create.
	if err := create(c.token(t, user, c.tn.Account.ID, "reporter", "agents:create"), "by-reporter"); code(err) != codes.PermissionDenied || c.agentCount("by-reporter") != 0 {
		t.Fatalf("a reporter claim creating = %v, agents %d; want PermissionDenied and none", err, c.agentCount("by-reporter"))
	}
	// A developer whose token has only the read scope may not create: the role holds it, the scope does not open the method.
	if err := create(c.token(t, user, c.tn.Account.ID, "developer", "agents:read"), "by-reader"); code(err) != codes.PermissionDenied || c.agentCount("by-reader") != 0 {
		t.Fatalf("a read-only token creating = %v, agents %d; want PermissionDenied and none", err, c.agentCount("by-reader"))
	}
	// A role that does not exist holds nothing.
	if err := create(c.token(t, user, c.tn.Account.ID, "superuser", "agents:create"), "by-nobody"); code(err) != codes.PermissionDenied || c.agentCount("by-nobody") != 0 {
		t.Fatalf("an unknown role = %v, agents %d; want PermissionDenied and none", err, c.agentCount("by-nobody"))
	}
	// A method no scope names is closed by default, whatever the role.
	own, _ := c.agents.CreateAgent(as(user), &controlplanev1.CreateAgentRequest{AccountId: c.tn.Account.ID, Name: "to-keep", Spec: c.spec()})
	ownerCtx := c.token(t, c.tn.Owner.UserID, c.tn.Account.ID, "owner", "agents:create", "agents:read")
	if _, err := c.agents.DeleteAgent(ownerCtx, &controlplanev1.DeleteAgentRequest{AccountId: c.tn.Account.ID, AgentId: own.GetAgent().GetId(), Force: true}); code(err) != codes.PermissionDenied || c.agentCount("to-keep") != 1 {
		t.Fatalf("DeleteAgent with an owner token = %v; want PermissionDenied, and the agent stays", err)
	}
}

func TestATokenForOneAccountDoesNothingInAnother(t *testing.T) {
	c := newClaimedAPI(t)
	other := c.s.NewTenant()
	ctx := c.token(t, c.tn.Developer.UserID, c.tn.Account.ID, "developer", "agents:create")
	if _, err := c.agents.CreateAgent(ctx, &controlplanev1.CreateAgentRequest{AccountId: other.Account.ID, Name: "cross", Spec: c.spec()}); code(err) != codes.PermissionDenied {
		t.Fatalf("a token for account A used on account B = %v, want PermissionDenied", err)
	}
	if n := c.s.Env.Count(`SELECT count(*) FROM agents WHERE account_id = $1 AND name = 'cross'`, other.Account.ID); n != 0 {
		t.Fatalf("agents in the other account = %d, want 0", n)
	}
}

func TestTheControlAPIDoesNotAcceptTheConversationToken(t *testing.T) {
	c := newClaimedAPI(t)
	conv, err := conversationaccess.New(roleSelector{account: accounts.Account{ID: c.tn.Account.ID, AccountRole: "owner"}}, conversationaccess.Config{Signer: c.ring, Fleets: oneFleet{}})
	if err != nil {
		t.Fatal(err)
	}
	tok, err := conv.Issue(context.Background(), apiidentity.Principal{UserID: c.tn.Owner.UserID}, conversationaccess.Request{AccountID: c.tn.Account.ID, Environment: "dev"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := metadata.AppendToOutgoingContext(context.Background(), "authorization", "Bearer "+tok.AccessToken)
	if _, err := c.agents.CreateAgent(ctx, &controlplanev1.CreateAgentRequest{AccountId: c.tn.Account.ID, Name: "from-conversation-token", Spec: c.spec()}); code(err) != codes.Unauthenticated {
		t.Fatalf("a conversation token at the Control API = %v, want Unauthenticated", err)
	}
	if c.agentCount("from-conversation-token") != 0 {
		t.Fatal("an agent was created with a conversation token")
	}
}

// The trade-off the ADR states, as a test so nobody is surprised: for an interactive call the claim is the authority until the
// token expires (about five minutes). A membership removed meanwhile does not stop a token already issued; the delegated
// calls of a durable run keep their live check (TestAMembershipThatIsRemovedOrDemotedStopsTheNextDelegatedAttempt).
func TestAnInteractiveClaimOutlivesAMembershipChangeUntilTheTokenExpires(t *testing.T) {
	c := newClaimedAPI(t)
	ctx := c.token(t, c.tn.Developer.UserID, c.tn.Account.ID, "developer", "agents:create")
	c.s.Env.Exec(`DELETE FROM accounts_memberships WHERE user_id = $1 AND account_id = $2`, c.tn.Developer.UserID, c.tn.Account.ID)
	if _, err := c.agents.CreateAgent(ctx, &controlplanev1.CreateAgentRequest{AccountId: c.tn.Account.ID, Name: "after-removal", Spec: c.spec()}); err != nil {
		t.Fatalf("a token issued before the removal: %v; the documented lag is the token lifetime", err)
	}
	// An identity provider's token for the same user, looked up in the database, is refused at once.
	if _, err := c.agents.CreateAgent(as(c.tn.Developer.UserID), &controlplanev1.CreateAgentRequest{AccountId: c.tn.Account.ID, Name: "by-bearer", Spec: c.spec()}); code(err) != codes.PermissionDenied {
		t.Fatalf("the database path after the removal = %v, want PermissionDenied", err)
	}
}

// The token endpoint with the real accounts service: a member asks, with an identity provider's token, for a token with some
// scopes, and uses it at the Agents API; the token is for that account, with the role the database says, and cannot issue
// another.
func TestAMemberGetsAScopedTokenFromTheEndpointAndUsesItAtTheAgentsAPI(t *testing.T) {
	c := newClaimedAPI(t)
	// The production role is robotelos_web (the accounts package tests it); this harness has no such pool, so the owner reads the same rows.
	svc, err := accounts.New(c.s.Env.Admin)
	if err != nil {
		t.Fatal(err)
	}
	issuer, err := apiaccess.NewIssuer(svc, c.ring)
	if err != nil {
		t.Fatal(err)
	}
	endpoint, err := accountapi.New(svc, slog.New(slog.NewTextHandler(io.Discard, nil)), accountapi.WithAPIAccess(issuer))
	if err != nil {
		t.Fatal(err)
	}
	identity := apiidentity.WithPrincipal(context.Background(), apiidentity.Principal{UserID: c.tn.Developer.UserID})

	got, err := endpoint.IssueApiToken(identity, &controlplanev1.IssueApiTokenRequest{AccountId: c.tn.Account.ID, Scopes: []string{"agents:create", "agents:read"}})
	if err != nil {
		t.Fatalf("IssueApiToken: %v", err)
	}
	if got.GetRole() != "developer" || got.GetAccountId() != c.tn.Account.ID || len(got.GetScopes()) != 2 {
		t.Fatalf("token = role %q account %q scopes %v; want the developer role of the database for this account", got.GetRole(), got.GetAccountId(), got.GetScopes())
	}
	ctx := metadata.AppendToOutgoingContext(context.Background(), "authorization", "Bearer "+got.GetAccessToken())
	created, err := c.agents.CreateAgent(ctx, &controlplanev1.CreateAgentRequest{AccountId: c.tn.Account.ID, Name: "from-issued-token", Spec: c.spec()})
	if err != nil {
		t.Fatalf("CreateAgent with the issued token: %v", err)
	}
	if _, err := c.agents.GetAgent(ctx, &controlplanev1.GetAgentRequest{AccountId: c.tn.Account.ID, AgentId: created.GetAgent().GetId()}); err != nil {
		t.Fatalf("GetAgent with the issued token: %v", err)
	}
	// Not a member of that account: no token. An unregistered scope: refused. An API token asking: refused.
	if _, err := endpoint.IssueApiToken(identity, &controlplanev1.IssueApiTokenRequest{AccountId: c.s.NewTenant().Account.ID, Scopes: []string{"agents:read"}}); code(err) != codes.NotFound {
		t.Fatalf("an account the user is not in = %v, want NotFound", err)
	}
	if _, err := endpoint.IssueApiToken(identity, &controlplanev1.IssueApiTokenRequest{AccountId: c.tn.Account.ID, Scopes: []string{"agents:destroy"}}); code(err) != codes.InvalidArgument {
		t.Fatalf("an unregistered scope = %v, want InvalidArgument", err)
	}
	claimed := apiidentity.WithPrincipal(context.Background(), apiidentity.Principal{UserID: c.tn.Developer.UserID, Account: c.tn.Account.ID, Role: "developer", Scope: "agents:read"})
	if _, err := endpoint.IssueApiToken(claimed, &controlplanev1.IssueApiTokenRequest{AccountId: c.tn.Account.ID, Scopes: []string{"agents:delete"}}); code(err) != codes.PermissionDenied {
		t.Fatalf("an API token asking for another = %v, want PermissionDenied", err)
	}
}
