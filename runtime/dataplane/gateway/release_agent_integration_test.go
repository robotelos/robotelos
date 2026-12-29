//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/robotelos/robotelos/faultkit/proxy"
	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/releasestore"
	cpmodels "github.com/robotelos/robotelos/runtime/controlplane/models"
	"github.com/robotelos/robotelos/runtime/controlplane/releases"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/releaseagent"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/split"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/platformtest"
)

// releaseRig is a gateway that serves released agents from a real data database next to the goal agent.
type releaseRig struct {
	g      *Gateway
	data   *platformtest.DataDB
	writer *releasestore.Writer
	log    *releaseLog
	sd     pgtest.Schema
	// dataPx sits between the gateway and the data database when the rig was asked for it, else nil.
	dataPx *proxy.Proxy
}

// releaseUser is a person of the token file.
type releaseUser struct{ token, id, account string }

func newReleaseRig(t *testing.T, users ...releaseUser) releaseRig {
	t.Helper()
	return newReleaseRigOn(t, false, users...)
}

// newReleaseRigOn is newReleaseRig that, with viaProxy, routes the gateway's data pool through a fault proxy.
func newReleaseRigOn(t *testing.T, viaProxy bool, users ...releaseUser) releaseRig {
	t.Helper()
	return newReleaseRigWith(t, nil, viaProxy, users...)
}

// newReleaseRigWith is newReleaseRigOn that lets a test change the configuration before the gateway starts.
func newReleaseRigWith(t *testing.T, mutate func(*Config), viaProxy bool, users ...releaseUser) releaseRig {
	t.Helper()
	// The data database (engine and data chains, as robotelos_data in the charts) is created before the gateway starts:
	// cleanups run last in, first out, so the
	// gateway closes its pool before the database is dropped.
	data := platformtest.NewSharedDataDB(t)
	writer, err := releasestore.NewWriter(data.Writer)
	if err != nil {
		t.Fatal(err)
	}
	var interp, narr atomic.Int64
	log := &releaseLog{}
	ollama := fakeOllamaWithReleases(t, &interp, &narr, log)
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	cfg := config(t, sd)
	addTokens(t, cfg.TokensFile, users)
	cfg.Agent = AgentGoal
	cfg.Environment = "dev"
	cfg.DataDatabaseURL = data.AppURL
	var dataPx *proxy.Proxy
	if viaProxy {
		u, err := url.Parse(data.AppURL)
		if err != nil {
			t.Fatal(err)
		}
		dataPx = proxy.New(t, u.Host)
		u.Host = dataPx.Addr()
		cfg.DataDatabaseURL = u.String()
	}
	cfg.Models = models.Config{OllamaURL: ollama.URL, Interpreter: models.Spec{Name: "fake"}, Narrator: models.Spec{Name: "fake"}}
	if mutate != nil {
		mutate(&cfg)
	}
	g, err := Start(ctx(t), cfg, logger())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = g.Close() })
	return releaseRig{g: g, data: data, writer: writer, log: log, sd: sd, dataPx: dataPx}
}

// addTokens adds users to the token file of config.
func addTokens(t *testing.T, path string, users []releaseUser) {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]map[string]map[string]string
	if err := json.Unmarshal(body, &doc); err != nil {
		t.Fatal(err)
	}
	for _, u := range users {
		doc["tokens"][u.token] = map[string]string{"id": u.id, "account": u.account, "display": u.id}
	}
	if body, err = json.Marshal(doc); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
}

// compileRelease compiles a goal_task release of agentID that runs the fake model with the instructions.
func compileRelease(t *testing.T, agentID, instructions string) releases.Artifact {
	t.Helper()
	return compileReleaseWith(t, agentID, instructions, releases.Spec{})
}

// compileReleaseWith is compileRelease with the behaviour settings spec.
func compileReleaseWith(t *testing.T, agentID, instructions string, spec releases.Spec) releases.Artifact {
	t.Helper()
	return compileReleaseOf(t, agentID, instructions, spec, "ollama")
}

// compileReleaseOf is compileReleaseWith for a model of the provider. Like every release the control plane
// writes, it carries the SecretRef of its model.
func compileReleaseOf(t *testing.T, agentID, instructions string, spec releases.Spec, provider string) releases.Artifact {
	t.Helper()
	versionID := uuid.NewString()
	a, err := releases.Compile(releases.Source{
		Agent: releases.AgentInfo{ID: agentID, Name: "support"}, Version: 1, Spec: spec,
		Model:  releases.ModelRef{VersionID: versionID, Provider: provider, Model: "fake", SecretRef: cpmodels.SecretRefOf(uuid.NewString())},
		Prompt: &releases.PromptRef{VersionID: uuid.NewString(), Content: releaseMarker + " " + instructions},
	})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// activate makes a the active release of the agent of account in dev, at the generation.
func (r releaseRig) activate(t *testing.T, account, agentID string, generation int64, a releases.Artifact) fleet.Item {
	t.Helper()
	item := fleet.Item{
		AccountID: account, AgentID: agentID, Environment: "dev", Generation: generation, State: "ACTIVE",
		ReleaseID: uuid.NewString(), Digest: a.Digest, SchemaVersion: a.SchemaVersion, Artifact: string(a.Bytes),
	}
	if err := r.writer.Activate(ctx(t), item, nil); err != nil {
		t.Fatal(err)
	}
	return item
}

// chat is one person's conversation with an agent.
type chat struct {
	c      *client.Client
	sub    *client.Subscription
	conv   string
	sender string
}

func (r releaseRig) open(t *testing.T, u releaseUser, agentID string) *chat {
	t.Helper()
	c := connect(t, r.g, u.token)
	created, err := c.CreateConversation(ctx(t), protocol.NewID("cmd"), agentID, "Chat")
	if err != nil || created.Disposition != protocol.Accepted {
		t.Fatalf("create: %+v %v", created, err)
	}
	sub, err := c.Subscribe(ctx(t), created.ConversationID, nil)
	if err != nil {
		t.Fatal(err)
	}
	return &chat{c: c, sub: sub, conv: created.ConversationID, sender: u.id}
}

// say sends text and returns the next event of the type that the person did not write.
func (h *chat) say(t *testing.T, text, eventType string) protocol.Event {
	t.Helper()
	if _, err := h.c.SendText(ctx(t), h.conv, protocol.NewID("cmd"), text); err != nil {
		t.Fatal(err)
	}
	for {
		f, err := h.sub.Next(ctx(t))
		if err != nil {
			t.Fatalf("waiting for a %s event: %v", eventType, err)
		}
		if f.Event.Type == eventType && f.Event.Sender != h.sender {
			return f.Event
		}
	}
}

// refusal is the text of the failed outcome the agent answered with.
func refusal(t *testing.T, e protocol.Event) string {
	t.Helper()
	var o protocol.OutcomeContent
	if err := json.Unmarshal(e.Content, &o); err != nil {
		t.Fatal(err)
	}
	if o.Status != "failed" {
		t.Fatalf("outcome status %q, want failed", o.Status)
	}
	var texts []string
	for _, p := range o.Parts {
		if p.Text != nil {
			texts = append(texts, *p.Text)
		}
	}
	return strings.Join(texts, "\n")
}

type pin struct{ digest, account, release string }

// pinOf reads the pin of a conversation as the superuser.
func (r releaseRig) pinOf(t *testing.T, ctx context.Context, conversation string) pin {
	t.Helper()
	var p pin
	err := r.data.Admin.QueryRow(ctx,
		`SELECT digest, account_id::text, release_id::text FROM conversation_releases WHERE conversation_id = $1`, conversation).
		Scan(&p.digest, &p.account, &p.release)
	if err != nil {
		t.Fatalf("read the pin of %s: %v", conversation, err)
	}
	return p
}

// A person chats with a released agent through the gateway: the model is asked with the release's
// instructions, the conversation is pinned to the release, and a later release does not reach it.
func TestAReleasedAgentAnswersChatAndTheConversationStaysOnItsRelease(t *testing.T) {
	account, agentID := uuid.NewString(), uuid.NewString()
	u := releaseUser{"uuid-user-token", "par_uuid_user", account}
	r := newReleaseRig(t, u)
	v1, v2 := compileRelease(t, agentID, "Answer as version one."), compileRelease(t, agentID, "Answer as version two.")
	item1 := r.activate(t, account, agentID, 1, v1)

	first := r.open(t, u, agentID)
	reply := first.say(t, "Hello?", protocol.TypeMessage)
	if !strings.Contains(string(reply.Content), "Hello from the released agent.") {
		t.Fatalf("the reply is not the model's: %s", reply.Content)
	}
	if r.log.Count() != 1 || !strings.Contains(r.log.Latest(), "Answer as version one.") {
		t.Fatalf("the model was asked %d times with %q, want once with the instructions of the release", r.log.Count(), r.log.Latest())
	}
	p := r.pinOf(t, ctx(t), first.conv)
	if p.digest != v1.Digest || p.account != account || p.release != item1.ReleaseID {
		t.Fatalf("pin = %+v, want digest %s account %s release %s", p, v1.Digest, account, item1.ReleaseID)
	}

	item2 := r.activate(t, account, agentID, 2, v2)
	first.say(t, "And now?", protocol.TypeMessage) // waits for the second reply
	if r.log.Count() != 2 || !strings.Contains(r.log.Latest(), "Answer as version one.") {
		t.Fatalf("the pinned conversation was asked %d times with %q, want the old instructions", r.log.Count(), r.log.Latest())
	}

	second := r.open(t, u, agentID)
	second.say(t, "Hello?", protocol.TypeMessage)
	if r.log.Count() != 3 || !strings.Contains(r.log.Latest(), "Answer as version two.") {
		t.Fatalf("the new conversation was asked %d times with %q, want the new instructions", r.log.Count(), r.log.Latest())
	}
	if p := r.pinOf(t, ctx(t), second.conv); p.digest != v2.Digest || p.release != item2.ReleaseID {
		t.Fatalf("pin of the new conversation = %+v, want digest %s release %s", p, v2.Digest, item2.ReleaseID)
	}
}

// A turn the agent cannot serve is answered with a failed outcome that names no internals, and the model
// is not asked.
func TestAReleasedAgentRefusesWhatItCannotServeAndDoesNotAskTheModel(t *testing.T) {
	account, other, agentID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	owner := releaseUser{"owner-token", "par_owner", account}
	stranger := releaseUser{"stranger-token", "par_stranger", other}
	r := newReleaseRig(t, owner, stranger)
	r.activate(t, account, agentID, 1, compileRelease(t, agentID, "Answer."))

	t.Run("an agent that is not deployed for the account", func(t *testing.T) {
		before := r.log.Count()
		got := refusal(t, r.open(t, stranger, agentID).say(t, "Hello?", protocol.TypeOutcome))
		if got != "This agent is not deployed here." {
			t.Fatalf("refusal = %q", got)
		}
		if r.log.Count() != before {
			t.Fatalf("the model was asked %d times for a refused turn", r.log.Count()-before)
		}
	})
	t.Run("a conversation whose account is not a UUID", func(t *testing.T) {
		before := r.log.Count()
		alice := releaseUser{"alice-secret-token", "par_alice", "acct_1"}
		got := refusal(t, r.open(t, alice, agentID).say(t, "Hello?", protocol.TypeOutcome))
		if got != "This conversation has no account this agent can serve." {
			t.Fatalf("refusal = %q", got)
		}
		if r.log.Count() != before {
			t.Fatalf("the model was asked %d times for a refused turn", r.log.Count()-before)
		}
	})
}

// A release whose strategy this deployment cannot run is refused with a failed outcome, and the model is not asked.
func TestAReleasedAgentRefusesAStrategyThisDeploymentCannotRun(t *testing.T) {
	account, agentID := uuid.NewString(), uuid.NewString()
	u := releaseUser{"react-user-token", "par_react_user", account}
	r := newReleaseRig(t, u)
	r.activate(t, account, agentID, 1, compileReleaseWith(t, agentID, "Answer.", releases.Spec{Strategy: "react"}))

	before := r.log.Count()
	got := refusal(t, r.open(t, u, agentID).say(t, "Hello?", protocol.TypeOutcome))
	if got != "This release of the agent cannot run in this deployment." {
		t.Fatalf("refusal = %q", got)
	}
	if r.log.Count() != before {
		t.Fatalf("the model was asked %d times for a refused turn", r.log.Count()-before)
	}
}

// A release of a provider other than ollama with a SecretRef is refused with a failed outcome, and the model is
// not asked, because this deployment reads no credentials.
func TestAReleasedAgentRefusesAProviderThatNeedsACredential(t *testing.T) {
	account, agentID := uuid.NewString(), uuid.NewString()
	u := releaseUser{"azure-user-token", "par_azure_user", account}
	r := newReleaseRig(t, u)
	r.activate(t, account, agentID, 1, compileReleaseOf(t, agentID, "Answer.", releases.Spec{}, "azure"))

	before := r.log.Count()
	got := refusal(t, r.open(t, u, agentID).say(t, "Hello?", protocol.TypeOutcome))
	if got != "The model of this release is not available in this deployment." {
		t.Fatalf("refusal = %q", got)
	}
	if r.log.Count() != before {
		t.Fatalf("the model was asked %d times for a refused turn", r.log.Count()-before)
	}
}

// With the data pool configured the goal agent still answers, and an id that names no agent is refused as an
// unknown target (it is neither the goal agent nor a UUID).
func TestTheGoalAgentStillAnswersWithTheDataPoolConfigured(t *testing.T) {
	account := uuid.NewString()
	u := releaseUser{"concierge-user-token", "par_concierge_user", account}
	r := newReleaseRig(t, u)

	reply := r.open(t, u, GoalAgentID).say(t, "How is your day going?", protocol.TypeMessage)
	if !strings.Contains(string(reply.Content), "Hello from the goal agent.") {
		t.Fatalf("the reply is not the goal agent's: %s", reply.Content)
	}
	if r.log.Count() != 0 {
		t.Fatalf("the release model was asked %d times for the goal agent", r.log.Count())
	}

	rcp, err := connect(t, r.g, u.token).CreateConversation(ctx(t), protocol.NewID("cmd"), "no-such-agent", "Chat")
	if err != nil {
		t.Fatal(err)
	}
	if rcp.Disposition != protocol.Rejected || rcp.Error == nil || rcp.Error.Code != protocol.CodeUnknownTarget {
		t.Fatalf("a name that is no agent: %+v", rcp)
	}
}

// An outage of the data database is retried, not failed: while the path is cut the turn goes back to the queue
// (releases grows, the model is not asked), and when the path is back the person gets the model's reply, never a
// failed outcome.
func TestAnOutageOfTheDataDatabaseIsRetriedNotFailed(t *testing.T) {
	account, agentID := uuid.NewString(), uuid.NewString()
	u := releaseUser{"outage-user-token", "par_outage_user", account}
	r := newReleaseRigOn(t, true, u)
	v1 := compileRelease(t, agentID, "Answer through the outage.")
	r.activate(t, account, agentID, 1, v1)

	// A first conversation proves the path works while it is healthy.
	r.open(t, u, agentID).say(t, "Hello?", protocol.TypeMessage)
	before := r.log.Count()

	admin, err := pgx.Connect(ctx(t), r.sd.Admin) // the turns live in the engine schema, which the superuser sees
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close(context.Background()) })

	// The new conversation is not pinned yet, so Admit must read the data database.
	r.dataPx.Cut(20 * time.Second)
	t.Cleanup(r.dataPx.Heal)
	h := r.open(t, u, agentID)
	if _, err := h.c.SendText(ctx(t), h.conv, protocol.NewID("cmd"), "Anybody there?"); err != nil {
		t.Fatal(err)
	}
	var releasesSeen int
	for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		if err := admin.QueryRow(ctx(t), `SELECT coalesce(max(releases), 0) FROM robotelos_agent_turns WHERE conversation_id = $1`, h.conv).Scan(&releasesSeen); err != nil {
			t.Fatal(err)
		}
		if releasesSeen >= 1 {
			break
		}
		if time.Now().After(deadline) {
			var status string
			var attempts int
			_ = admin.QueryRow(ctx(t), `SELECT status, attempts FROM robotelos_agent_turns WHERE conversation_id = $1`, h.conv).Scan(&status, &attempts)
			t.Fatalf("the turn was never given back to the queue while the data database was cut (status %s, attempts %d)", status, attempts)
		}
	}
	if !r.dataPx.Active() {
		t.Fatal("the cut ended before the turn was given back; the test did not see the outage")
	}
	if r.log.Count() != before {
		t.Fatalf("the model was asked %d times while the data database was cut", r.log.Count()-before)
	}
	if releasesSeen >= 10 {
		t.Fatalf("the turn used %d releases", releasesSeen)
	}

	r.dataPx.Heal()
	for {
		f, err := h.sub.Next(ctx(t))
		if err != nil {
			t.Fatalf("waiting for the reply after the outage: %v", err)
		}
		if f.Event.Sender == h.sender {
			continue
		}
		if f.Event.Type == protocol.TypeOutcome {
			t.Fatalf("the outage failed the turn: %s", f.Event.Content)
		}
		if f.Event.Type == protocol.TypeMessage {
			if !strings.Contains(string(f.Event.Content), "Hello from the released agent.") {
				t.Fatalf("the reply is not the model's: %s", f.Event.Content)
			}
			break
		}
	}
	if p := r.pinOf(t, ctx(t), h.conv); p.digest != v1.Digest {
		t.Fatalf("pin digest = %s, want %s", p.digest, v1.Digest)
	}
	var rows int
	if err := r.data.Admin.QueryRow(ctx(t), `SELECT count(*) FROM conversation_releases WHERE conversation_id = $1`, h.conv).Scan(&rows); err != nil || rows != 1 {
		t.Fatalf("conversation_releases rows = %d (%v), want 1", rows, err)
	}
}

// ADR 0063 decision 1 (robotelos/robotelos#593): the conversation of a personal agent follows the eligible release. A fix
// released while the person talks to their assistant reaches the next turn of the same conversation, and a rollback does
// too, while the conversation's pin stays the record of the release it started on.
func TestAPersonalAssistantMovesToTheNewReleaseAtTheNextTurn(t *testing.T) {
	account, agentID := uuid.NewString(), uuid.NewString()
	u := releaseUser{"personal-user-token", "par_personal_user", account}
	r := newReleaseRigWith(t, func(c *Config) { c.PersonalAgents = []string{agentID} }, false, u)
	v1, v2 := compileRelease(t, agentID, "Answer as version one."), compileRelease(t, agentID, "Answer as version two.")
	item1 := r.activate(t, account, agentID, 1, v1)

	assistant := r.open(t, u, agentID)
	assistant.say(t, "Hello?", protocol.TypeMessage)
	if !strings.Contains(r.log.Latest(), "Answer as version one.") {
		t.Fatalf("the first turn was asked with %q", r.log.Latest())
	}
	r.activate(t, account, agentID, 2, v2)
	assistant.say(t, "And now?", protocol.TypeMessage)
	if r.log.Count() != 2 || !strings.Contains(r.log.Latest(), "Answer as version two.") {
		t.Fatalf("after the fix the assistant was asked %d times with %q, want the new instructions", r.log.Count(), r.log.Latest())
	}
	again := r.open(t, u, agentID) // the person's other device: the same conversation
	if again.conv != assistant.conv {
		t.Fatalf("a second create opened %s, want the assistant's conversation %s", again.conv, assistant.conv)
	}
	rollback := r.activate(t, account, agentID, 3, v1)
	assistant.say(t, "And after the rollback?", protocol.TypeMessage)
	if r.log.Count() != 3 || !strings.Contains(r.log.Latest(), "Answer as version one.") {
		t.Fatalf("after the rollback the assistant was asked %d times with %q", r.log.Count(), r.log.Latest())
	}
	if p := r.pinOf(t, ctx(t), assistant.conv); p.release != item1.ReleaseID {
		t.Fatalf("pin = %+v, want the first release, written once", p)
	}
	// With no release eligible the assistant does not fall back to the one it started on.
	if err := r.writer.Unload(ctx(t), rollback.Key()); err != nil {
		t.Fatal(err)
	}
	before := r.log.Count()
	if got := refusal(t, assistant.say(t, "Still there?", protocol.TypeOutcome)); got != "This agent is not deployed here." {
		t.Fatalf("refusal = %q", got)
	}
	if r.log.Count() != before {
		t.Fatalf("the model was asked %d times with no release eligible", r.log.Count()-before)
	}
}

// ADR 0063 decision 3 (robotelos/robotelos#593): a canary takes whole assistants. The rollout places the person's assistant,
// not the conversation, in a bucket, so a share just above that bucket puts the assistant on the candidate and a share at it
// keeps the assistant on the stable release, at the next turn of the same conversation.
func TestACanaryTakesTheWholeAssistant(t *testing.T) {
	account, agentID := uuid.NewString(), uuid.NewString()
	u := releaseUser{"canary-user-token", "par_canary_user", account}
	r := newReleaseRigWith(t, func(c *Config) { c.PersonalAgents = []string{agentID} }, false, u)
	stable, cand := compileRelease(t, agentID, "Answer as the stable release."), compileRelease(t, agentID, "Answer as the candidate.")
	candID := uuid.NewString()
	bucket := split.Bucket(candID, releaseagent.Cohort("dev", agentID, u.id))
	withShare := func(generation int64, percent int) {
		t.Helper()
		item := fleet.Item{
			AccountID: account, AgentID: agentID, Environment: "dev", Generation: generation, State: "ACTIVE",
			ReleaseID: uuid.NewString(), Digest: stable.Digest, SchemaVersion: stable.SchemaVersion, Artifact: string(stable.Bytes),
		}
		c := &releasestore.Candidate{ReleaseID: candID, Digest: cand.Digest, SchemaVersion: cand.SchemaVersion, Artifact: string(cand.Bytes), Percent: percent}
		if err := r.writer.Activate(ctx(t), item, c); err != nil {
			t.Fatal(err)
		}
	}
	withShare(1, bucket+1)
	assistant := r.open(t, u, agentID)
	assistant.say(t, "Hello?", protocol.TypeMessage)
	if !strings.Contains(r.log.Latest(), "Answer as the candidate.") {
		t.Fatalf("with a share above the assistant's bucket the model was asked with %q", r.log.Latest())
	}
	withShare(2, bucket)
	assistant.say(t, "And now?", protocol.TypeMessage)
	if !strings.Contains(r.log.Latest(), "Answer as the stable release.") {
		t.Fatalf("with a share at the assistant's bucket the model was asked with %q", r.log.Latest())
	}
}
