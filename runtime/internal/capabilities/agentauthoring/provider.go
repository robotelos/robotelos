// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package agentauthoring is the provider of the agent.create_draft capability. It creates an agent draft only through
// the public Control API, with a command id derived from the engine's stable idempotency key so that a retry after a
// lost response is a replay and never a second agent, and it reports the draft as created only after an independent
// read of it matches the request. It owns no state and no storage.
package agentauthoring

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/delegation"
	"github.com/robotelos/robotelos/runtime/internal/engine"
	"github.com/robotelos/robotelos/runtime/internal/platform/netaddr"
)

// Capability is the id of the capability this provider runs.
const Capability = "agent.create_draft"

// commandNamespace turns an idempotency key into a command id. It is fixed: changing it would break the replay of
// every operation already in flight.
var commandNamespace = uuid.MustParse("5f0b7c2e-8d3a-4b61-9a47-2c1e6d8f3a90")

const maxNameLength = 64

// API is the part of the Control API's Agents service this provider uses. The generated gRPC client satisfies it, and
// the caller decides how that client authenticates.
type API interface {
	CreateAgent(ctx context.Context, in *controlplanev1.CreateAgentRequest, opts ...grpc.CallOption) (*controlplanev1.CreateAgentResponse, error)
	GetAgentDraft(ctx context.Context, in *controlplanev1.GetAgentDraftRequest, opts ...grpc.CallOption) (*controlplanev1.AgentDraft, error)
}

// Provider runs the agent.create_draft capability.
type Provider struct {
	api  API
	opts func(engine.Call) ([]grpc.CallOption, error)
}

// Option configures a Provider.
type Option func(*Provider)

// WithCallOptions gives every call to the Control API its own call options, for example the per-attempt credentials that
// let the engine act for the subject of the run (ADR-MA-009). An error stops the attempt before it reaches the API.
func WithCallOptions(f func(engine.Call) ([]grpc.CallOption, error)) Option {
	return func(p *Provider) { p.opts = f }
}

var (
	_ engine.Provider        = (*Provider)(nil)
	_ engine.OutcomeProvider = (*Provider)(nil)
)

// New creates the provider over a Control API client.
func New(api API, options ...Option) (*Provider, error) {
	if api == nil {
		return nil, errors.New("agent authoring provider: a Control API client is required")
	}
	p := &Provider{api: api}
	for _, o := range options {
		o(p)
	}
	return p, nil
}

type request struct {
	Name           string `json:"name"`
	Description    string `json:"description"`
	ModelVersionID string `json:"model_version_id"`
}

type result struct {
	Status         string `json:"status"`
	AgentID        string `json:"agent_id"`
	ModelVersionID string `json:"model_version_id"`
}

// Invoke creates the draft and returns the result once the draft has been read back and matches.
func (p *Provider) Invoke(ctx context.Context, call engine.Call) (json.RawMessage, error) {
	req, err := parse(call)
	if err != nil {
		return nil, err
	}
	opts, err := p.callOptions(call)
	if err != nil {
		return nil, fmt.Errorf("agent authoring provider: credentials: %w", err)
	}
	created, err := p.api.CreateAgent(ctx, &controlplanev1.CreateAgentRequest{
		AccountId: call.AccountID, Name: req.Name, Description: req.Description,
		Spec:      &controlplanev1.AgentSpec{ModelVersionId: req.ModelVersionID},
		CommandId: commandID(call.IdempotencyKey),
	}, opts...)
	if err != nil {
		switch status.Code(err) {
		case codes.InvalidArgument, codes.PermissionDenied, codes.Aborted, codes.NotFound, codes.Unauthenticated:
			// The API refused the command before it took effect (or it conflicts with one that did, which
			// is not this command's effect).
			return nil, fmt.Errorf("agent authoring provider: %w: %w", engine.ErrRefused, err)
		}
		return nil, fmt.Errorf("agent authoring provider: create agent: %w", err)
	}
	agentID := created.GetReceipt().GetAgentId()
	if agentID == "" || !strings.EqualFold(created.GetReceipt().GetCommandId(), commandID(call.IdempotencyKey)) {
		return nil, errors.New("agent authoring provider: the response carries no receipt for this command")
	}
	if created.GetAgent().GetId() != agentID {
		// A receipt whose agent is gone proves the create happened, not that there is a draft to report.
		return nil, errors.New("agent authoring provider: the receipt names an agent the API no longer returns")
	}
	if created.GetAgent().GetName() != req.Name {
		return nil, errors.New("agent authoring provider: the created agent does not have the requested name")
	}
	read, err := p.api.GetAgentDraft(ctx, &controlplanev1.GetAgentDraftRequest{AccountId: call.AccountID, AgentId: agentID}, opts...)
	if err != nil {
		return nil, fmt.Errorf("agent authoring provider: read back the draft: %w", err)
	}
	if read.GetAgentId() != agentID || read.GetSpec().GetModelVersionId() != req.ModelVersionID {
		return nil, errors.New("agent authoring provider: the independent read does not match the request")
	}
	out, err := json.Marshal(result{Status: "created", AgentID: agentID, ModelVersionID: req.ModelVersionID})
	if err != nil {
		return nil, fmt.Errorf("agent authoring provider: encode result: %w", err)
	}
	return out, nil
}

// InvokeOutcome qualifies the result: a refusal of the first attempt is NOT_APPLIED, a verified draft is APPLIED, and anything else is
// UNKNOWN, because a failed response does not prove the command did not commit.
func (p *Provider) InvokeOutcome(ctx context.Context, call engine.Call) (engine.ProviderOutcome, error) {
	out, err := p.Invoke(ctx, call)
	switch {
	case err == nil:
		var r result
		if json.Unmarshal(out, &r) != nil || r.AgentID == "" {
			return engine.ProviderOutcome{Status: engine.OutcomeUnknown, Reason: "the result has no agent id"}, errors.New("agent authoring provider: the result has no agent id")
		}
		return engine.ProviderOutcome{Status: engine.OutcomeApplied, Result: out, EvidenceReference: r.AgentID}, nil
	case errors.Is(err, engine.ErrRefused) && call.Attempt <= 1:
		// Only the first attempt: nothing earlier could have committed.
		return engine.ProviderOutcome{Status: engine.OutcomeNotApplied, Reason: "the Control API refused the command before it took effect"}, nil
	case errors.Is(err, engine.ErrRefused):
		// A retry: an earlier attempt may have committed, and this refusal says nothing about it.
		return engine.ProviderOutcome{Status: engine.OutcomeUnknown, Reason: "refused on a retry; an earlier attempt may have committed: " + err.Error()}, err
	default:
		return engine.ProviderOutcome{Status: engine.OutcomeUnknown, Reason: err.Error()}, err
	}
}

// Lookup has no evidence to give. The Control API has no read by command id, and the create itself is its own safe
// replay (the capability is retry-safe), so the engine resolves an UNKNOWN by invoking again with the same key. A
// missing answer here is never proof that nothing happened.
func (p *Provider) Lookup(_ context.Context, call engine.Call) (json.RawMessage, bool, error) {
	if _, err := parse(call); err != nil {
		return nil, false, err
	}
	return nil, false, nil
}

// LookupOutcome reports no outcome, for the same reason as Lookup.
func (p *Provider) LookupOutcome(ctx context.Context, call engine.Call) (engine.ProviderOutcome, bool, error) {
	_, found, err := p.Lookup(ctx, call)
	return engine.ProviderOutcome{}, found, err
}

// CommandID is the command id of an operation: the same operation always has the same id, so a retry after a lost response is a
// replay of one command. The engine signs it into the delegation, and the Control API refuses a create that carries another.
func CommandID(idempotencyKey string) string { return commandID(idempotencyKey) }

func commandID(idempotencyKey string) string {
	return uuid.NewSHA1(commandNamespace, []byte(idempotencyKey)).String()
}

func parse(call engine.Call) (request, error) {
	var req request
	if call.Capability != Capability || call.IdempotencyKey == "" || call.AccountID == "" {
		return req, fmt.Errorf("agent authoring provider: call needs %s, an account and a stable key", Capability)
	}
	decoder := json.NewDecoder(bytes.NewReader(call.Input))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		return req, fmt.Errorf("agent authoring provider: invalid input: %w", err)
	}
	if n := len(strings.TrimSpace(req.Name)); n == 0 || n > maxNameLength {
		return req, errors.New("agent authoring provider: name must be 1 to 64 characters")
	}
	if strings.TrimSpace(req.ModelVersionID) == "" {
		return req, errors.New("agent authoring provider: model_version_id is required")
	}
	return req, nil
}

func (p *Provider) callOptions(call engine.Call) ([]grpc.CallOption, error) {
	if p.opts == nil {
		return nil, nil
	}
	return p.opts(call)
}

// ErrNoSubject means the run has no control-plane user to act for. It is a refusal before any effect.
var ErrNoSubject = errors.New("the run has no control-plane user to act for")

// UserIDOf returns the control-plane user id of a run's subject. A conversation token issued by the control plane names
// its participant "par_" plus the user id, so the id travels in the token and no mapping is needed; a subject that is
// not of that form (another issuer, another kind of caller) names no user and is refused, never guessed at.
func UserIDOf(subject string) (string, error) {
	id, ok := strings.CutPrefix(subject, "par_")
	if !ok {
		return "", fmt.Errorf("%w: %q is not a control-plane participant", ErrNoSubject, subject)
	}
	parsed, err := uuid.Parse(id)
	if err != nil {
		return "", fmt.Errorf("%w: %q is not a control-plane user id", ErrNoSubject, id)
	}
	return parsed.String(), nil
}

// WithDelegation makes every call to the Control API act for the subject of the run (ADR-MA-009): each attempt signs an
// assertion naming the user, the account, the run, the operation, and only the two scopes this capability uses (agents:create and agents:draft:read). A run
// without a control-plane user is refused before any call.
func WithDelegation(signer *delegation.Signer, options ...delegation.CredentialsOption) Option {
	return WithCallOptions(func(call engine.Call) ([]grpc.CallOption, error) {
		user, err := UserIDOf(call.Subject)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", engine.ErrRefused, err)
		}
		creds, err := delegation.NewCredentials(signer, delegation.Claims{
			Subject: user, AccountID: call.AccountID, RunID: call.RunID, OpKey: call.OpKey, Command: commandID(call.IdempotencyKey),
			Scopes: []string{"agents:create", "agents:draft:read"},
		}, options...)
		if err != nil {
			return nil, err
		}
		return []grpc.CallOption{grpc.PerRPCCredentials(creds)}, nil
	})
}

// Connect builds the provider the engine role uses: it dials the Control API at addr and signs a delegation with key for
// the person of every run. A plain connection is accepted only on a loopback address; anything else uses TLS. Nothing is
// sent until the first call, so an engine starts while the control plane is down and only this capability waits. The
// returned function closes the connection. signerOptions name the key (delegation.WithKeyID) when the Control API registers
// several engines.
func Connect(addr string, key ed25519.PrivateKey, signerOptions ...delegation.Option) (*Provider, func(), error) {
	loopback, err := netaddr.IsLoopback(addr)
	if err != nil {
		return nil, nil, fmt.Errorf("agent authoring provider: Control API address: %w", err)
	}
	var transport grpc.DialOption
	var delegationOptions []delegation.CredentialsOption
	if loopback {
		transport = grpc.WithTransportCredentials(insecure.NewCredentials())
		delegationOptions = append(delegationOptions, delegation.WithInsecureTransport())
	} else {
		transport = grpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{MinVersion: tls.VersionTLS12}))
	}
	signer, err := delegation.NewSigner(key, signerOptions...)
	if err != nil {
		return nil, nil, fmt.Errorf("agent authoring provider: %w", err)
	}
	conn, err := grpc.NewClient(addr, transport)
	if err != nil {
		return nil, nil, fmt.Errorf("agent authoring provider: Control API client: %w", err)
	}
	provider, err := New(controlplanev1.NewAgentsClient(conn), WithDelegation(signer, delegationOptions...))
	if err != nil {
		_ = conn.Close()
		return nil, nil, err
	}
	return provider, func() { _ = conn.Close() }, nil
}
