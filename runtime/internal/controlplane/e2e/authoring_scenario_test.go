//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"database/sql"
	"encoding/pem"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/auth"
	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/internal/repo"
	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/client/dial"
	"github.com/robotelos/robotelos/protocol/transport/websocket"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/apiserver"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformapi"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/stack"
	"github.com/robotelos/robotelos/runtime/internal/dataplane"
	"github.com/robotelos/robotelos/runtime/internal/domain/apiidentity"
	"github.com/robotelos/robotelos/runtime/internal/domain/delegation"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
	"github.com/robotelos/robotelos/runtime/internal/models/modelstest"
	"github.com/robotelos/robotelos/runtime/internal/pgtest"
)

// Scenario B, through the conversation protocol and against the real system: the data plane (gateway and engine, its own
// database), the Control API (its own database, row level security), and nothing between them but the public API. Only the
// model is scripted. The assistant is asked for a draft of a billing support agent, asks which model, resumes the same work
// on the answer, creates the draft through the Control API with the delegation of the person (no token of theirs is held),
// and the runner reads it back through the public REST API before it believes the result.

const conversationToken = "authoring-scenario-token"

type authoringStack struct {
	*stack.Stack
	tn         stack.Tenant
	grpcAddr   string
	restURL    string
	signer     *delegation.Signer
	dataAddr   string
	dataAdmin  *sql.DB
	target     e2e.Target
	stopData   func() error
	env        map[string]string
	creates    func() int // how many CreateAgent calls reached the Control API
	loseAcks   func(n int)
	modelCalls *modelstest.Calls
}

func freeAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	return l.Addr().String()
}

func waitReady(t *testing.T, url string) {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		if resp, err := http.Get(url); err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("%s was not ready", url)
}

func scriptFor(o authoringOptions, modelVersionID string) modelstest.Script {
	if o.script != nil {
		return *o.script
	}
	if o.openSlots {
		return openSlotScript(modelVersionID)
	}
	return billingScript(modelVersionID)
}

// openSlotScript is the same conversation as billingScript on the path of the open slots: the planner does not ask, it plans the draft with a
// placeholder for the model, labelled default; the system asks the person, and the interpreter turns the answer into the value of the field.
func openSlotScript(modelVersionID string) modelstest.Script {
	return modelstest.Script{
		Selector: func(string) string { return `{"capabilities":["agent.create_draft"]}` },
		Interpreter: func(user string) string {
			if strings.Contains(user, "<open_value ") {
				return fmt.Sprintf(`{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"ANSWER_INPUT","values":[{"field":"model_version_id","value":%q}]}]}`, modelVersionID)
			}
			return `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"REQUEST_WORK","objective":"create a billing support agent draft"}]}`
		},
		Planner: func(string) string {
			return `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Create a draft of a billing support agent"},` +
				`"steps":[{"key":"create","capability":"agent.create_draft","input":{"name":"billing-support","description":"Answers billing questions","model_version_id":"00000000-0000-0000-0000-000000000000"},` +
				`"provenance":{"name":{"source":"user","confidence":1,"quote":"billing support"},"description":{"source":"inferred","confidence":0.9,"quote":""},"model_version_id":{"source":"default","confidence":0,"quote":""}}}]}`
		},
	}
}

func billingScript(modelVersionID string) modelstest.Script {
	return modelstest.Script{
		Selector: func(string) string { return `{"capabilities":["agent.create_draft"]}` },
		Interpreter: func(user string) string {
			if strings.Contains(user, "<open_input>") && strings.Contains(user, "<input>Use the standard model.</input>") {
				return `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"ANSWER_INPUT"}]}`
			}
			return `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"REQUEST_WORK","objective":"create a billing support agent draft"}]}`
		},
		Planner: func(user string) string {
			if strings.Contains(user, "standard model") {
				return fmt.Sprintf(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Create a draft of a billing support agent"},`+
					`"steps":[{"key":"create","capability":"agent.create_draft","input":{"name":"billing-support","description":"Answers billing questions","model_version_id":%q}}]}`, modelVersionID)
			}
			return `{"planFormat":"semantic-v2","status":"CLARIFY","missing":[{"capability":"agent.create_draft","field":"model_version_id"}],"questions":["Which model should the agent use?"]}`
		},
	}
}

// authoringOptions shape the faults of a run.
type authoringOptions struct {
	// trustAnotherKey makes the Control API trust a key that is not the engine's.
	trustAnotherKey bool
	// loseCreateAcks is how many CreateAgent calls commit and then fail for the caller: a lost acknowledgement.
	loseCreateAcks int
	// openSlots makes the scripted planner answer with a plan whose model is a placeholder labelled default, and the interpreter answer with the
	// value of the field: the way the engine now takes a request with a missing value (the Goal is ACTIVE and the task waits).
	openSlots bool
	// script replaces the scripted model of the scenario altogether.
	script *modelstest.Script
}

// createCalls counts the CreateAgent calls that reached the Control API handler and committed.
var createCalls atomic.Int64

func startAuthoringStack(t *testing.T, opts ...func(*authoringOptions)) *authoringStack {
	t.Helper()
	var o authoringOptions
	for _, f := range opts {
		f(&o)
	}
	createCalls.Store(0)
	lose := atomic.Int64{}
	lose.Store(int64(o.loseCreateAcks))
	cs := stack.New(t)
	tn := cs.NewTenant()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	trusted := pub
	if o.trustAnotherKey {
		trusted, _, _ = ed25519.GenerateKey(rand.Reader)
	}
	verifier, _ := delegation.NewVerifier(trusted)
	signer, _ := delegation.NewSigner(priv)

	// The Control API, over a real listener.
	bearer := func(ctx context.Context) (context.Context, error) {
		token, err := auth.AuthFromMD(ctx, "bearer")
		if err != nil || !strings.HasPrefix(token, "user:") {
			return nil, status.Error(codes.Unauthenticated, "authentication required")
		}
		return apiidentity.WithPrincipal(ctx, apiidentity.Principal{UserID: strings.TrimPrefix(token, "user:")}), nil
	}
	authenticate, options := apiserver.Delegated(bearer, verifier)
	options = append(options, grpc.ChainUnaryInterceptor(func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		resp, err := handler(ctx, req)
		if info.FullMethod == controlplanev1.Agents_CreateAgent_FullMethodName && err == nil {
			createCalls.Add(1)
			if lose.Add(-1) >= 0 {
				// The create committed; the caller is told the connection failed.
				return nil, status.Error(codes.Unavailable, "connection reset after commit")
			}
		}
		return resp, err
	}))
	server := apiserver.New(authenticate, controlplanev1.UnimplementedAccountsServer{}, slog.New(slog.NewTextHandler(io.Discard, nil)), options...)
	services := platformapi.Services{Agents: cs.Agents}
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
	rest := httptest.NewServer(mux)
	t.Cleanup(rest.Close)

	// The engine's key, as a file: the operator's PEM, and the public half is what the Control API trusts.
	der, _ := x509.MarshalPKCS8PrivateKey(priv)
	keyFile := filepath.Join(t.TempDir(), "engine-delegation.pem")
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}

	// The data plane, with its own database, and a conversation token whose participant is the control-plane user.
	modelURL, calls := modelstest.Server(t, scriptFor(o, tn.Deps.ModelVersionID))
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	admin := pgtest.OpenDB(t, sd.Admin, 2)
	tokens := filepath.Join(t.TempDir(), "tokens.json")
	participant := "par_" + tn.Developer.UserID
	if err := os.WriteFile(tokens, fmt.Appendf(nil, `{"tokens":{%q:{"id":%q,"account":%q,"display":"Robin"}}}`, conversationToken, participant, tn.Account.ID), 0o600); err != nil {
		t.Fatal(err)
	}
	dataAddr := freeAddr(t)
	env := map[string]string{
		"ROBOTELOS_DATAPLANE_ROLES": "gateway,engine", "ROBOTELOS_GATEWAY_DATABASE_URL": sd.App, "ROBOTELOS_GATEWAY_WORKER_DATABASE_URL": sd.Worker,
		"ROBOTELOS_GATEWAY_TOKENS_FILE": tokens, "ROBOTELOS_GATEWAY_HTTP_ADDR": dataAddr, "ROBOTELOS_GATEWAY_GRPC_ADDR": "off", "ROBOTELOS_GATEWAY_MAX_CONNS": "10",
		"ROBOTELOS_GATEWAY_INSPECT": "true", "ROBOTELOS_GATEWAY_AUTHORING_CAPABILITY": "true",
		"ROBOTELOS_ENGINE_DATABASE_URL": sd.Engine, "ROBOTELOS_ENGINE_APP_DATABASE_URL": sd.App, "ROBOTELOS_ENGINE_ZONE": "Europe/Berlin", "ROBOTELOS_ENGINE_POLL": "25ms",
		"ROBOTELOS_ENGINE_CONTROLAPI_ADDR": listener.Addr().String(), "ROBOTELOS_ENGINE_DELEGATION_KEY_FILE": keyFile,
		"ROBOTELOS_MODELS_OLLAMA_URL": modelURL, "ROBOTELOS_MODELS_INTERPRETER": "fake", "ROBOTELOS_MODELS_NARRATOR": "fake", "ROBOTELOS_MODELS_PLANNER": "fake",
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		err := dataplane.Run(ctx, func(k string) string { return env[k] }, slog.New(slog.NewTextHandler(io.Discard, nil)))
		done <- err
	}()
	stop := func() error {
		cancel()
		select {
		case err := <-done:
			return err
		case <-time.After(40 * time.Second):
			return fmt.Errorf("the data plane did not stop")
		}
	}

	waitReady(t, "http://"+dataAddr+"/readyz")

	out := &authoringStack{
		Stack: cs, tn: tn, grpcAddr: listener.Addr().String(), restURL: rest.URL, signer: signer, dataAddr: dataAddr, dataAdmin: admin,
		target:   e2e.Target{Transport: dial.WebSocket, URL: "ws://" + dataAddr + "/v1/ws", Token: conversationToken, Agent: "concierge", InspectURL: "http://" + dataAddr},
		stopData: stop, modelCalls: calls, env: env,
	}
	t.Cleanup(func() { _ = out.stopData() }) // the current data plane, after any restart
	return out
}

func (s *authoringStack) reader(t *testing.T) *e2e.HTTPAgentDraftReader {
	t.Helper()
	r, err := e2e.NewHTTPAgentDraftReader(s.restURL, s.tn.Account.ID, "user:"+s.tn.Developer.UserID, nil)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func loadBillingSpec(t *testing.T, s *authoringStack) []evals.Spec {
	t.Helper()
	specs, err := e2e.LoadSpecs(repo.Path(t, "runtime", "internal", "evalkit", "e2e", "testdata", "authoring"))
	if err != nil {
		t.Fatal(err)
	}
	if len(specs) != 1 {
		t.Fatalf("specs = %d, want the one scenario", len(specs))
	}
	for i := range specs[0].ExpectedAgentDrafts {
		specs[0].ExpectedAgentDrafts[i].AccountID = s.tn.Account.ID
		specs[0].ExpectedAgentDrafts[i].ModelVersionID = s.tn.Deps.ModelVersionID
	}
	return specs
}

func TestScenarioBTheAssistantAsksForTheModelResumesAndCreatesTheDraftThroughThePublicAPI(t *testing.T) {
	s := startAuthoringStack(t)
	specs := loadBillingSpec(t, s)
	report := e2e.Run(t.Context(), s.target, specs, e2e.Options{Profile: evals.ProfileScripted, Quiet: 1500 * time.Millisecond, AuthoringReader: s.reader(t)})

	for _, sp := range report.Specs {
		for i, run := range sp.Runs {
			if run.Error != "" {
				t.Errorf("%s run %d could not be made: %s", sp.ID, i+1, run.Error)
			}
			for _, f := range run.Findings {
				if !f.Pass {
					t.Errorf("%s run %d: %s: %s", sp.ID, i+1, f.Criterion.Kind, f.Detail)
				}
			}
			for _, e := range run.Transcript {
				t.Logf("%s, %s: %s", e.Role, e.Intent, e.Text)
			}
		}
	}
	if report.Metrics.Passed != report.Metrics.Specs {
		t.Fatalf("the scenario did not pass: %+v", report.Metrics)
	}
	// Independent of the runner: one agent, by the participant's user, with the model the person chose.
	if n := s.Env.Count(`SELECT count(*) FROM agents WHERE account_id = $1 AND name = 'billing-support'`, s.tn.Account.ID); n != 1 {
		t.Fatalf("agents named billing-support = %d, want 1", n)
	}
	if n := s.Env.Count(`SELECT count(*) FROM audit_events WHERE account_id = $1 AND action = 'agent.create' AND actor_user_id = $2`, s.tn.Account.ID, s.tn.Developer.UserID); n != 1 {
		t.Fatalf("agent.create audited for the participant = %d, want 1", n)
	}
	if n := s.Env.Count(`SELECT count(*) FROM agent_create_command_receipts WHERE account_id = $1 AND subject_user_id = $2`, s.tn.Account.ID, s.tn.Developer.UserID); n != 1 {
		t.Fatalf("create receipts = %d, want 1: the command left its durable receipt", n)
	}
	_ = metadata.MD{}
}

func runBilling(t *testing.T, s *authoringStack) e2e.Report {
	t.Helper()
	return e2e.Run(t.Context(), s.target, loadBillingSpec(t, s), e2e.Options{Profile: evals.ProfileScripted, Quiet: 1500 * time.Millisecond, AuthoringReader: s.reader(t)})
}

func passed(r e2e.Report) bool { return r.Metrics.Passed == r.Metrics.Specs && r.Metrics.Specs > 0 }

// The delegation is what lets the engine act. A Control API that does not trust the engine's key refuses every attempt, and
// the scenario must fail and leave no agent: the pass above is not an artefact of the harness.
func TestScenarioBFailsAndCreatesNothingWhenTheControlAPIDoesNotTrustTheEnginesKey(t *testing.T) {
	s := startAuthoringStack(t, func(o *authoringOptions) { o.trustAnotherKey = true })
	if report := runBilling(t, s); passed(report) {
		t.Fatalf("the scenario passed although the Control API trusts another key: %+v", report.Metrics)
	}
	if n := s.Env.Count(`SELECT count(*) FROM agents WHERE account_id = $1 AND name = 'billing-support'`, s.tn.Account.ID); n != 0 {
		t.Fatalf("agents = %d, want 0", n)
	}
}

// The create commits and its acknowledgement is lost. The engine retries the same operation, the Control API replays the
// receipt, and there is still exactly one agent: the Control API saw the command twice and created it once.
func TestScenarioBALostAcknowledgementCreatesNoSecondAgent(t *testing.T) {
	s := startAuthoringStack(t, func(o *authoringOptions) { o.loseCreateAcks = 1 })
	report := runBilling(t, s)
	for _, sp := range report.Specs {
		for _, run := range sp.Runs {
			for _, f := range run.Findings {
				if !f.Pass {
					t.Errorf("%s: %s: %s", sp.ID, f.Criterion.Kind, f.Detail)
				}
			}
		}
	}
	if !passed(report) {
		t.Fatalf("the scenario did not pass after a lost acknowledgement: %+v", report.Metrics)
	}
	if n := s.Env.Count(`SELECT count(*) FROM agents WHERE account_id = $1 AND name = 'billing-support'`, s.tn.Account.ID); n != 1 {
		t.Fatalf("agents = %d, want exactly 1", n)
	}
	if calls := createCalls.Load(); calls < 2 {
		t.Fatalf("CreateAgent reached the Control API %d time(s); the retry after the lost acknowledgement never happened", calls)
	}
	if n := s.Env.Count(`SELECT count(*) FROM agent_create_command_receipts WHERE account_id = $1`, s.tn.Account.ID); n != 1 {
		t.Fatalf("receipts = %d, want 1: one command, replayed", n)
	}
}

// restartDataPlane stops the data plane and starts it again on the same databases and the same address: a deployment, a
// crash or a node that goes away. Nothing in memory survives; what the conversation and the run need is in PostgreSQL.
func (s *authoringStack) restartDataPlane(t *testing.T) {
	t.Helper()
	if err := s.stopData(); err != nil {
		t.Fatalf("stop the data plane: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- dataplane.Run(ctx, func(k string) string { return s.env[k] }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	}()
	s.stopData = func() error {
		cancel()
		select {
		case err := <-done:
			return err
		case <-time.After(40 * time.Second):
			return fmt.Errorf("the data plane did not stop")
		}
	}
	waitReady(t, "http://"+s.dataAddr+"/readyz")
}

// conversation is one client on the conversation protocol over a WebSocket, collecting what the agent says.
type conversation struct {
	c    *client.Client
	id   string
	mu   sync.Mutex
	said []string
}

func (s *authoringStack) connect(t *testing.T, conversationID string) *conversation {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	conn, err := websocket.Dial(t.Context(), "ws://"+s.dataAddr+"/v1/ws", conversationToken)
	if err != nil {
		t.Fatal(err)
	}
	c := client.New(conn)
	t.Cleanup(func() { _ = c.Close() })
	if _, err := c.Initialize(ctx, protocol.InitializeRequest{ProtocolVersions: []string{"1"}}); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	cv := &conversation{c: c, id: conversationID}
	if cv.id == "" {
		created, err := c.CreateConversation(ctx, protocol.NewID("cmd"), "concierge", "Billing agent")
		if err != nil || created.Disposition != protocol.Accepted {
			t.Fatalf("create conversation: %+v, %v", created, err)
		}
		cv.id = created.ConversationID
	}
	sub, err := c.Subscribe(t.Context(), cv.id, nil)
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	participant := "par_" + s.tn.Developer.UserID
	go func() {
		for {
			f, err := sub.Next(t.Context())
			if err != nil {
				return
			}
			if f.Event.Type == protocol.TypeMessage && f.Event.Sender != participant {
				cv.mu.Lock()
				cv.said = append(cv.said, string(f.Event.Content))
				cv.mu.Unlock()
			}
		}
	}()
	return cv
}

func (cv *conversation) send(t *testing.T, text string) {
	t.Helper()
	if _, err := cv.c.SendText(t.Context(), cv.id, protocol.NewID("cmd"), text); err != nil {
		t.Fatalf("send %q: %v", text, err)
	}
}

// waitSaid waits until the agent has said something that contains the text.
func (cv *conversation) waitSaid(t *testing.T, text string, within time.Duration) {
	t.Helper()
	for end := time.Now().Add(within); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		cv.mu.Lock()
		for _, m := range cv.said {
			if strings.Contains(m, text) {
				cv.mu.Unlock()
				return
			}
		}
		cv.mu.Unlock()
	}
	cv.mu.Lock()
	defer cv.mu.Unlock()
	t.Fatalf("the agent did not say %q within %v; it said %v", text, within, cv.said)
}

// waitRunsCompleted waits until every engine run is COMPLETED, and reports the runs and operations if that does not happen.
func (s *authoringStack) waitRunsCompleted(t *testing.T, within time.Duration) {
	t.Helper()
	var open int
	for end := time.Now().Add(within); ; time.Sleep(50 * time.Millisecond) {
		if err := s.dataAdmin.QueryRow(`SELECT count(*) FROM robotelos_engine_runs WHERE status <> 'COMPLETED'`).Scan(&open); err != nil {
			t.Fatal(err)
		}
		if open == 0 {
			return
		}
		if !time.Now().Before(end) {
			break
		}
	}
	dump := func(query string) string {
		rows, err := s.dataAdmin.Query(query)
		if err != nil {
			return err.Error()
		}
		defer func() { _ = rows.Close() }()
		var out strings.Builder
		for rows.Next() {
			var a, b, c sql.NullString // pause_reason and error are NULL for most rows
			if err := rows.Scan(&a, &b, &c); err != nil {
				return err.Error()
			}
			fmt.Fprintf(&out, "\n  %q %q %q", a.String, b.String, c.String)
		}
		if err := rows.Err(); err != nil {
			return err.Error()
		}
		return out.String()
	}
	t.Fatalf("%d run(s) not COMPLETED after %v\nruns (run_id, status, pause_reason):%s\noperations (op_key, state, error):%s", open, within,
		dump(`SELECT run_id, status, pause_reason FROM robotelos_engine_runs ORDER BY created_at`),
		dump(`SELECT op_key, state, error FROM robotelos_engine_operations ORDER BY created_at`))
}

// The data plane goes away while the assistant waits for the model, and comes back. The person answers on a new connection and
// the work is finished: one goal, one create operation, one agent. (At planning time the engine does not keep the first run
// open: the question ends it and the answer starts the run that does the work. See the gap in the progress ledger.)
func TestScenarioBTheAnswerAfterARestartWhileWaitingForTheModelChoiceFinishesTheWork(t *testing.T) {
	s := startAuthoringStack(t)
	first := s.connect(t, "")
	first.send(t, "Please create a draft of a billing support agent for me.")
	first.waitSaid(t, "?", 30*time.Second)
	// The question is out: the run that asked it has ended, and there is no goal and no create operation yet.
	var goalsBefore, createsBefore int
	if err := s.dataAdmin.QueryRow(`SELECT (SELECT count(*) FROM robotelos_goals), (SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'agent.create_draft')`).Scan(&goalsBefore, &createsBefore); err != nil || goalsBefore != 0 || createsBefore != 0 {
		t.Fatalf("before the restart: goals %d, create operations %d (%v); want none", goalsBefore, createsBefore, err)
	}
	if n := s.Env.Count(`SELECT count(*) FROM agents WHERE account_id = $1 AND name = 'billing-support'`, s.tn.Account.ID); n != 0 {
		t.Fatalf("agents before the answer = %d, want 0", n)
	}

	s.restartDataPlane(t)

	second := s.connect(t, first.id)
	second.send(t, "Use the standard model.")
	second.waitSaid(t, "Done:", 60*time.Second)
	// The report is posted before the engine records it and marks the run COMPLETED.
	s.waitRunsCompleted(t, 30*time.Second)
	if n := s.Env.Count(`SELECT count(*) FROM agents WHERE account_id = $1 AND name = 'billing-support'`, s.tn.Account.ID); n != 1 {
		t.Fatalf("agents = %d, want 1", n)
	}
	var goals, creates, succeeded, unfinished int
	if err := s.dataAdmin.QueryRow(`SELECT (SELECT count(*) FROM robotelos_goals), (SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'agent.create_draft'), (SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'agent.create_draft' AND state = 'SUCCEEDED'), (SELECT count(*) FROM robotelos_engine_runs WHERE status NOT IN ('COMPLETED'))`).Scan(&goals, &creates, &succeeded, &unfinished); err != nil {
		t.Fatal(err)
	}
	if goals != 1 || creates != 1 || succeeded != 1 || unfinished != 0 {
		t.Fatalf("after the answer: goals %d, create operations %d (succeeded %d), unfinished runs %d; want 1, 1, 1, 0", goals, creates, succeeded, unfinished)
	}
}

// The same answer arrives twice. The first resumes the work; the second is a new request with the same words, which asks for
// the same name again, and the Control API refuses it: the name is taken. There is one agent, and the second run says so
// instead of claiming success.
func TestScenarioBASecondIdenticalAnswerCannotCreateASecondAgent(t *testing.T) {
	s := startAuthoringStack(t)
	cv := s.connect(t, "")
	cv.send(t, "Please create a draft of a billing support agent for me.")
	cv.waitSaid(t, "?", 30*time.Second)
	cv.send(t, "Use the standard model.")
	cv.waitSaid(t, "Done:", 60*time.Second)
	cv.send(t, "Use the standard model.")
	// Wait for the second run to end one way or the other.
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		var open int
		_ = s.dataAdmin.QueryRow(`SELECT count(*) FROM robotelos_engine_runs WHERE status NOT IN ('COMPLETED','FAILED','ABANDONED')`).Scan(&open)
		var runs int
		_ = s.dataAdmin.QueryRow(`SELECT count(*) FROM robotelos_engine_runs`).Scan(&runs)
		if runs >= 2 && open == 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if n := s.Env.Count(`SELECT count(*) FROM agents WHERE account_id = $1 AND name = 'billing-support'`, s.tn.Account.ID); n != 1 {
		t.Fatalf("agents = %d, want exactly 1 after the same answer twice", n)
	}
	if n := s.Env.Count(`SELECT count(*) FROM agent_create_command_receipts WHERE account_id = $1`, s.tn.Account.ID); n != 1 {
		t.Fatalf("receipts = %d, want 1: the refused second create leaves none", n)
	}
}

// Scenario B on the path of the open slots: the plan is adopted at once, the Goal is ACTIVE while the question is open, the task waits for the
// model, and the answer, even after a restart of the data plane, fills the same task of the same Goal. One Goal, one create operation, one agent.
func TestScenarioBTheSameGoalSurvivesTheQuestionAndTheAnswerOnTheOpenSlotPath(t *testing.T) {
	s := startAuthoringStack(t, func(o *authoringOptions) { o.openSlots = true })
	first := s.connect(t, "")
	first.send(t, "Please create a draft of a billing support agent for me.")
	first.waitSaid(t, "?", 30*time.Second)

	var goalID, status string
	var goals, creates, openWaits int
	if err := s.dataAdmin.QueryRow(`SELECT (SELECT count(*) FROM robotelos_goals), coalesce((SELECT goal_id FROM robotelos_goals LIMIT 1), ''), coalesce((SELECT status FROM robotelos_goals LIMIT 1), ''),
		(SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'agent.create_draft'), (SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'INPUT' AND status = 'OPEN')`).Scan(&goals, &goalID, &status, &creates, &openWaits); err != nil {
		t.Fatal(err)
	}
	if goals != 1 || status != "ACTIVE" || creates != 0 || openWaits != 1 {
		t.Fatalf("while the question is open: goals %d (%s), create operations %d, open questions %d; want one ACTIVE goal, no create operation, one open question", goals, status, creates, openWaits)
	}
	if n := s.Env.Count(`SELECT count(*) FROM agents WHERE account_id = $1 AND name = 'billing-support'`, s.tn.Account.ID); n != 0 {
		t.Fatalf("agents before the answer = %d, want 0", n)
	}

	s.restartDataPlane(t)

	second := s.connect(t, first.id)
	second.send(t, "Use the standard model.")
	second.waitSaid(t, "Done:", 60*time.Second)

	var goalAfter, statusAfter string
	var goalsAfter, createsAfter, succeeded, openAfter int
	if err := s.dataAdmin.QueryRow(`SELECT (SELECT count(*) FROM robotelos_goals), coalesce((SELECT goal_id FROM robotelos_goals LIMIT 1), ''), coalesce((SELECT status FROM robotelos_goals LIMIT 1), ''),
		(SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'agent.create_draft'), (SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'agent.create_draft' AND state = 'SUCCEEDED'),
		(SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'INPUT' AND status = 'OPEN')`).Scan(&goalsAfter, &goalAfter, &statusAfter, &createsAfter, &succeeded, &openAfter); err != nil {
		t.Fatal(err)
	}
	if goalsAfter != 1 || goalAfter != goalID {
		t.Fatalf("goals %d, goal %q after the answer; want the same single goal %q", goalsAfter, goalAfter, goalID)
	}
	if createsAfter != 1 || succeeded != 1 || openAfter != 0 {
		t.Fatalf("after the answer: create operations %d (succeeded %d), open questions %d; want 1, 1, 0", createsAfter, succeeded, openAfter)
	}
	if n := s.Env.Count(`SELECT count(*) FROM agents WHERE account_id = $1 AND name = 'billing-support'`, s.tn.Account.ID); n != 1 {
		t.Fatalf("agents = %d, want 1", n)
	}
	t.Logf("the goal %s was %s with the question open and %s after the answer", goalID, status, statusAfter)
}
