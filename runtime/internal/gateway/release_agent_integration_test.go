//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/releasestore"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/releases"
	"github.com/robotelos/robotelos/runtime/internal/models"
	"github.com/robotelos/robotelos/runtime/internal/pgtest"
)

// releaseRig is a gateway that serves released agents from a real data database next to the goal agent.
type releaseRig struct {
	g      *Gateway
	data   *platformtest.DataDB
	writer *releasestore.Writer
	log    *releaseLog
}

// releaseUser is a person of the token file.
type releaseUser struct{ token, id, account string }

func newReleaseRig(t *testing.T, users ...releaseUser) releaseRig {
	t.Helper()
	// The data database is created before the gateway starts: cleanups run last in, first out, so the
	// gateway closes its pool before the database is dropped.
	data := platformtest.NewDataDBIn(t, "../../../db/data/migrations")
	writer, err := releasestore.NewWriter(data.Writer)
	if err != nil {
		t.Fatal(err)
	}
	var interp, narr atomic.Int64
	log := &releaseLog{}
	ollama := fakeOllamaWithReleases(t, &interp, &narr, log)
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), migrationsDir)
	cfg := config(t, sd)
	addTokens(t, cfg.TokensFile, users)
	cfg.Agent = AgentGoal
	cfg.Environment = "dev"
	cfg.DataDatabaseURL = data.AppURL
	cfg.Models = models.Config{OllamaURL: ollama.URL, Interpreter: models.Spec{Name: "fake"}, Narrator: models.Spec{Name: "fake"}}
	g, err := Start(ctx(t), cfg, logger())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = g.Close() })
	return releaseRig{g: g, data: data, writer: writer, log: log}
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
	a, err := releases.Compile(releases.Source{
		Agent: releases.AgentInfo{ID: agentID, Name: "support"}, Version: 1,
		Model:  releases.ModelRef{VersionID: uuid.NewString(), Provider: "ollama", Model: "fake"},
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
