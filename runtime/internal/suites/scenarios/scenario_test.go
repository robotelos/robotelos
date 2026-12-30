//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/transport"
	"github.com/robotelos/robotelos/runtime/dataplane/compose"
	"github.com/robotelos/robotelos/runtime/dataplane/conversations/postgres"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/goalagent"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/terms"
	"github.com/robotelos/robotelos/runtime/internal/obs"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

var alice = server.Principal{ID: "par_alice", Account: "acct_1", Display: "Alice", Via: server.ViaDirect}

// world is the real composition with fake edges.
type world struct {
	t       *testing.T
	ctx     context.Context
	sch     pgtest.Schema
	admin   *sql.DB
	conv    *postgres.Store
	client  *robotelos.Client
	model   *ScriptedModel
	interp  *ScriptedInterpreter
	chooser *ScriptedChooser
	narr    *ScriptedNarrator
	nar     *narrator.Narrator
	rest    *Restaurant
	taxi    *Restaurant
	engBus  store.EphemeralBus
	engPres store.Presence
	policy  *AllowAll
	catalog taskplanner.Catalog // what the engine may plan with; RestaurantCatalog unless a test sets another
	// providers replaces the capability providers of the engine when a test sets it.
	providers map[string]engine.Provider
	// telemetry is where the engine records, when a test looks at it; the zero value records nowhere.
	telemetry obs.Providers
	// approvalTTL is how long an approval waits for the person; zero leaves the default.
	approvalTTL time.Duration
	// inputTTL is how long a question waits for its answer; zero leaves the default.
	inputTTL time.Duration
	// workers is how many runs an engine works on side by side (engine.Config.Workers); zero is one.
	workers int
	// now and zone are the planning clock and time zone of the engine; zero leaves the defaults.
	now  func() time.Time
	zone string
	// live holds real models when the scenario runs against one; nil means the scripted ones.
	live   *compose.Models
	graded bool // the live lane graded the run (live_eval_test.go)
	srv    *server.Server
	agents engine.AgentAdmitter
	agent  *goalagent.Agent
	// afterReport is called after each report of a run is in its conversation, when a test sets it.
	afterReport func(ctx context.Context, account, conversation, eventID string, people []string) error
	// watchJitter is the spread of watch readings of the engines (engine.Config.WatchJitter); zero in every test that does not set it.
	watchJitter time.Duration
	// outside adds what a simulated provider counted itself to the state of a spec, when a profile sets it.
	outside func() map[string]string
	// maxCrashes is the quarantine bound of the engines (engine.Config.MaxCrashes); zero is the default.
	maxCrashes int
	// noThings leaves out what the engines keep of the things that capabilities make (engine.Config.KeepThings).
	noThings bool
	// trustReferences lets the engines store the model's pick of an earlier thing without asking (engine.Config.TrustReferences).
	trustReferences bool
	// terms are what the engines tell the model about the types of things (engine.Config.Terms); nil is the default of the product.
	terms *terms.Graph
}

func newWorld(t *testing.T, modelAnswers ...string) *world {
	t.Helper()
	return newWorldAs(t, alice, modelAnswers...)
}

// newWorldAs is newWorld with the client connected as the given principal.
func newWorldAs(t *testing.T, principal server.Principal, modelAnswers ...string) *world {
	t.Helper()
	return newWorldWith(t, principal, nil, modelAnswers...)
}

// modelSet is the models the agent and the engine use: the scripted ones, or real ones when a live lane gives them.
func (w *world) modelSet() compose.Models {
	if w.live != nil {
		return *w.live
	}
	return compose.Models{Interpreter: w.interp, Narrator: w.narr, Contacts: w.narr, Planner: w.model, Chooser: w.chooser}
}

// newWorldWith is newWorldAs with models of the caller's, for the live lane against a real model.
func newWorldWith(t *testing.T, principal server.Principal, live *compose.Models, modelAnswers ...string) *world {
	t.Helper()
	limit := 60 * time.Second
	switch {
	case liveEval():
		limit = time.Hour // the specs against a real model, with their stretched limits
	case live != nil:
		limit = 5 * time.Minute // a real model takes seconds for each of its calls
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	t.Cleanup(cancel)
	sch := pgtest.NewDatabase(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	w := &world{
		t: t, ctx: ctx, sch: sch, live: live, admin: pgtest.OpenDB(t, sch.Admin, 4),
		model: NewScriptedModel(modelAnswers...), rest: &Restaurant{}, taxi: &Restaurant{}, policy: &AllowAll{}, narr: NewScriptedNarrator(), chooser: NewScriptedChooser(), catalog: RestaurantCatalog(),
		interp: NewScriptedInterpreter().On("Book a table for two at 19:00", InterpretWork),
	}
	watchEngine(t, w.admin) // the engine's invariants hold in every scenario, while it runs and at its end
	w.conv = postgres.New(pgtest.OpenDB(t, sch.App, 20),
		postgres.WithWorkerDB(pgtest.OpenDB(t, sch.Worker, 10)), postgres.WithPollInterval(25*time.Millisecond))
	t.Cleanup(func() { _ = w.conv.Close() })

	agent, nar, err := compose.Agent(compose.AgentConfig{
		Conversations: w.conv, DB: pgtest.OpenDB(t, sch.App, 4), AgentID: "concierge", Environment: "test",
		Models:       w.modelSet(),
		Capabilities: []string{"restaurant.reserve"},
	})
	if err != nil {
		t.Fatal(err)
	}
	w.nar = nar
	w.agent = agent
	// Every world has a database of its own with the same schema name, so this channel is the
	// same in every world. NOTIFY is per database, so one world never hears another
	// (pgtest: TestNewDatabaseClonesDoNotSeeEachOthersNotifications).
	channel := "robotelos_eph_" + strings.ReplaceAll(sch.Name, "-", "_")
	appBus := postgres.NewBus(pgtest.OpenDB(t, sch.App, 4), sch.App, postgres.WithBusChannel(channel))
	t.Cleanup(func() { _ = appBus.Close() })
	engBus := postgres.NewBus(pgtest.OpenDB(t, sch.Engine, 4), "", postgres.WithBusChannel(channel))
	t.Cleanup(func() { _ = engBus.Close() })
	w.engPres = postgres.NewPresence(pgtest.OpenDB(t, sch.Engine, 4))
	w.engBus = engBus
	srv, err := server.New(server.Config{
		Store: w.conv, Workers: 2, TurnPoll: 20 * time.Millisecond, Presence: postgres.NewPresence(pgtest.OpenDB(t, sch.App, 6)), Bus: appBus, PresenceLease: 4 * time.Second,
		Agents: []server.AgentSpec{{ID: "concierge", Version: "1", Display: "Concierge", Agent: agent}, {ID: "waiter", Version: "1", Display: "Waiter", Agent: waiter{agent}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	w.srv = srv
	a, b := transport.Pipe()
	go func() { _ = srv.Serve(ctx, b, principal) }()
	w.client, err = robotelos.FromConn(ctx, a, "scenario", robotelos.WithEphemeral(), robotelos.WithKind("text"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.client.Close() })
	return w
}

// engine returns an engine process. Lease and poll are short so that a "crashed"
// process is replaced within a fraction of a second.
func (w *world) engine(owner string, hooks engine.Hooks) *engine.Engine {
	w.t.Helper()
	providers := map[string]engine.Provider{"restaurant.reserve": w.rest, "taxi.book": w.taxi}
	if w.providers != nil {
		providers = w.providers
	}
	b, err := compose.Engine(compose.EngineConfig{
		DB: pgtest.OpenDB(w.t, w.sch.Engine, 8), Owner: owner, Lease: 300 * time.Millisecond, Poll: 25 * time.Millisecond, AbandonPoll: 25 * time.Millisecond,
		Conversations: w.conv, Models: w.modelSet(),
		Catalog: w.catalog, Policy: w.policy, Hooks: hooks, Agents: w.agents,
		Providers: providers,
		Presence:  w.engPres, Bus: w.engBus, Origin: "engine", ProgressTimeout: 10 * time.Second, Telemetry: w.telemetry, ApprovalTTL: w.approvalTTL, InputTTL: w.inputTTL,
		Now: w.now, Zone: w.zone, AfterReport: w.afterReport, WatchJitter: w.watchJitter, MaxCrashes: w.maxCrashes, Workers: w.workers, KeepThings: !w.noThings, TrustReferences: w.trustReferences, Terms: w.terms,
	})
	if err != nil {
		w.t.Fatal(err)
	}
	w.t.Cleanup(b.Wait)
	// As the engine role does at its start (engine_role.go): the interpreter is shown what this engine offers, not the agent's fallback.
	offerDB := pgtest.OpenDB(w.t, w.sch.Engine, 1)
	err = engine.PublishOffer(w.ctx, offerDB, b.Catalog)
	_ = offerDB.Close() // a world may build many engines: no pool stays open for one statement
	if err != nil {
		w.t.Fatal(err)
	}
	return b.Engine
}

// appDB is a connection as the application role: what the gateway uses to submit a request.
func (w *world) appDB() *sql.DB { return pgtest.OpenDB(w.t, w.sch.App, 2) }

// start runs the engine until the test ends and returns a channel with its result.
func (w *world) start(e *engine.Engine) <-chan error {
	done := make(chan error, 1)
	ctx, cancel := context.WithCancel(w.ctx)
	w.t.Cleanup(cancel)
	go func() { done <- e.Run(ctx) }()
	return done
}

// ask sends text in a new conversation with the concierge and returns what the agent
// said, in order, up to and including the first message containing until.
func (w *world) ask(text, until string) []string {
	w.t.Helper()
	conv, err := w.client.Start(w.ctx, "concierge", "Dinner")
	if err != nil {
		w.t.Fatal(err)
	}
	if err := conv.Send(w.ctx, text); err != nil {
		w.t.Fatal(err)
	}
	var said []string
	for {
		m, err := conv.Next(w.ctx)
		if err != nil {
			w.t.Fatalf("waiting for %q after %v: %v", until, said, err)
		}
		if m.Mine {
			continue
		}
		said = append(said, m.Text)
		if strings.Contains(m.Text, until) {
			return said
		}
	}
}

func (w *world) str(q string, args ...any) string {
	w.t.Helper()
	var s sql.NullString
	if err := w.admin.QueryRow(q, args...).Scan(&s); err != nil {
		w.t.Fatalf("%s: %v", q, err)
	}
	return s.String
}

func (w *world) count(q string, args ...any) int {
	w.t.Helper()
	var n int
	if err := w.admin.QueryRow(q, args...).Scan(&n); err != nil {
		w.t.Fatalf("%s: %v", q, err)
	}
	return n
}

func (w *world) eventually(what string, ok func() bool) {
	w.t.Helper()
	patience := 20 * time.Second
	if w.live != nil {
		patience = 90 * time.Second // a real model needs seconds for each call, and more for its first
	}
	deadline := time.Now().Add(patience)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	w.t.Fatalf("timed out waiting for %s", what)
}

// requireReserved asserts the end state every variant of the scenario must reach.
func (w *world) requireReserved(said []string) {
	w.t.Helper()
	if len(said) < 2 || !strings.Contains(said[0], "On it") || !strings.Contains(said[len(said)-1], "Done: Reserve a table for two at 19:00.") {
		w.t.Fatalf("the agent said %q", said)
	}
	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	if got := w.str(`SELECT status FROM robotelos_goals`); got != "ACHIEVED" {
		w.t.Errorf("goal status %s, want ACHIEVED", got)
	}
	if got := w.str(`SELECT string_agg(type, ',' ORDER BY seq) FROM robotelos_goal_events`); got != "goal.proposed,goal.activated,goal.achieved" {
		w.t.Errorf("goal events %s", got)
	}
	if got := w.str(`SELECT value::text FROM robotelos_facts WHERE key = 'reservation.status'`); got != `"confirmed"` {
		w.t.Errorf("fact reservation.status = %s", got)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE state <> 'SUCCEEDED'`); n != 0 {
		w.t.Errorf("%d operations did not succeed", n)
	}
	if n, _ := w.rest.Counts(); n != 1 {
		w.t.Errorf("%d reservations took effect, want exactly 1", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_conversation_events WHERE event_type = 'robotelos.message' AND event::text LIKE '%Done:%'`); n != 1 {
		w.t.Errorf("the conversation has %d completion messages, want 1", n)
	}
}

// S1: a request becomes a Goal, a plan and one Operation; the capability runs once and
// the Goal is achieved on evidence, and the user is told, all through the real
// protocol server and PostgreSQL.
func TestS1_RequestBecomesAnAchievedGoal(t *testing.T) {
	w := newWorld(t, ReserveProposal)
	w.start(w.engine("engine-1", engine.Hooks{}))

	said := w.ask("Book a table for two at 19:00", "Done:")
	w.requireReserved(said)

	if got := w.model.Calls(); got != 1 {
		t.Errorf("the model was asked %d times, want 1", got)
	}
	if got := strings.Join(w.policy.Asked, ","); !strings.Contains(got, "acct_1:restaurant.reserve") {
		t.Errorf("admission asked %q", got)
	}
	if got := w.str(`SELECT string_agg(op_key || '=' || attempt, ',' ORDER BY op_key) FROM robotelos_engine_operations`); !strings.Contains(got, "m1=1") {
		t.Errorf("operations %s", got)
	}
}

// Crash right after the intent is committed and before anything is sent: another
// process takes over once the lease expires and sends it, exactly once.
func TestS1_CrashAfterIntentCommit(t *testing.T) {
	w := newWorld(t, ReserveProposal)
	var once sync.Once
	crashed := w.start(w.engine("engine-A", engine.Hooks{AfterIntent: func(key string) error {
		if strings.HasPrefix(key, "c/") {
			var err error
			once.Do(func() { err = engine.ErrCrash })
			return err
		}
		return nil
	}}))

	said := make(chan []string, 1)
	go func() { said <- w.ask("Book a table for two at 19:00", "Done:") }()

	select {
	case err := <-crashed:
		if !errors.Is(err, engine.ErrCrash) {
			t.Fatalf("engine A stopped with %v, want the simulated crash", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("engine A never reached the crash point")
	}
	if n, inv := w.rest.Counts(); n != 0 || inv != 0 {
		t.Fatalf("nothing may be sent before the crash: %d reservations, %d calls", n, inv)
	}
	w.start(w.engine("engine-B", engine.Hooks{}))

	w.requireReserved(<-said)
	if _, inv := w.rest.Counts(); inv != 1 {
		t.Errorf("the provider was called %d times, want 1", inv)
	}
	if e := w.count(`SELECT epoch FROM robotelos_engine_runs`); e < 2 {
		t.Errorf("epoch %d: a second process must have taken over", e)
	}
}

// Crash after the provider acted and before the result was recorded: the outcome is
// unknown. The new process asks the provider for evidence instead of sending again.
func TestS1_CrashAfterDispatchResolvedByEvidence(t *testing.T) {
	w := newWorld(t, ReserveProposal)
	w.providers = map[string]engine.Provider{
		"restaurant.reserve": &evidenceRestaurant{Restaurant: w.rest},
		"taxi.book":          w.taxi,
	}
	var once sync.Once
	crashed := w.start(w.engine("engine-A", engine.Hooks{AfterDispatch: func(key string) error {
		if strings.HasPrefix(key, "c/") {
			var err error
			once.Do(func() { err = engine.ErrCrash })
			return err
		}
		return nil
	}}))

	said := make(chan []string, 1)
	go func() { said <- w.ask("Book a table for two at 19:00", "Done:") }()

	if err := <-crashed; !errors.Is(err, engine.ErrCrash) {
		t.Fatalf("engine A stopped with %v", err)
	}
	if n, _ := w.rest.Counts(); n != 1 {
		t.Fatalf("the reservation should have happened before the crash, got %d", n)
	}
	if got := w.str(`SELECT state FROM robotelos_engine_operations WHERE op_key LIKE 'c/%'`); got != "DISPATCHING" {
		t.Fatalf("the operation is %s after the crash, want DISPATCHING (outcome unknown)", got)
	}
	w.start(w.engine("engine-B", engine.Hooks{}))

	w.requireReserved(<-said)
	if _, inv := w.rest.Counts(); inv != 1 {
		t.Errorf("the provider was called %d times, want 1: unknown must be resolved by evidence, not by sending again", inv)
	}
	if a := w.count(`SELECT attempt FROM robotelos_engine_operations WHERE op_key LIKE 'c/%'`); a != 1 {
		t.Errorf("attempt %d, want 1", a)
	}
}

// Crash while the model is being asked: a model call has no effect, so the new
// process asks again and everything else follows.
func TestS1_CrashDuringPlanningAsksTheModelAgain(t *testing.T) {
	w := newWorld(t, ReserveProposal)
	var once sync.Once
	crashed := w.start(w.engine("engine-A", engine.Hooks{AfterDispatch: func(key string) error {
		var err error
		if key == "m1" {
			once.Do(func() { err = engine.ErrCrash })
		}
		return err
	}}))

	said := make(chan []string, 1)
	go func() { said <- w.ask("Book a table for two at 19:00", "Done:") }()
	if err := <-crashed; !errors.Is(err, engine.ErrCrash) {
		t.Fatalf("engine A stopped with %v", err)
	}
	w.start(w.engine("engine-B", engine.Hooks{}))

	w.requireReserved(<-said)
	if got := w.model.Calls(); got != 2 {
		t.Errorf("the model was asked %d times, want 2", got)
	}
}

// S39: the same request submitted twice is one run.
func TestS39_DuplicateSubmissionIsOneRun(t *testing.T) {
	w := newWorld(t, ReserveProposal)
	db := pgtest.OpenDB(t, w.sch.App, 2)
	req := engine.Request{Origin: engine.Origin{Principal: "par_test"}, AccountID: "acct_1", ConversationID: "conv_1", TriggerEventID: "evt_1", AgentID: "concierge", Text: "Book a table"}
	id1, created1, err := engine.Submit(w.ctx, db, req)
	if err != nil {
		t.Fatal(err)
	}
	id2, created2, err := engine.Submit(w.ctx, db, req)
	if err != nil {
		t.Fatal(err)
	}
	if id1 != id2 || !created1 || created2 {
		t.Errorf("first %s created=%v, second %s created=%v", id1, created1, id2, created2)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_runs`); n != 1 {
		t.Errorf("%d runs, want 1", n)
	}
}

// S31: a thank-you creates no run and no Goal. The code holds no word of any language, so the interpreter reads it; the planner is
// never asked.
func TestS31_NoWorkTurnCreatesNothing(t *testing.T) {
	w := newWorld(t, ReserveProposal)
	w.interp.On("Thank you!", `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"ACKNOWLEDGEMENT"}]}`)
	w.start(w.engine("engine-1", engine.Hooks{}))

	said := w.ask("Thank you!", "welcome")
	if len(said) != 1 {
		t.Errorf("the agent said %q", said)
	}
	time.Sleep(200 * time.Millisecond)
	if n := w.count(`SELECT count(*) FROM robotelos_engine_runs`) + w.count(`SELECT count(*) FROM robotelos_goals`); n != 0 {
		t.Errorf("%d runs and goals were created", n)
	}
	if w.model.Calls() != 0 || w.interp.Calls() != 1 {
		t.Errorf("a thank-you is read by the interpreter and never planned: planner asked %d times, interpreter %d times", w.model.Calls(), w.interp.Calls())
	}
}

// A plan the runtime refuses never reaches a capability: the run pauses for a person.
func TestRefusedPlanPausesTheRunAndCallsNothing(t *testing.T) {
	bad := strings.Replace(ReserveProposal, "restaurant.reserve", "restaurant.destroy", 1)
	w := newWorld(t, bad)
	w.start(w.engine("engine-1", engine.Hooks{}))

	conv, err := w.client.Start(w.ctx, "concierge", "Dinner")
	if err != nil {
		t.Fatal(err)
	}
	if err := conv.Send(w.ctx, "Book a table for two at 19:00"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the run to pause", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED'`) == 1
	})
	if reason := w.str(`SELECT pause_reason FROM robotelos_engine_runs`); !strings.Contains(reason, "UNKNOWN_CAPABILITY") {
		t.Errorf("pause reason %q", reason)
	}
	if n, inv := w.rest.Counts(); n != 0 || inv != 0 {
		t.Errorf("a refused plan called a capability: %d, %d", n, inv)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_goals`); n != 0 {
		t.Errorf("a refused plan created %d goals", n)
	}
}

// sendAndWaitForFailedOutcome sends text in a new conversation and waits until the
// protocol server has recorded that the turn failed. It is what the user sees when a
// model is down: a failure, never an invented answer.
func (w *world) sendAndWaitForFailedOutcome(text string) {
	w.t.Helper()
	conv, err := w.client.Start(w.ctx, "concierge", "Dinner")
	if err != nil {
		w.t.Fatal(err)
	}
	if err := conv.Send(w.ctx, text); err != nil {
		w.t.Fatal(err)
	}
	w.eventually("a failed outcome to be written", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_conversation_events WHERE event_type = 'robotelos.outcome' AND event::text LIKE '%failed%'`) == 1
	})
}

// fakeAgents admits every conversation to one release, or refuses it.
type fakeAgents struct {
	// mu guards err and the records: a test may change the answer while engines ask.
	mu    sync.Mutex
	agent engine.Agent
	err   error
	asked []string
	// origins are the origin of each admission, in order.
	origins []engine.Origin
}

func (f *fakeAgents) Admit(_ context.Context, account, agentID, conversation string, origin engine.Origin) (engine.Agent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, account+"/"+agentID)
	f.origins = append(f.origins, origin)
	return f.agent, f.err
}

// setErr changes the answer of every later admission.
func (f *fakeAgents) setErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

// admissions counts the admissions asked so far.
func (f *fakeAgents) admissions() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.asked)
}

func TestARunActsForTheReleaseItsConversationIsAdmittedTo(t *testing.T) {
	w := newWorld(t, ReserveProposal)
	w.agents = &fakeAgents{agent: engine.Agent{Digest: "sha256:abc", Variant: "candidate", Provider: "openai", Model: "gpt-test", Instructions: "You book tables."}}
	w.start(w.engine("engine-1", engine.Hooks{}))

	w.requireReserved(w.ask("Book a table for two at 19:00", "Done:"))

	reqs := w.model.Requests()
	if len(reqs) != 1 || reqs[0].Agent == nil || reqs[0].Agent.Digest != "sha256:abc" || reqs[0].Agent.Instructions != "You book tables." || reqs[0].Agent.Variant != "candidate" {
		t.Fatalf("the planner was asked %+v, want the admitted release's instructions, digest and variant", reqs)
	}
	if got := w.agents.(*fakeAgents).asked; len(got) != 1 || got[0] != "acct_1/concierge" {
		t.Fatalf("admission asked for %v, want the run's account and agent", got)
	}
}

// The claims of the verified identity that started the conversation travel with the run, so the choice of
// release can look at them: the conversation records them, the agent submits them, the engine hands them to the
// admission.
func TestTheClaimsOfTheUserWhoStartedTheConversationReachTheAdmission(t *testing.T) {
	claimed := alice
	claimed.Claims = map[string]string{"tier": "beta"}
	claimed.Channel, claimed.CallerClass = "grpc", "gateway"
	w := newWorldAs(t, claimed, ReserveProposal)
	w.agents = &fakeAgents{agent: engine.Agent{Digest: "sha256:abc", Variant: "candidate"}}
	w.start(w.engine("engine-1", engine.Hooks{}))

	w.requireReserved(w.ask("Book a table for two at 19:00", "Done:"))

	got := w.agents.(*fakeAgents).origins
	if len(got) != 1 || got[0].Labels["tier"] != "beta" || got[0].Channel != "grpc" || got[0].CallerClass != "gateway" {
		t.Fatalf("admission origin = %+v, want the channel, caller class and tier=beta of the user who started the conversation", got)
	}
}

func TestAUserWithoutClaimsIsAdmittedWithoutLabels(t *testing.T) {
	w := newWorld(t, ReserveProposal)
	w.agents = &fakeAgents{agent: engine.Agent{Digest: "sha256:abc"}}
	w.start(w.engine("engine-1", engine.Hooks{}))

	w.requireReserved(w.ask("Book a table for two at 19:00", "Done:"))

	if got := w.agents.(*fakeAgents).origins; len(got) != 1 || len(got[0].Labels) != 0 {
		t.Fatalf("admission origin = %+v, want no labels", got)
	}
}

func TestARunWhoseAgentIsNotAvailableFailsWithoutCallingTheModel(t *testing.T) {
	w := newWorld(t, ReserveProposal)
	w.agents = &fakeAgents{err: errors.New("no active release")}
	w.start(w.engine("engine-1", engine.Hooks{}))

	conv, err := w.client.Start(w.ctx, "concierge", "Dinner")
	if err != nil {
		t.Fatal(err)
	}
	if err := conv.Send(w.ctx, "Book a table for two at 19:00"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the planning operation to fail", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE state = 'FAILED' AND error LIKE '%admit the agent%'`) >= 1
	})
	if w.model.Calls() != 0 {
		t.Fatalf("the model was called %d times for an agent that could not be admitted", w.model.Calls())
	}
}
