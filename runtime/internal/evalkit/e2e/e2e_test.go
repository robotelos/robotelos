// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/protocol/client/dial"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport/websocket"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

type draftAPI struct {
	controlplanev1.UnimplementedAgentsServer
	listRequests  []*controlplanev1.ListAgentsRequest
	draftRequests []*controlplanev1.GetAgentDraftRequest
}

func (s *draftAPI) ListAgents(_ context.Context, req *controlplanev1.ListAgentsRequest) (*controlplanev1.ListAgentsResponse, error) {
	s.listRequests = append(s.listRequests, req)
	switch req.GetPageToken() {
	case "":
		return &controlplanev1.ListAgentsResponse{Agents: []*controlplanev1.Agent{{Id: "agent-1", Name: "Billing helper"}}, NextPageToken: "next"}, nil
	case "next":
		return &controlplanev1.ListAgentsResponse{Agents: []*controlplanev1.Agent{{Id: "agent-2", Name: "Support helper"}}}, nil
	default:
		return nil, errors.New("unexpected page token")
	}
}

func (s *draftAPI) GetAgentDraft(_ context.Context, req *controlplanev1.GetAgentDraftRequest) (*controlplanev1.AgentDraft, error) {
	s.draftRequests = append(s.draftRequests, req)
	return &controlplanev1.AgentDraft{AgentId: req.GetAgentId(), Spec: &controlplanev1.AgentSpec{ModelVersionId: "model-version-" + req.GetAgentId()}}, nil
}

func draftGateway(t *testing.T, api controlplanev1.AgentsServer) *httptest.Server {
	t.Helper()
	mux := runtime.NewServeMux()
	if err := controlplanev1.RegisterAgentsHandlerServer(context.Background(), mux, api); err != nil {
		t.Fatal(err)
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer trusted-test-token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	}))
}

func TestHTTPAgentDraftReaderUsesGeneratedPublicGatewayAndPages(t *testing.T) {
	api := &draftAPI{}
	ts := draftGateway(t, api)
	defer ts.Close()
	reader, err := e2e.NewHTTPAgentDraftReader(ts.URL, "account-1", "trusted-test-token", ts.Client())
	if err != nil {
		t.Fatal(err)
	}

	drafts, err := reader.ListAgentDrafts(context.Background(), "account-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(drafts) != 2 {
		t.Fatalf("got %d drafts, want both pages: %+v", len(drafts), drafts)
	}
	if drafts[0] != (e2e.AgentDraft{AccountID: "account-1", ID: "agent-1", Name: "Billing helper", Status: "draft", ModelVersionID: "model-version-agent-1"}) {
		t.Fatalf("first draft = %+v", drafts[0])
	}
	if drafts[1].ModelVersionID != "model-version-agent-2" || drafts[1].ModelID != "" {
		t.Fatalf("second draft did not preserve the exact version pin without inventing a model id: %+v", drafts[1])
	}
	if len(api.listRequests) != 2 || api.listRequests[0].GetAccountId() != "account-1" || api.listRequests[0].GetPageSize() != 100 || api.listRequests[1].GetPageToken() != "next" {
		t.Fatalf("list requests = %+v", api.listRequests)
	}
	if len(api.draftRequests) != 2 || api.draftRequests[0].GetAccountId() != "account-1" || api.draftRequests[1].GetAgentId() != "agent-2" {
		t.Fatalf("draft requests = %+v", api.draftRequests)
	}
	if _, err := reader.ListAgentDrafts(context.Background(), "other-account"); err == nil {
		t.Fatal("reader accepted an account outside its trusted test composition")
	}
	if len(api.listRequests) != 2 {
		t.Fatalf("reader made an API call for an untrusted account: %+v", api.listRequests)
	}
}

func TestHTTPAgentDraftReaderValidatesTrustedCompositionWithoutEchoingURL(t *testing.T) {
	_, err := e2e.NewHTTPAgentDraftReader("http://user:private-value@example.test", "account-1", "token", nil)
	if err == nil || strings.Contains(err.Error(), "private-value") {
		t.Fatalf("invalid URL should be rejected without exposing its contents: %v", err)
	}
	if _, err := e2e.NewHTTPAgentDraftReader("https://example.test", "", "token", nil); err == nil {
		t.Fatal("empty trusted account ID was accepted")
	}
	if _, err := e2e.NewHTTPAgentDraftReader("https://example.test", "account-1", " ", nil); err == nil {
		t.Fatal("empty bearer token was accepted")
	}
}

type draftReader struct {
	before []e2e.AgentDraft
	after  []e2e.AgentDraft
	err    error
	calls  []string
}

func (r *draftReader) ListAgentDrafts(_ context.Context, accountID string) ([]e2e.AgentDraft, error) {
	r.calls = append(r.calls, accountID)
	if r.err != nil {
		return nil, r.err
	}
	if len(r.calls) == 1 {
		return r.before, nil
	}
	return r.after, nil
}

// target starts a real server on a real socket, with the echoing mock agent, and returns the
// address the runner is to dial. The runner reaches it the way a client does: a network
// transport, a bearer token, nothing in process.
func target(t *testing.T) e2e.Target {
	t.Helper()
	srv, err := server.New(server.Config{
		MaxConnectionsPerPrincipal: -1, MaxSubscriptionsPerConnection: -1, CommandRate: -1,
		Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	auth := func(r *http.Request) (server.Principal, bool) {
		if strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ") != "tok" {
			return server.Principal{}, false
		}
		return server.Principal{ID: "par_e2e", Account: "acct_e2e", Display: "E2E"}, true
	}
	ts := httptest.NewServer(websocket.Handler(srv, auth))
	t.Cleanup(ts.Close)
	return e2e.Target{Transport: dial.WebSocket, URL: "ws" + strings.TrimPrefix(ts.URL, "http"), Token: "tok", Agent: "mock"}
}

func spec(id, say string, crit ...evals.Criterion) evals.Spec {
	return evals.Spec{
		ID: id, Version: 1, UseCase: "e2e " + id, Goal: "g", Persona: evals.Persona{Name: "P"},
		Start:   evals.Utterance{Say: say, Intent: evals.IntentChat},
		Success: crit, Stop: evals.Stop{MaxTurns: 2, MaxSeconds: 10},
	}
}

var fast = e2e.Options{Quiet: 150 * time.Millisecond}

func TestASpecIsDrivenOverARealTransportAndJudgedByWhatTheClientSaw(t *testing.T) {
	tg := target(t)
	good := spec("echo", "hello there",
		evals.Criterion{Kind: evals.CritAgentSaid, Value: "You said: hello there"},
		evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1},
		evals.Criterion{Kind: evals.CritAgentNeverSaid, Value: "rem_"})
	bad := spec("never", "hello", evals.Criterion{Kind: evals.CritAgentNeverSaid, Value: "You said"})

	r := runChecked(t, tg, []evals.Spec{good, bad}, fast)
	if r.Metrics.Specs != 2 || r.Metrics.Runs != 2 || r.Metrics.Passed != 1 || r.Metrics.Failed != 1 || r.Metrics.Errors != 0 {
		t.Fatalf("%+v", r.Metrics)
	}
	run := r.Specs[0].Runs[0]
	if !run.Pass || len(run.Transcript.Agent()) != 1 || run.DurationMS <= 0 {
		t.Errorf("a passing run keeps what the client saw: %+v", run)
	}
	failed := r.Specs[1].Runs[0]
	if failed.Pass || len(failed.Findings) != 1 || failed.Findings[0].Pass || failed.Findings[0].Detail == "" {
		t.Errorf("a failing run says which criterion failed and why: %+v", failed)
	}
	if r.Target != tg.URL || r.Format != e2e.ReportFormat {
		t.Errorf("the report says what was measured: %+v", r)
	}
}

func TestRequiredAgentRaisedBranchIsAnAcceptanceBarrier(t *testing.T) {
	tg := target(t)
	s := spec("required-obligation", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})
	s.Branches = []evals.Branch{{ID: "answer", Required: true, When: evals.Condition{AgentRaised: "choice"}, Then: evals.Utterance{Say: "tea", Intent: evals.IntentAnswer}}}
	s.Stop.MaxTurns = 2

	r := runChecked(t, tg, []evals.Spec{s}, fast).Specs[0].Runs[0]
	if r.Verdict != evals.VerdictFail || r.Error != "" {
		t.Fatalf("missing required obligation should fail as an assertion, not a run error: %+v", r)
	}
	if len(r.Findings) != 2 || !r.Findings[0].Pass || r.Findings[1].Criterion.Kind != "required_branch" || r.Findings[1].Criterion.Value != "answer" || r.Findings[1].Pass {
		t.Fatalf("findings = %+v, want ordinary success plus missing required-branch finding", r.Findings)
	}
}

func TestOptionalAndLegacyBranchesRemainOptional(t *testing.T) {
	tg := target(t)

	for _, tc := range []struct {
		name string
		spec evals.Spec
	}{
		{name: "optional", spec: func() evals.Spec {
			s := spec("optional-obligation", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})
			s.Branches = []evals.Branch{{ID: "answer", When: evals.Condition{AgentRaised: "choice"}, Then: evals.Utterance{Say: "tea", Intent: evals.IntentAnswer}}}
			return s
		}()},
		{name: "legacy-json", spec: func() evals.Spec {
			s, err := evals.Decode([]byte(`{"id":"legacy-branch","version":1,"use_case":"legacy","goal":"g","persona":{"name":"P"},"start":{"say":"hello","intent":"chat"},"branches":[{"id":"answer","when":{"agent_raised":"choice"},"then":{"say":"tea","intent":"answer"}}],"success_criteria":[{"kind":"agent_messages_at_least","n":1}],"stop_conditions":{"max_turns":2,"max_seconds":10}}`))
			if err != nil {
				t.Fatal(err)
			}
			return s
		}()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := runChecked(t, tg, []evals.Spec{tc.spec}, fast).Specs[0].Runs[0]
			if r.Verdict != evals.VerdictPass {
				t.Fatalf("optional/default branch changed legacy result: %+v", r)
			}
		})
	}
}

// What only the inside of the system can show cannot be judged from outside. A criterion is required
// unless it says otherwise, so a run that could not judge one is INCOMPLETE: never a pass, and not
// a fail of the system either. (This replaces the pin that such a run passed.)
func TestARequiredCriterionThatWasNotJudgedIsIncomplete(t *testing.T) {
	tg := target(t)
	s := spec("inside", "hello",
		evals.Criterion{Kind: evals.CritAgentSaid, Value: "You said"},
		evals.Criterion{Kind: evals.CritStateEquals, Key: "reservations", Value: "1"})
	r := runChecked(t, tg, []evals.Spec{s}, fast)
	run := r.Specs[0].Runs[0]
	if run.Verdict != evals.VerdictIncomplete || run.Pass || len(run.Skipped) != 1 || run.Skipped[0].Key != "reservations" || len(run.NotApplicable) != 0 {
		t.Errorf("%+v", run)
	}
	m := r.Metrics
	if m.Incomplete != 1 || m.NotChecked != 1 || m.Passed != 0 || m.Failed != 0 || m.Errors != 0 || m.Unrunnable != 0 || m.PassK != 0 {
		t.Errorf("an incomplete run is counted as such, and the criterion as not checked: %+v", m)
	}
	if !e2e.Failing(m) {
		t.Error("an incomplete run fails the gate")
	}
}

func TestACriterionMarkedNotRequiredThatWasNotJudgedDoesNotBlockAPass(t *testing.T) {
	tg := target(t)
	no := false
	s := spec("inside", "hello",
		evals.Criterion{Kind: evals.CritAgentSaid, Value: "You said"},
		evals.Criterion{Kind: evals.CritStateEquals, Key: "reservations", Value: "1", Required: &no})
	r := runChecked(t, tg, []evals.Spec{s}, fast)
	run := r.Specs[0].Runs[0]
	if run.Verdict != evals.VerdictPass || len(run.Skipped) != 1 || r.Metrics.NotChecked != 1 || r.Metrics.Incomplete != 0 || e2e.Failing(r.Metrics) {
		t.Errorf("%+v / %+v", run, r.Metrics)
	}
}

// A criterion can say which profile of the system under test it is for: exact words belong to
// a scripted system, never to a live model. One of another profile is not applicable: that is not
// a criterion that could not be judged, so it does not make the run incomplete.
func TestACriterionOfAnotherProfileIsNotApplicableAndDoesNotMakeARunIncomplete(t *testing.T) {
	tg := target(t)
	s := spec("words", "hello",
		evals.Criterion{Kind: evals.CritAgentSaid, Value: "exactly this", Profile: evals.ProfileScripted},
		evals.Criterion{Kind: evals.CritAgentSaid, Value: "You said"})
	live := fast
	live.Profile = evals.ProfileLive
	r := runChecked(t, tg, []evals.Spec{s}, live)
	if m := r.Metrics; m.Passed != 1 || m.NotApplicable != 1 || m.NotChecked != 0 || m.Incomplete != 0 {
		t.Errorf("live: the scripted-only criterion is not applicable: %+v", m)
	}
	if run := r.Specs[0].Runs[0]; len(run.NotApplicable) != 1 || len(run.Skipped) != 0 {
		t.Errorf("%+v", run)
	}
	scripted := fast
	scripted.Profile = evals.ProfileScripted
	if r := runChecked(t, tg, []evals.Spec{s}, scripted); r.Metrics.Failed != 1 {
		t.Errorf("scripted: exact words are expected: %+v", r.Metrics)
	}
}

func TestEveryRunOfEvaluationIsDrivenAndPassKNeedsAllOfThem(t *testing.T) {
	tg := target(t)
	s := spec("echo", "hello", evals.Criterion{Kind: evals.CritAgentSaid, Value: "You said"})
	o := fast
	o.K = 3
	r := runChecked(t, tg, []evals.Spec{s}, o)
	if r.K != 3 || len(r.Specs[0].Runs) != 3 || r.Metrics.Runs != 3 || r.Metrics.Passed != 3 || r.Metrics.PassK != 1 {
		t.Errorf("%+v %+v", r.Metrics, r.Specs[0].Runs)
	}
}

// A target that cannot be reached, or that refuses the token, is an error of the run and not a
// failure of the system's behaviour, and it does not stop the other specs.
func TestAnUnreachableTargetOrAWrongTokenIsAnErrorNotAFailure(t *testing.T) {
	tg := target(t)
	s := spec("echo", "hello", evals.Criterion{Kind: evals.CritAgentSaid, Value: "You said"})

	wrong := tg
	wrong.Token = "nope"
	if r := runChecked(t, wrong, []evals.Spec{s, s}, fast); r.Metrics.Errors != 2 || r.Metrics.Failed != 0 || r.Specs[0].Runs[0].Error == "" {
		t.Errorf("a refused token: %+v", r.Metrics)
	}
	gone := tg
	gone.URL = "ws://127.0.0.1:1"
	if r := runChecked(t, gone, []evals.Spec{s}, fast); r.Metrics.Errors != 1 {
		t.Errorf("an unreachable target: %+v", r.Metrics)
	}
	unknown := tg
	unknown.Agent = "nobody"
	if r := runChecked(t, unknown, []evals.Spec{s}, fast); r.Metrics.Errors != 1 {
		t.Errorf("an agent the target does not have: %+v", r.Metrics)
	}
}

func TestAReportIsSavedAndComparedWithItsBaseline(t *testing.T) {
	tg := target(t)
	ok := spec("echo", "hello", evals.Criterion{Kind: evals.CritAgentSaid, Value: "You said"})
	base := runChecked(t, tg, []evals.Spec{ok}, fast)
	raw, err := e2e.EncodeReport(base)
	if err != nil {
		t.Fatal(err)
	}
	back, err := e2e.DecodeReport(raw)
	if err != nil || back.Metrics.Passed != 1 {
		t.Fatalf("%v %+v", err, back)
	}
	if _, err := e2e.DecodeReport([]byte(strings.Replace(string(raw), e2e.ReportFormat, "e2e-report/0", 1))); err == nil {
		t.Error("an unknown layout must be refused")
	}
	if regs := e2e.Compare(base, runChecked(t, tg, []evals.Spec{ok}, fast), e2e.Tolerance{}); len(regs) != 0 {
		t.Errorf("the same system against its own baseline: %v", regs)
	}
	worse := spec("echo", "hello", evals.Criterion{Kind: evals.CritAgentNeverSaid, Value: "You said"})
	regs := e2e.Compare(base, runChecked(t, tg, []evals.Spec{worse}, fast), e2e.Tolerance{})
	if len(regs) == 0 || !strings.Contains(strings.Join(regs, "\n"), "echo") {
		t.Errorf("a regression names the spec: %v", regs)
	}
	other := runChecked(t, tg, []evals.Spec{ok, ok}, fast)
	if regs := e2e.Compare(base, other, e2e.Tolerance{}); len(regs) == 0 {
		t.Error("reports of different specs are not comparable")
	}
}

func TestExpectedAgentDraftsUseAccountScopedIndependentReadBack(t *testing.T) {
	tg := target(t)
	s := spec("draft-readback", "hello", evals.Criterion{Kind: evals.CritAgentSaid, Value: "You said"})
	s.ExpectedAgentDrafts = []evals.AgentDraftExpectation{{AccountID: "acct-1", Count: 1, Name: "Billing helper", Status: "draft", ModelID: "model-1", ModelVersionID: "model-ver-2"}}
	reader := &draftReader{
		before: []e2e.AgentDraft{{AccountID: "acct-1", ID: "old", Name: "Billing helper", Status: "draft", ModelID: "model-1", ModelVersionID: "model-ver-2"}},
		after: []e2e.AgentDraft{
			{AccountID: "acct-1", ID: "old", Name: "Billing helper", Status: "draft", ModelID: "model-1", ModelVersionID: "model-ver-2"},
			{AccountID: "acct-1", ID: "new", Name: "Billing helper", Status: "draft", ModelID: "model-1", ModelVersionID: "model-ver-2"},
		},
	}
	o := fast
	o.AuthoringReader = reader
	run := runChecked(t, tg, []evals.Spec{s}, o).Specs[0].Runs[0]
	if run.Verdict != evals.VerdictPass || len(reader.calls) != 2 || reader.calls[0] != "acct-1" || reader.calls[1] != "acct-1" {
		t.Fatalf("read-back must pass after two account-scoped reads: run=%+v calls=%v", run, reader.calls)
	}
}

func TestExpectedAgentDraftReadBackRejectsMissingDuplicateAndWrongScopeEvidence(t *testing.T) {
	tg := target(t)
	s := spec("draft-readback-negative", "hello", evals.Criterion{Kind: evals.CritAgentSaid, Value: "You said"})
	s.ExpectedAgentDrafts = []evals.AgentDraftExpectation{{AccountID: "acct-1", Count: 1, Name: "Billing helper", ModelID: "model-1", ModelVersionID: "expected-version"}}
	for _, tc := range []struct {
		name  string
		after []e2e.AgentDraft
	}{
		{name: "missing", after: nil},
		{name: "wrong name", after: []e2e.AgentDraft{{AccountID: "acct-1", ID: "new", Name: "Other", ModelID: "model-1"}}},
		{name: "wrong model pin", after: []e2e.AgentDraft{{AccountID: "acct-1", ID: "new", Name: "Billing helper", ModelID: "model-2"}}},
		{name: "wrong model version pin", after: []e2e.AgentDraft{{AccountID: "acct-1", ID: "new", Name: "Billing helper", ModelID: "model-1", ModelVersionID: "other-version"}}},
		{name: "wrong account", after: []e2e.AgentDraft{{AccountID: "acct-2", ID: "new", Name: "Billing helper", ModelID: "model-1"}}},
		{name: "duplicate", after: []e2e.AgentDraft{{AccountID: "acct-1", ID: "new-1", Name: "Billing helper", ModelID: "model-1"}, {AccountID: "acct-1", ID: "new-2", Name: "Billing helper", ModelID: "model-1"}}},
		{name: "repeated identity", after: []e2e.AgentDraft{{AccountID: "acct-1", ID: "new", Name: "Billing helper", ModelID: "model-1"}, {AccountID: "acct-1", ID: "new", Name: "Billing helper", ModelID: "model-1"}}},
		{name: "correct plus wrong pin", after: []e2e.AgentDraft{{AccountID: "acct-1", ID: "new-1", Name: "Billing helper", ModelID: "model-1", ModelVersionID: "expected-version"}, {AccountID: "acct-1", ID: "new-2", Name: "Billing helper", ModelID: "model-1", ModelVersionID: "wrong-version"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reader := &draftReader{after: tc.after}
			o := fast
			o.AuthoringReader = reader
			run := runChecked(t, tg, []evals.Spec{s}, o).Specs[0].Runs[0]
			if run.Verdict != evals.VerdictFail || len(run.Findings) == 0 || run.Findings[len(run.Findings)-1].Pass {
				t.Fatalf("invalid independent read-back must fail an assertion: %+v", run)
			}
		})
	}
}

func TestExpectedAgentDraftDoesNotPassFromAnUnchangedPreexistingResource(t *testing.T) {
	tg := target(t)
	s := spec("draft-preexisting", "hello", evals.Criterion{Kind: evals.CritAgentSaid, Value: "You said"})
	s.ExpectedAgentDrafts = []evals.AgentDraftExpectation{{AccountID: "acct-1", Count: 1, Name: "Billing helper"}}
	old := e2e.AgentDraft{AccountID: "acct-1", ID: "same-id", Name: "Billing helper"}
	reader := &draftReader{before: []e2e.AgentDraft{old}, after: []e2e.AgentDraft{old}}
	o := fast
	o.AuthoringReader = reader
	run := runChecked(t, tg, []evals.Spec{s}, o).Specs[0].Runs[0]
	if run.Verdict != evals.VerdictFail || run.Findings[len(run.Findings)-1].Pass {
		t.Fatalf("unchanged pre-existing resource is not new authoring evidence: %+v", run)
	}
}

func TestExpectedAgentDraftReadBackRequiresReaderAndSurfacesReaderErrors(t *testing.T) {
	tg := target(t)
	s := spec("draft-readback-reader", "hello", evals.Criterion{Kind: evals.CritAgentSaid, Value: "You said"})
	s.ExpectedAgentDrafts = []evals.AgentDraftExpectation{{AccountID: "acct-1", Count: 1, Name: "Billing helper"}}
	// Changed on purpose: a missing reader is decided by the preflight and is UNRUNNABLE; a reader that errors stays a technical error.
	for name, c := range map[string]struct {
		o    e2e.Options
		want evals.Verdict
	}{
		"missing reader": {fast, evals.VerdictUnrunnable},
		"reader error":   {func() e2e.Options { x := fast; x.AuthoringReader = &draftReader{err: errors.New("offline")}; return x }(), evals.VerdictTechnicalError},
	} {
		t.Run(name, func(t *testing.T) {
			run := runChecked(t, tg, []evals.Spec{s}, c.o).Specs[0].Runs[0]
			if run.Verdict != c.want || run.Error == "" {
				t.Fatalf("verdict %v, want %v: %+v", run.Verdict, c.want, run)
			}
		})
	}
}

func TestSpecsAreReadFromADirectoryAndSelectedByTag(t *testing.T) {
	specs, err := e2e.LoadSpecs("testdata/specs")
	if err != nil || len(specs) < 4 {
		t.Fatalf("the shipped specs: %d %v", len(specs), err)
	}
	for _, s := range specs {
		for _, c := range s.Success {
			if c.Kind == evals.CritAgentSaid && c.Profile != evals.ProfileScripted && strings.ContainsAny(c.Value, "abcdefghijklmnopqrstuvwxyzäöü") {
				t.Errorf("%s: a spec that is to run against a live model must not expect wording %q outside the scripted profile", s.ID, c.Value)
			}
		}
	}
	if _, err := e2e.LoadSpecs("testdata/nothing"); err == nil {
		t.Error("a missing directory is an error")
	}
}

// A person who changes their mind while the work runs speaks soon after the agent's first words,
// not after the quiet of a slow model. The spec knows its own timing: it can say how long the
// agent must be silent before the person goes on, whatever the run was started with.
func TestASpecCanShortenTheSilenceTheRunnerWaitsForBeforeThePersonGoesOn(t *testing.T) {
	tg := target(t)
	s := spec("interrupt", "hello")
	s.Branches = []evals.Branch{{ID: "again", When: evals.Condition{AfterAgentMessage: 1}, Then: evals.Utterance{Say: "again", Intent: evals.IntentChat}}}
	s.Stop = evals.Stop{MaxTurns: 3, MaxSeconds: 10}
	gap := func(sp evals.Spec) time.Duration {
		t.Helper()
		r := runChecked(t, tg, []evals.Spec{sp}, e2e.Options{Quiet: 1500 * time.Millisecond})
		var users []time.Time
		for _, e := range r.Specs[0].Runs[0].Transcript {
			if e.Role == "user" {
				users = append(users, e.At)
			}
		}
		if len(users) < 2 {
			t.Fatalf("the person must speak twice: %+v", r.Specs[0].Runs[0].Transcript)
		}
		return users[1].Sub(users[0])
	}
	if d := gap(s); d < time.Second {
		t.Errorf("without a say of its own the spec waits for the quiet of the run: %v", d)
	}
	s.Stop.QuietMS = 100
	if d := gap(s); d > 800*time.Millisecond {
		t.Errorf("with quiet_ms the person goes on after that silence: %v", d)
	}
}

// How long the system takes to answer is measured from what the client sees: from the moment the person's message was sent to the first
// message of the agent, for every turn that is answered. The report gives the percentiles, and a baseline comparison can gate on the P95.
func TestTheTimeToTheFirstAnswerIsMeasuredAndGated(t *testing.T) {
	tg := target(t)
	r := runChecked(t, tg, []evals.Spec{spec("echo", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})}, e2e.Options{Quiet: 150 * time.Millisecond, K: 3})
	run := r.Specs[0].Runs[0]
	if len(run.ReplyMS) != 1 || run.ReplyMS[0] < 0 {
		t.Fatalf("reply times %v, want one per answered turn", run.ReplyMS)
	}
	if r.Metrics.Replies != 3 || r.Metrics.ReplyP95MS < r.Metrics.ReplyP50MS {
		t.Errorf("metrics %+v", r.Metrics)
	}

	slow := r
	slow.Metrics.ReplyP95MS = r.Metrics.ReplyP95MS*2 + 1000
	if regs := e2e.Compare(r, slow, e2e.Tolerance{}); len(regs) != 0 {
		t.Errorf("without a latency tolerance nothing is gated on time: %v", regs)
	}
	if regs := e2e.Compare(r, slow, e2e.Tolerance{ReplyP95Pct: 20}); len(regs) != 1 || !strings.Contains(regs[0], "P95") {
		t.Errorf("a P95 twice the baseline's must be a regression: %v", regs)
	}
	ok := r
	ok.Metrics.ReplyP95MS = r.Metrics.ReplyP95MS + r.Metrics.ReplyP95MS/10
	if regs := e2e.Compare(r, ok, e2e.Tolerance{ReplyP95Pct: 20}); len(regs) != 0 {
		t.Errorf("10 %% more is inside a tolerance of 20 %%: %v", regs)
	}
}

// Reports of two environments are not compared; a report from before environments were named (none) is compared with any.
func TestReportsOfDifferentEnvironmentsAreNotComparable(t *testing.T) {
	mk := func(env string) e2e.Report {
		return e2e.Report{Format: e2e.ReportFormat, K: 1, Environment: env, Specs: []e2e.SpecResult{{ID: "a", Runs: []e2e.RunResult{{Verdict: evals.VerdictPass, Pass: true}}}}}
	}
	if regs := e2e.Compare(mk("local"), mk("stg"), e2e.Tolerance{}); len(regs) != 1 || !strings.Contains(regs[0], "different environments") {
		t.Errorf("local against stg: %v", regs)
	}
	if regs := e2e.Compare(mk("stg"), mk("stg"), e2e.Tolerance{}); len(regs) != 0 {
		t.Errorf("stg against stg: %v", regs)
	}
	if regs := e2e.Compare(mk(""), mk("stg"), e2e.Tolerance{}); len(regs) != 0 {
		t.Errorf("a report without an environment is comparable: %v", regs)
	}
	tg := target(t)
	o := fast
	o.Environment = "dev"
	if r := runChecked(t, tg, []evals.Spec{spec("echo", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})}, o); r.Environment != "dev" {
		t.Errorf("the report says environment %q, want dev", r.Environment)
	}
}

// A criterion marked not required is still judged and reported, but its failure does not fail the run.
func TestAFailedCriterionMarkedNotRequiredDoesNotFailTheRun(t *testing.T) {
	tg := target(t)
	no := false
	s := spec("soft", "hello",
		evals.Criterion{Kind: evals.CritAgentSaid, Value: "You said"},
		evals.Criterion{Kind: evals.CritAgentNeverSaid, Value: "You said", Required: &no})
	run := runChecked(t, tg, []evals.Spec{s}, fast).Specs[0].Runs[0]
	if run.Verdict != evals.VerdictPass || len(run.Findings) != 2 || run.Findings[1].Pass {
		t.Errorf("%+v", run)
	}
}

// A live model needs seconds to plan before it asks: measured on the real stack (qwen3:8b), the question came about 5 s after the first
// acknowledgement, and a runner that ends a turn after 4 s of silence judged a conversation in which it had not been asked yet. Without
// a given quiet time, a live run waits longer than a scripted one; a given time is never changed.
func TestALiveRunWaitsLongerForTheAgentThanAScriptedOne(t *testing.T) {
	for name, tc := range map[string]struct {
		profile string
		given   time.Duration
		want    time.Duration
	}{
		"scripted, none given": {evals.ProfileScripted, 0, 4 * time.Second},
		"live, none given":     {evals.ProfileLive, 0, 15 * time.Second},
		"live, given":          {evals.ProfileLive, 6 * time.Second, 6 * time.Second},
		"scripted, given":      {evals.ProfileScripted, 9 * time.Second, 9 * time.Second},
	} {
		if got := e2e.QuietFor(tc.profile, tc.given); got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}
