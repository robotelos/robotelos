// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package agentauthoring_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/capabilities/agentauthoring"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/delegation"
	"github.com/robotelos/robotelos/runtime/internal/engine"
)

// fakeAPI behaves like the Control API's CreateAgent: one agent per scoped command id, a replay of the same command
// returns the same agent, and a changed payload is a conflict. It can lose the response after the commit.
type fakeAPI struct {
	mu          sync.Mutex
	agents      map[string]*controlplanev1.CreateAgentResponse // by command id
	digests     map[string]string
	creates     int
	reads       int
	loseNext    bool // commit, then fail the response
	readSpec    *controlplanev1.AgentSpec
	deleted     bool
	createError error
}

func newFake() *fakeAPI {
	return &fakeAPI{agents: map[string]*controlplanev1.CreateAgentResponse{}, digests: map[string]string{}}
}

func (f *fakeAPI) CreateAgent(_ context.Context, in *controlplanev1.CreateAgentRequest, _ ...grpc.CallOption) (*controlplanev1.CreateAgentResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.creates++
	if f.createError != nil {
		return nil, f.createError
	}
	digest := in.GetName() + "|" + in.GetDescription() + "|" + in.GetSpec().GetModelVersionId()
	if prior, ok := f.agents[in.GetCommandId()]; ok {
		if f.digests[in.GetCommandId()] != digest {
			return nil, status.Error(codes.Aborted, "command_id was already used with a different CreateAgent payload")
		}
		out := prior
		if f.deleted {
			out = &controlplanev1.CreateAgentResponse{Receipt: prior.GetReceipt()}
		}
		return out, nil
	}
	id := uuid.NewString()
	resp := &controlplanev1.CreateAgentResponse{
		Agent:   &controlplanev1.Agent{Id: id, Name: in.GetName()},
		Draft:   &controlplanev1.AgentDraft{AgentId: id, Spec: in.GetSpec()},
		Receipt: &controlplanev1.CreateAgentReceipt{CommandId: in.GetCommandId(), AgentId: id},
	}
	f.agents[in.GetCommandId()] = resp
	f.digests[in.GetCommandId()] = digest
	if f.loseNext {
		f.loseNext = false
		return nil, status.Error(codes.Unavailable, "connection reset after commit")
	}
	return resp, nil
}

func (f *fakeAPI) GetAgentDraft(_ context.Context, in *controlplanev1.GetAgentDraftRequest, _ ...grpc.CallOption) (*controlplanev1.AgentDraft, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	for _, resp := range f.agents {
		if resp.GetAgent().GetId() == in.GetAgentId() {
			spec := resp.GetDraft().GetSpec()
			if f.readSpec != nil {
				spec = f.readSpec
			}
			return &controlplanev1.AgentDraft{AgentId: in.GetAgentId(), Spec: spec}, nil
		}
	}
	return nil, status.Error(codes.NotFound, "agent does not exist")
}

const input = `{"name":"billing-support","description":"Answers billing questions","model_version_id":"mv-1"}`

func call(key string, in string) engine.Call {
	return engine.Call{RunID: "run-1", AccountID: "acct-1", OpKey: "op-1", Capability: "agent.create_draft", Input: json.RawMessage(in), IdempotencyKey: key, Attempt: 1}
}

func provider(t *testing.T, api agentauthoring.API) *agentauthoring.Provider {
	t.Helper()
	p, err := agentauthoring.New(api)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestTheDraftIsCreatedThroughTheControlAPIAndReadBackBeforeItIsReported(t *testing.T) {
	api := newFake()
	out, err := provider(t, api).InvokeOutcome(context.Background(), call("key-1", input))
	if err != nil || out.Status != engine.OutcomeApplied {
		t.Fatalf("InvokeOutcome = %+v, %v; want APPLIED", out, err)
	}
	var result struct {
		Status         string `json:"status"`
		AgentID        string `json:"agent_id"`
		ModelVersionID string `json:"model_version_id"`
	}
	if err := json.Unmarshal(out.Result, &result); err != nil || result.Status != "created" || result.AgentID == "" || result.ModelVersionID != "mv-1" {
		t.Fatalf("result = %s (%v)", out.Result, err)
	}
	if out.EvidenceReference != result.AgentID {
		t.Fatalf("evidence = %q, want the agent id %q", out.EvidenceReference, result.AgentID)
	}
	if api.creates != 1 || api.reads != 1 {
		t.Fatalf("creates/reads = %d/%d, want one create and one independent read", api.creates, api.reads)
	}
}

func TestTheCommandIdIsStablePerOperationAndDiffersBetweenOperations(t *testing.T) {
	api := newFake()
	p := provider(t, api)
	for range 2 {
		if _, err := p.Invoke(context.Background(), call("key-1", input)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.Invoke(context.Background(), call("key-2", `{"name":"other-agent","description":"x","model_version_id":"mv-1"}`)); err != nil {
		t.Fatal(err)
	}
	if len(api.agents) != 2 {
		t.Fatalf("agents created = %d, want 2: one per operation, none for the repeat", len(api.agents))
	}
	for id := range api.agents {
		if _, err := uuid.Parse(id); err != nil {
			t.Fatalf("command id %q is not a UUID", id)
		}
	}
}

func TestALostResponseIsUnknownAndTheRetryCreatesNoSecondAgent(t *testing.T) {
	api := newFake()
	api.loseNext = true
	p := provider(t, api)
	out, err := p.InvokeOutcome(context.Background(), call("key-1", input))
	if err == nil || out.Status != engine.OutcomeUnknown {
		t.Fatalf("lost response = %+v, %v; want UNKNOWN with the error", out, err)
	}
	out, err = p.InvokeOutcome(context.Background(), call("key-1", input))
	if err != nil || out.Status != engine.OutcomeApplied {
		t.Fatalf("retry = %+v, %v; want APPLIED", out, err)
	}
	if len(api.agents) != 1 {
		t.Fatalf("agents = %d, want exactly one", len(api.agents))
	}
}

func TestARefusalBeforeAnyEffectIsNotApplied(t *testing.T) {
	for _, code := range []codes.Code{codes.InvalidArgument, codes.PermissionDenied, codes.Aborted, codes.NotFound} {
		api := newFake()
		api.createError = status.Error(code, "refused")
		out, err := provider(t, api).InvokeOutcome(context.Background(), call("key-1", input))
		if err != nil || out.Status != engine.OutcomeNotApplied {
			t.Fatalf("%v: InvokeOutcome = %+v, %v; want NOT_APPLIED", code, out, err)
		}
	}
}

func TestATransportFailureIsUnknownNeverNotApplied(t *testing.T) {
	for _, code := range []codes.Code{codes.Unavailable, codes.DeadlineExceeded, codes.Internal} {
		api := newFake()
		api.createError = status.Error(code, "boom")
		out, err := provider(t, api).InvokeOutcome(context.Background(), call("key-1", input))
		if err == nil || out.Status != engine.OutcomeUnknown {
			t.Fatalf("%v: InvokeOutcome = %+v, %v; want UNKNOWN", code, out, err)
		}
	}
}

func TestADraftThatDoesNotMatchTheRequestIsNotReportedAsCreated(t *testing.T) {
	api := newFake()
	api.readSpec = &controlplanev1.AgentSpec{ModelVersionId: "mv-other"}
	out, err := provider(t, api).InvokeOutcome(context.Background(), call("key-1", input))
	if err == nil || out.Status != engine.OutcomeUnknown {
		t.Fatalf("mismatching read-back = %+v, %v; want UNKNOWN", out, err)
	}
}

func TestAReplayForADeletedAgentClaimsNothing(t *testing.T) {
	api := newFake()
	p := provider(t, api)
	if _, err := p.Invoke(context.Background(), call("key-1", input)); err != nil {
		t.Fatal(err)
	}
	api.deleted = true
	out, err := p.InvokeOutcome(context.Background(), call("key-1", input))
	if err == nil || out.Status != engine.OutcomeUnknown {
		t.Fatalf("replay after deletion = %+v, %v; want UNKNOWN: the receipt proves the create, not a draft to read", out, err)
	}
}

func TestACallThatIsNotValidNeverReachesTheAPI(t *testing.T) {
	for name, c := range map[string]engine.Call{
		"another capability": {Capability: "restaurant.reserve", Input: json.RawMessage(input), IdempotencyKey: "k", AccountID: "a"},
		"no key":             call("", input),
		"no account":         {Capability: "agent.create_draft", Input: json.RawMessage(input), IdempotencyKey: "k"},
		"not json":           call("k", `{`),
		"no model":           call("k", `{"name":"billing-support","description":"d"}`),
		"unknown field":      call("k", `{"name":"billing-support","description":"d","model_version_id":"mv-1","x":1}`),
		"empty name":         call("k", `{"name":"","description":"d","model_version_id":"mv-1"}`),
	} {
		api := newFake()
		if _, err := provider(t, api).Invoke(context.Background(), c); err == nil {
			t.Fatalf("%s: Invoke succeeded", name)
		}
		if api.creates != 0 || api.reads != 0 {
			t.Fatalf("%s: the API was called", name)
		}
	}
}

func TestLookupHasNoEvidenceBecauseTheCommandIsItsOwnReplay(t *testing.T) {
	api := newFake()
	p := provider(t, api)
	_, found, err := p.Lookup(context.Background(), call("key-1", input))
	if err != nil || found || api.creates != 0 {
		t.Fatalf("Lookup = found %v, %v, creates %d; want no evidence and no write", found, err, api.creates)
	}
	if _, ok, err := p.LookupOutcome(context.Background(), call("key-1", input)); err != nil || ok {
		t.Fatalf("LookupOutcome = %v, %v; want not found", ok, err)
	}
}

func TestANilAPIIsRefusedAtConstruction(t *testing.T) {
	if _, err := agentauthoring.New(nil); err == nil || errors.Is(err, engine.ErrRefused) {
		t.Fatalf("New(nil) = %v, want a construction error", err)
	}
}

type optionRecorder struct {
	*fakeAPI
	seen [][]grpc.CallOption
}

func (o *optionRecorder) CreateAgent(ctx context.Context, in *controlplanev1.CreateAgentRequest, opts ...grpc.CallOption) (*controlplanev1.CreateAgentResponse, error) {
	o.seen = append(o.seen, opts)
	return o.fakeAPI.CreateAgent(ctx, in, opts...)
}

func (o *optionRecorder) GetAgentDraft(ctx context.Context, in *controlplanev1.GetAgentDraftRequest, opts ...grpc.CallOption) (*controlplanev1.AgentDraft, error) {
	o.seen = append(o.seen, opts)
	return o.fakeAPI.GetAgentDraft(ctx, in, opts...)
}

func TestEveryCallToTheAPICarriesTheCredentialsOfItsAttempt(t *testing.T) {
	api := &optionRecorder{fakeAPI: newFake()}
	var attempts []string
	p, err := agentauthoring.New(api, agentauthoring.WithCallOptions(func(c engine.Call) ([]grpc.CallOption, error) {
		attempts = append(attempts, c.IdempotencyKey)
		return []grpc.CallOption{grpc.WaitForReady(true)}, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Invoke(context.Background(), call("key-1", input)); err != nil {
		t.Fatal(err)
	}
	if len(attempts) != 1 || attempts[0] != "key-1" || len(api.seen) != 2 || len(api.seen[0]) != 1 || len(api.seen[1]) != 1 {
		t.Fatalf("attempts %v, options per API call %v: the create and the read both need the credentials", attempts, api.seen)
	}
}

func TestWithoutCredentialsTheAttemptNeverReachesTheAPI(t *testing.T) {
	api := newFake()
	p, _ := agentauthoring.New(api, agentauthoring.WithCallOptions(func(engine.Call) ([]grpc.CallOption, error) {
		return nil, errors.New("no signing key")
	}))
	out, err := p.InvokeOutcome(context.Background(), call("key-1", input))
	if err == nil || out.Status != engine.OutcomeUnknown || api.creates != 0 {
		t.Fatalf("InvokeOutcome = %+v, %v, creates %d; want an error and no API call", out, err, api.creates)
	}
}

func TestTheControlPlaneUserIsTheParticipantWithoutItsPrefix(t *testing.T) {
	id := uuid.NewString()
	for name, tc := range map[string]struct {
		subject string
		want    string
		ok      bool
	}{
		"a participant of a control-plane token": {"par_" + id, id, true},
		"upper case is normalised":               {"par_" + strings.ToUpper(id), id, true},
		"no prefix":                              {id, "", false},
		"not a UUID":                             {"par_alice", "", false},
		"another party prefix":                   {"party_" + id, "", false},
		"empty":                                  {"", "", false},
	} {
		got, err := agentauthoring.UserIDOf(tc.subject)
		if (err == nil) != tc.ok || got != tc.want {
			t.Errorf("%s: UserIDOf(%q) = %q, %v; want %q ok=%v", name, tc.subject, got, err, tc.want, tc.ok)
		}
		if err != nil && !errors.Is(err, agentauthoring.ErrNoSubject) {
			t.Errorf("%s: err = %v, want ErrNoSubject", name, err)
		}
	}
}

func TestDelegationSignsOneAssertionForTheSubjectOfTheAttemptAndNothingElse(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	signer, _ := delegation.NewSigner(priv)
	verifier, _ := delegation.NewVerifier(pub)
	user := uuid.NewString()
	api := &optionRecorder{fakeAPI: newFake()}
	p, err := agentauthoring.New(api, agentauthoring.WithDelegation(signer, delegation.WithInsecureTransport()))
	if err != nil {
		t.Fatal(err)
	}
	c := call("key-1", input)
	c.Subject = "par_" + user
	if _, err := p.Invoke(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	if len(api.seen) != 2 || len(api.seen[0]) != 1 {
		t.Fatalf("options per call %v, want credentials on the create and the read", api.seen)
	}
	creds := delegationCredentials(t, api.seen[0][0])
	md, err := creds.GetRequestMetadata(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got, err := verifier.Verify(md[delegation.Header], controlplanev1.Agents_CreateAgent_FullMethodName)
	if err != nil || got.Subject != user || got.AccountID != "acct-1" || got.RunID != "run-1" || got.OpKey != "op-1" {
		t.Fatalf("assertion = %+v, %v; want the control-plane user, account, run and operation of the call", got, err)
	}
	if _, err := verifier.Verify(md[delegation.Header], controlplanev1.Agents_DeleteAgent_FullMethodName); !errors.Is(err, delegation.ErrMethodNotAllowed) {
		t.Fatalf("the assertion opens another method: %v", err)
	}
}

func TestACallWithoutAControlPlaneUserIsNotAppliedBeforeAnyEffect(t *testing.T) {
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	signer, _ := delegation.NewSigner(priv)
	api := newFake()
	p, _ := agentauthoring.New(api, agentauthoring.WithDelegation(signer, delegation.WithInsecureTransport()))
	for _, subject := range []string{"", "par_not-a-uuid"} {
		c := call("key-1", input)
		c.Subject = subject
		out, err := p.InvokeOutcome(context.Background(), c)
		if err != nil || out.Status != engine.OutcomeNotApplied || api.creates != 0 {
			t.Fatalf("subject %q: %+v, %v, creates %d; want NOT_APPLIED and no API call", subject, out, err, api.creates)
		}
	}
}

func delegationCredentials(t *testing.T, opt grpc.CallOption) credentials.PerRPCCredentials {
	t.Helper()
	c, ok := opt.(grpc.PerRPCCredsCallOption)
	if !ok {
		t.Fatalf("call option %T is not per-RPC credentials", opt)
	}
	return c.Creds
}

// A refusal proves that nothing was done only for the first attempt. After an earlier attempt that may have committed
// (its acknowledgement was lost, or the run restarted), the same refusal proves nothing about that attempt: the draft may
// exist, and the subject may just no longer be allowed to read it. The honest outcome is UNKNOWN.
func TestARefusalOfARetryIsUnknownBecauseTheEarlierAttemptMayHaveCommitted(t *testing.T) {
	for _, code := range []codes.Code{codes.InvalidArgument, codes.PermissionDenied, codes.Aborted, codes.NotFound} {
		api := newFake()
		api.createError = status.Error(code, "refused")
		p := provider(t, api)

		first := call("key-1", input)
		first.Attempt = 1
		if out, err := p.InvokeOutcome(context.Background(), first); err != nil || out.Status != engine.OutcomeNotApplied {
			t.Fatalf("%v, first attempt: %+v, %v; want NOT_APPLIED", code, out, err)
		}
		retry := call("key-1", input)
		retry.Attempt = 2
		out, err := p.InvokeOutcome(context.Background(), retry)
		if out.Status != engine.OutcomeUnknown || err == nil {
			t.Fatalf("%v, second attempt: %+v, %v; want UNKNOWN with the reason", code, out, err)
		}
	}
}
