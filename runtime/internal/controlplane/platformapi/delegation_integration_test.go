//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"testing"
	"time"

	"github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/auth"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/capabilities/agentauthoring"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/apiserver"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/delegation"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/stack"
	"github.com/robotelos/robotelos/runtime/internal/engine"
)

type delegated struct {
	*api
	signer *delegation.Signer
}

func newDelegatedAPI(t *testing.T) delegated {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := delegation.NewVerifier(pub)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := delegation.NewSigner(priv)
	if err != nil {
		t.Fatal(err)
	}
	return delegated{api: newAPIWith(t, verifier), signer: signer}
}

const (
	methodCreate = controlplanev1.Agents_CreateAgent_FullMethodName
	methodRead   = controlplanev1.Agents_GetAgentDraft_FullMethodName
	methodDelete = controlplanev1.Agents_DeleteAgent_FullMethodName
)

func (d delegated) provider(t *testing.T, claims delegation.Claims) *agentauthoring.Provider {
	t.Helper()
	p, err := agentauthoring.New(
		&directAPI{ctx: context.Background(), agents: d.agents},
		agentauthoring.WithCallOptions(func(call engine.Call) ([]grpc.CallOption, error) {
			bound := claims
			bound.Command = agentauthoring.CommandID(call.IdempotencyKey) // what the provider signs into the real delegation
			creds, err := delegation.NewCredentials(d.signer, bound, delegation.WithInsecureTransport())
			if err != nil {
				return nil, err
			}
			return []grpc.CallOption{grpc.PerRPCCredentials(creds)}, nil
		}))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (d delegated) claims() delegation.Claims {
	return delegation.Claims{Subject: d.tn.Developer.UserID, AccountID: d.tn.Account.ID, RunID: "run-1", OpKey: "create", Scopes: []string{"agents:create", "agents:draft:read"}}
}

func (d delegated) agentCount(name string) int64 {
	return d.s.Env.Count(`SELECT count(*) FROM agents WHERE account_id = $1 AND name = $2`, d.tn.Account.ID, name)
}

func TestTheEngineCreatesTheDraftAsTheSubjectWithoutHoldingItsToken(t *testing.T) {
	d := newDelegatedAPI(t)
	p := d.provider(t, d.claims())
	out, err := p.InvokeOutcome(context.Background(), callFor(d.tn.Account.ID, "delegated-1", d.spec(), "delegated-agent"))
	if err != nil || out.Status != engine.OutcomeApplied {
		t.Fatalf("InvokeOutcome = %+v, %v; want APPLIED", out, err)
	}
	if got := d.agentCount("delegated-agent"); got != 1 {
		t.Fatalf("agents = %d, want 1", got)
	}
	// The effect belongs to the subject: the database saw the developer, not a service role.
	creator := d.s.Env.Count(`SELECT count(*) FROM audit_events WHERE account_id = $1 AND action = 'agent.create' AND actor_user_id = $2`, d.tn.Account.ID, d.tn.Developer.UserID)
	if creator != 1 {
		t.Fatalf("audit events of agent.create by the subject = %d, want 1", creator)
	}
	var result struct{ AgentID string }
	_ = json.Unmarshal(out.Result, &result)
}

func TestARevokedSubjectCannotBeActedForOnTheNextAttempt(t *testing.T) {
	d := newDelegatedAPI(t)
	p := d.provider(t, d.claims())
	d.s.Env.Exec(`DELETE FROM role_permissions WHERE role = 'developer' AND permission = 'agents.create'`)
	defer d.s.Env.Exec(`INSERT INTO role_permissions (role, permission) VALUES ('developer', 'agents.create') ON CONFLICT DO NOTHING`)
	out, err := p.InvokeOutcome(context.Background(), callFor(d.tn.Account.ID, "revoked-1", d.spec(), "revoked-agent"))
	if err != nil || out.Status != engine.OutcomeNotApplied {
		t.Fatalf("a subject without agents.create = %+v, %v; want NOT_APPLIED", out, err)
	}
	if got := d.agentCount("revoked-agent"); got != 0 {
		t.Fatalf("agents = %d, want 0: the engine has no more authority than the subject", got)
	}
}

func TestAnAssertionOpensNothingBeyondItsAccountAndItsMethods(t *testing.T) {
	d := newDelegatedAPI(t)
	other := d.s.NewTenant()
	spec := d.spec()
	call := func(name string, claims delegation.Claims, account string) error {
		_, err := d.provider(t, claims).Invoke(context.Background(), callFor(account, "key-"+name, spec, name))
		return err
	}

	// An assertion for another account, used for a request in this one.
	foreign := d.claims()
	foreign.AccountID = other.Account.ID
	if err := call("cross-account", foreign, d.tn.Account.ID); err == nil || d.agentCount("cross-account") != 0 {
		t.Fatalf("an assertion of another account = %v, agents %d; want refused and none", err, d.agentCount("cross-account"))
	}
	// An assertion that does not name CreateAgent.
	readOnly := d.claims()
	readOnly.Scopes = []string{"agents:draft:read"}
	if err := call("read-only", readOnly, d.tn.Account.ID); err == nil || d.agentCount("read-only") != 0 {
		t.Fatalf("an assertion without CreateAgent = %v, agents %d; want refused and none", err, d.agentCount("read-only"))
	}
	// A subject who is not a member of the account the assertion names.
	stranger := d.claims()
	stranger.Subject = other.Developer.UserID
	if err := call("stranger", stranger, d.tn.Account.ID); err == nil || d.agentCount("stranger") != 0 {
		t.Fatalf("a subject outside the account = %v, agents %d; want refused and none", err, d.agentCount("stranger"))
	}
}

func TestADelegatedCallCannotDeleteAndABadCredentialIsNeverTreatedAsAnother(t *testing.T) {
	d := newDelegatedAPI(t)
	created, err := d.agents.CreateAgent(as(d.tn.Developer.UserID), &controlplanev1.CreateAgentRequest{AccountId: d.tn.Account.ID, Name: "keep-me", Spec: d.spec()})
	if err != nil {
		t.Fatal(err)
	}
	token, err := d.signer.Sign(d.claims())
	if err != nil {
		t.Fatal(err)
	}
	ctx := metadata.AppendToOutgoingContext(context.Background(), delegation.Header, token)
	if _, err := d.agents.DeleteAgent(ctx, &controlplanev1.DeleteAgentRequest{AccountId: d.tn.Account.ID, AgentId: created.GetAgent().GetId()}); code(err) != codes.PermissionDenied {
		t.Fatalf("DeleteAgent with an assertion that does not name it = %v, want PermissionDenied", err)
	}
	if d.agentCount("keep-me") != 1 {
		t.Fatal("the agent was deleted")
	}
	// An assertion next to a bearer token, and a garbage assertion: both are refused, neither falls back.
	both := metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer user:"+d.tn.Developer.UserID)
	if _, err := d.agents.GetAgentDraft(both, &controlplanev1.GetAgentDraftRequest{AccountId: d.tn.Account.ID, AgentId: created.GetAgent().GetId()}); code(err) != codes.Unauthenticated {
		t.Fatalf("assertion plus bearer = %v, want Unauthenticated", err)
	}
	junk := metadata.AppendToOutgoingContext(context.Background(), delegation.Header, "garbage")
	if _, err := d.agents.GetAgentDraft(junk, &controlplanev1.GetAgentDraftRequest{AccountId: d.tn.Account.ID, AgentId: created.GetAgent().GetId()}); code(err) != codes.Unauthenticated {
		t.Fatalf("a garbage assertion = %v, want Unauthenticated", err)
	}
	// An expired assertion.
	old, _ := delegation.NewSigner(mustKey(t), delegation.WithClock(func() time.Time { return time.Now().Add(-time.Hour) }))
	expired, _ := old.Sign(d.claims())
	stale := metadata.AppendToOutgoingContext(context.Background(), delegation.Header, expired)
	if _, err := d.agents.GetAgentDraft(stale, &controlplanev1.GetAgentDraftRequest{AccountId: d.tn.Account.ID, AgentId: created.GetAgent().GetId()}); code(err) != codes.Unauthenticated {
		t.Fatalf("an assertion of another key and time = %v, want Unauthenticated", err)
	}
}

func mustKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return priv
}

// The engine's own composition: the provider signs for the subject the engine puts on the call (the sender of the message
// that started the run, "par_" plus the control-plane user id), with no token of the user and no mapping table.
func TestTheEngineActsForTheParticipantOfTheRunThroughTheProvidersOwnDelegation(t *testing.T) {
	d := newDelegatedAPI(t)
	p, err := agentauthoring.New(&directAPI{ctx: context.Background(), agents: d.agents},
		agentauthoring.WithDelegation(d.signer, delegation.WithInsecureTransport()))
	if err != nil {
		t.Fatal(err)
	}
	spec := d.spec()
	callAs := func(subject, key, name string) (engine.ProviderOutcome, error) {
		c := callFor(d.tn.Account.ID, key, spec, name)
		c.Subject = subject
		return p.InvokeOutcome(context.Background(), c)
	}

	out, err := callAs("par_"+d.tn.Developer.UserID, "own-1", "engine-composed")
	if err != nil || out.Status != engine.OutcomeApplied || d.agentCount("engine-composed") != 1 {
		t.Fatalf("a member's run = %+v, %v, agents %d; want APPLIED and one agent", out, err, d.agentCount("engine-composed"))
	}
	if n := d.s.Env.Count(`SELECT count(*) FROM audit_events WHERE account_id = $1 AND action = 'agent.create' AND actor_user_id = $2`, d.tn.Account.ID, d.tn.Developer.UserID); n != 1 {
		t.Fatalf("the create is audited for the participant's user %d times, want 1", n)
	}
	// The same operation again after a restart: the same agent.
	again, err := callAs("par_"+d.tn.Developer.UserID, "own-1", "engine-composed")
	if err != nil || again.Status != engine.OutcomeApplied || again.EvidenceReference != out.EvidenceReference || d.agentCount("engine-composed") != 1 {
		t.Fatalf("replay = %+v, %v, agents %d", again, err, d.agentCount("engine-composed"))
	}

	other := d.s.NewTenant()
	for name, subject := range map[string]string{
		"no principal on the run":          "",
		"a subject that is not a user id":  "par_alice",
		"a participant of another account": "par_" + other.Developer.UserID,
	} {
		out, err := callAs(subject, "refused-"+name, "refused-"+name)
		if err != nil || out.Status != engine.OutcomeNotApplied || d.agentCount("refused-"+name) != 0 {
			t.Fatalf("%s: %+v, %v, agents %d; want NOT_APPLIED and none", name, out, err, d.agentCount("refused-"+name))
		}
	}
}

// The authority of a delegated call is the subject's membership now, read by the Control API in its own transaction. It is
// not a snapshot taken when the message was sent, so a membership that is removed or demoted stops the next attempt of a
// run that is already in flight (the test gate of ADR-MA-009).
func TestAMembershipThatIsRemovedOrDemotedStopsTheNextDelegatedAttempt(t *testing.T) {
	d := newDelegatedAPI(t)
	p, _ := agentauthoring.New(&directAPI{ctx: context.Background(), agents: d.agents},
		agentauthoring.WithDelegation(d.signer, delegation.WithInsecureTransport()))
	spec := d.spec()
	attempt := func(key, name string) (engine.ProviderOutcome, error) {
		c := callFor(d.tn.Account.ID, key, spec, name)
		c.Subject = "par_" + d.tn.Developer.UserID
		return p.InvokeOutcome(context.Background(), c)
	}

	if out, err := attempt("m-1", "before-change"); err != nil || out.Status != engine.OutcomeApplied {
		t.Fatalf("a member = %+v, %v; want APPLIED", out, err)
	}
	// Demoted to a role that may not create agents: the run is the same, the authority is not.
	d.s.Env.Exec(`UPDATE accounts_memberships SET account_role = 'reporter' WHERE user_id = $1 AND account_id = $2`, d.tn.Developer.UserID, d.tn.Account.ID)
	if out, err := attempt("m-2", "after-demotion"); err != nil || out.Status != engine.OutcomeNotApplied || d.agentCount("after-demotion") != 0 {
		t.Fatalf("a demoted member = %+v, %v, agents %d; want NOT_APPLIED and none", out, err, d.agentCount("after-demotion"))
	}
	// Restored, then removed from the account altogether.
	d.s.Env.Exec(`UPDATE accounts_memberships SET account_role = 'developer' WHERE user_id = $1 AND account_id = $2`, d.tn.Developer.UserID, d.tn.Account.ID)
	if out, err := attempt("m-3", "after-restore"); err != nil || out.Status != engine.OutcomeApplied {
		t.Fatalf("a restored member = %+v, %v; want APPLIED again", out, err)
	}
	d.s.Env.Exec(`DELETE FROM accounts_memberships WHERE user_id = $1 AND account_id = $2`, d.tn.Developer.UserID, d.tn.Account.ID)
	if out, err := attempt("m-4", "after-removal"); err != nil || out.Status != engine.OutcomeNotApplied || d.agentCount("after-removal") != 0 {
		t.Fatalf("a removed member = %+v, %v, agents %d; want NOT_APPLIED and none", out, err, d.agentCount("after-removal"))
	}
	// An operation that was already applied before the removal stays reconcilable only through what the user may still read.
	retry := callFor(d.tn.Account.ID, "m-1", spec, "before-change")
	retry.Subject, retry.Attempt = "par_"+d.tn.Developer.UserID, 2
	if out, err := p.InvokeOutcome(context.Background(), retry); err == nil || out.Status != engine.OutcomeUnknown {
		t.Fatalf("a replay by a removed member = %+v, %v; want UNKNOWN: the draft exists, the member may no longer read it, and nothing is disclosed", out, err)
	}
}

// The engine's production composition, end to end: the provider the engine role builds (agentauthoring.Connect), dialing a real
// TCP listener of the Control API, signing a delegation for the participant of the run, with nothing in process shared.
func TestTheEngineRolesOwnProviderCreatesTheDraftOverARealConnection(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	verifier, _ := delegation.NewVerifier(pub)
	a := newAPIWith(t, verifier)
	provider, closeConn, err := agentauthoring.Connect(a.addr, priv)
	if err != nil {
		t.Fatal(err)
	}
	defer closeConn()

	c := callFor(a.tn.Account.ID, "engine-role-1", a.spec(), "from-the-engine-role")
	c.Subject = "par_" + a.tn.Developer.UserID
	out, err := provider.InvokeOutcome(context.Background(), c)
	if err != nil || out.Status != engine.OutcomeApplied {
		t.Fatalf("InvokeOutcome = %+v, %v; want APPLIED", out, err)
	}
	if n := a.s.Env.Count(`SELECT count(*) FROM agents WHERE account_id = $1 AND name = 'from-the-engine-role'`, a.tn.Account.ID); n != 1 {
		t.Fatalf("agents = %d, want 1", n)
	}
	// The engine's key is not the Control API's: a Control API that trusts another key refuses it, and nothing is created.
	other, _, _ := ed25519.GenerateKey(rand.Reader)
	otherVerifier, _ := delegation.NewVerifier(other)
	b := newAPIWith(t, otherVerifier)
	wrong, closeWrong, _ := agentauthoring.Connect(b.addr, priv)
	defer closeWrong()
	bad := callFor(b.tn.Account.ID, "engine-role-2", b.spec(), "must-not-exist")
	bad.Subject = "par_" + b.tn.Developer.UserID
	if out, err := wrong.InvokeOutcome(context.Background(), bad); err == nil && out.Status == engine.OutcomeApplied {
		t.Fatalf("a Control API that does not trust the engine's key applied the call: %+v", out)
	}
	if n := b.s.Env.Count(`SELECT count(*) FROM agents WHERE account_id = $1 AND name = 'must-not-exist'`, b.tn.Account.ID); n != 0 {
		t.Fatalf("agents = %d, want 0", n)
	}
}

// A captured assertion is good for the one command it was signed for. Replayed with another payload or another command id it
// creates nothing; replayed with its own command it does no more than the idempotent command does.
func TestACapturedAssertionCanOnlyReplayItsOwnCommand(t *testing.T) {
	d := newDelegatedAPI(t)
	own := "5b1b6f0e-8d3a-4b61-9a47-2c1e6d8f3a01"
	claims := d.claims()
	claims.Command = own
	token, err := d.signer.Sign(claims)
	if err != nil {
		t.Fatal(err)
	}
	ctx := metadata.AppendToOutgoingContext(context.Background(), delegation.Header, token)
	create := func(name, command string) error {
		_, err := d.agents.CreateAgent(ctx, &controlplanev1.CreateAgentRequest{AccountId: d.tn.Account.ID, Name: name, Spec: d.spec(), CommandId: command})
		return err
	}
	if err := create("stolen-payload", "5b1b6f0e-8d3a-4b61-9a47-2c1e6d8f3a02"); code(err) != codes.PermissionDenied || d.agentCount("stolen-payload") != 0 {
		t.Fatalf("another command id = %v, agents %d; want PermissionDenied and none", err, d.agentCount("stolen-payload"))
	}
	if err := create("stolen-payload", ""); code(err) != codes.PermissionDenied || d.agentCount("stolen-payload") != 0 {
		t.Fatalf("no command id = %v, agents %d; want PermissionDenied and none", err, d.agentCount("stolen-payload"))
	}
	if err := create("signed-for", own); err != nil || d.agentCount("signed-for") != 1 {
		t.Fatalf("the signed command = %v, agents %d; want one agent", err, d.agentCount("signed-for"))
	}
	// Replaying the same assertion with the same command and another payload is the Control API's conflict, not a second agent.
	if err := create("signed-for-again", own); code(err) != codes.Aborted || d.agentCount("signed-for-again") != 0 {
		t.Fatalf("the same command with another payload = %v, agents %d; want Aborted (a conflict) and none", err, d.agentCount("signed-for-again"))
	}
}

// Several engines, each with a key registered for its own accounts, against the real server. An engine acts for a person in an
// account it is registered for; the same engine, with the same valid key, is refused in any other account, and nothing is created.
func TestAnEnginesKeyActsOnlyInTheAccountsItIsRegisteredFor(t *testing.T) {
	pubEU, privEU, _ := ed25519.GenerateKey(rand.Reader)
	a := newAPIWith(t, nil, func(tn stack.Tenant, next auth.AuthFunc) (auth.AuthFunc, []grpc.ServerOption) {
		ring, err := delegation.NewKeyRing([]delegation.Key{{ID: "engine-eu", Public: pubEU, Accounts: []string{tn.Account.ID}}})
		if err != nil {
			t.Fatal(err)
		}
		return apiserver.Delegated(next, ring)
	})
	provider, closeConn, err := agentauthoring.Connect(a.addr, privEU, delegation.WithKeyID("engine-eu"))
	if err != nil {
		t.Fatal(err)
	}
	defer closeConn()
	registered := callFor(a.tn.Account.ID, "ring-1", a.spec(), "in-its-account")
	registered.Subject = "par_" + a.tn.Developer.UserID
	if out, err := provider.InvokeOutcome(context.Background(), registered); err != nil || out.Status != engine.OutcomeApplied {
		t.Fatalf("in the registered account = %+v, %v; want APPLIED", out, err)
	}
	// The same key and id, for another tenant's account: valid signature, not registered for that account.
	stranger := a.s.NewTenant()
	foreign := callFor(stranger.Account.ID, "ring-2", a.spec(), "in-another-account")
	foreign.Subject = "par_" + stranger.Developer.UserID
	out, err := provider.InvokeOutcome(context.Background(), foreign)
	if err != nil || out.Status != engine.OutcomeNotApplied {
		t.Fatalf("in another account = %+v, %v; want NOT_APPLIED", out, err)
	}
	if n := a.s.Env.Count(`SELECT count(*) FROM agents WHERE account_id = $1`, stranger.Account.ID); n != 0 {
		t.Fatalf("agents in the other account = %d, want 0", n)
	}
	// Without the key id the engine is not found in a ring at all.
	noID, closeNoID, _ := agentauthoring.Connect(a.addr, privEU)
	defer closeNoID()
	again := callFor(a.tn.Account.ID, "ring-3", a.spec(), "no-key-id")
	again.Subject = "par_" + a.tn.Developer.UserID
	if out, err := noID.InvokeOutcome(context.Background(), again); err == nil && out.Status == engine.OutcomeApplied {
		t.Fatalf("an engine that names no key id was accepted by a ring: %+v", out)
	}
}
