//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package configprovider_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/releasestore"
	"github.com/robotelos/robotelos/runtime/controlplane/releases"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/configprovider"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/split"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/platformtest"
)

func TestMain(m *testing.M) { os.Exit(platformtest.Run(m)) }

var ctx = context.Background()

// These tests build the runtime's side only: a data database, the fleet agent's writer, and a provider.
// There is no control plane in them at all, which is the point: admitting a conversation never asks for one.

type rig struct {
	db     *platformtest.DataDB
	writer *releasestore.Writer
	reader *releasestore.Reader
	acct   string
	agent  string
}

func newRig(t *testing.T) rig {
	t.Helper()
	db := platformtest.NewDataDB(t)
	w, err := releasestore.NewWriter(db.Writer)
	if err != nil {
		t.Fatal(err)
	}
	r, err := releasestore.NewReader(db.App)
	if err != nil {
		t.Fatal(err)
	}
	return rig{db: db, writer: w, reader: r, acct: uuid.NewString(), agent: uuid.NewString()}
}

func (r rig) provider(t *testing.T, source split.Admitter) *configprovider.Provider {
	t.Helper()
	router, err := split.NewRouter(source, r.db.App)
	if err != nil {
		t.Fatal(err)
	}
	p, err := configprovider.New(router, configprovider.Sizes{})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// release compiles a real release of the agent with the given instructions.
func (r rig) release(t *testing.T, instructions string) releases.Artifact {
	t.Helper()
	a, err := releases.Compile(releases.Source{
		Agent: releases.AgentInfo{ID: r.agent, Name: "support"}, Version: 1,
		Model:  releases.ModelRef{VersionID: uuid.NewString(), Provider: "openai", Model: "gpt-test", Parameters: map[string]any{"temperature": 0.2}},
		Prompt: &releases.PromptRef{VersionID: uuid.NewString(), Content: instructions},
	})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func (r rig) item(env string, generation int64, a releases.Artifact) fleet.Item {
	return fleet.Item{
		AccountID: r.acct, AgentID: r.agent, Environment: env, Generation: generation, State: "ACTIVE",
		ReleaseID: uuid.NewString(), Digest: a.Digest, SchemaVersion: a.SchemaVersion, Artifact: string(a.Bytes),
	}
}

func candidate(a releases.Artifact, percent int) *releasestore.Candidate {
	return &releasestore.Candidate{ReleaseID: uuid.NewString(), Digest: a.Digest, SchemaVersion: a.SchemaVersion, Artifact: string(a.Bytes), Percent: percent}
}

// echo is a fake model: it answers with the instructions it was given, so a test sees which release ran.
type echo struct{ calls atomic.Int64 }

func (e *echo) Respond(_ context.Context, req configprovider.ModelRequest) (string, error) {
	e.calls.Add(1)
	return req.Instructions + " | " + req.Input, nil
}

func (r rig) admit(t *testing.T, p *configprovider.Provider, conversation string) configprovider.Admission {
	t.Helper()
	adm, err := p.Admit(ctx, r.acct, r.agent, "dev", split.Conversation{ID: conversation})
	if err != nil {
		t.Fatalf("Admit(%s): %v", conversation, err)
	}
	return adm
}

func TestAConversationRunsTheCompiledReleaseItIsPinnedToWithNoControlPlane(t *testing.T) {
	r := newRig(t)
	v1, v2 := r.release(t, "You are the stable agent."), r.release(t, "You are the candidate agent.")
	if err := r.writer.Activate(ctx, r.item("dev", 1, v1), candidate(v2, 100)); err != nil {
		t.Fatal(err)
	}
	p := r.provider(t, r.reader)
	model := &echo{}
	adm := r.admit(t, p, "conv-1")
	reply, err := configprovider.RunTurn(ctx, adm, "hello", model)
	if err != nil {
		t.Fatal(err)
	}
	if reply.Text != "You are the candidate agent. | hello" || reply.Digest != v2.Digest || reply.Variant != split.Candidate {
		t.Fatalf("reply = %+v, want the candidate's instructions, digest and variant", reply)
	}
	if adm.Config.Model.Provider != "openai" || adm.Config.Model.Name != "gpt-test" || adm.Config.AgentName != "support" {
		t.Fatalf("config = %+v", adm.Config)
	}
	// The pointer moves to another stable release and drops the candidate; the conversation keeps its own.
	v3 := r.release(t, "You are the third agent.")
	if err := r.writer.Activate(ctx, r.item("dev", 2, v3), nil); err != nil {
		t.Fatal(err)
	}
	again, _ := configprovider.RunTurn(ctx, r.admit(t, p, "conv-1"), "again", model)
	if again.Digest != v2.Digest {
		t.Fatalf("after the pointer moved the conversation runs %s, want its pinned %s", again.Digest, v2.Digest)
	}
	// Another node, which has never seen the conversation, reads the pin and agrees.
	other := r.provider(t, r.reader)
	if got := r.admit(t, other, "conv-1"); got.Choice.Release.Digest != v2.Digest {
		t.Fatalf("a second node runs %s, want %s", got.Choice.Release.Digest, v2.Digest)
	}
	if fresh, _ := configprovider.RunTurn(ctx, r.admit(t, p, "conv-2"), "x", model); fresh.Digest != v3.Digest || fresh.Variant != split.Stable {
		t.Fatalf("a new conversation runs %+v, want the new stable release", fresh)
	}
}

func TestAParsedReleaseIsKeptByDigestAndAConversationIsRemembered(t *testing.T) {
	r := newRig(t)
	v1 := r.release(t, "You are the stable agent.")
	if err := r.writer.Activate(ctx, r.item("dev", 1, v1), nil); err != nil {
		t.Fatal(err)
	}
	p := r.provider(t, r.reader)
	for i := range 50 {
		r.admit(t, p, fmt.Sprintf("conv-%d", i))
	}
	if n := p.CachedConfigs(); n != 1 {
		t.Fatalf("%d parsed configs for 50 conversations of one release, want 1", n)
	}
	// With the database gone a known conversation still admits: its pin and its release are in memory.
	r.db.App.Close()
	if _, err := p.Admit(ctx, r.acct, r.agent, "dev", split.Conversation{ID: "conv-0"}); err != nil {
		t.Fatalf("a known conversation needs no database: %v", err)
	}
}

func TestACandidateThatDoesNotVerifyNeverTakesTheStableReleaseDown(t *testing.T) {
	r := newRig(t)
	v1, v2 := r.release(t, "stable"), r.release(t, "candidate")
	c := candidate(v2, 100)
	if err := r.writer.Activate(ctx, r.item("dev", 1, v1), c); err != nil {
		t.Fatal(err)
	}
	// Damage the stored candidate behind the database's back (the append-only guard is a trigger).
	for _, q := range []string{
		`ALTER TABLE compiled_releases DISABLE TRIGGER USER`,
		fmt.Sprintf(`UPDATE compiled_releases SET artifact = '{"tampered":true}' WHERE release_id = '%s'`, c.ReleaseID),
		`ALTER TABLE compiled_releases ENABLE TRIGGER USER`,
	} {
		if _, err := r.db.Admin.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	adm, err := r.provider(t, r.reader).Admit(ctx, r.acct, r.agent, "dev", split.Conversation{ID: "conv-1"})
	if err != nil || adm.Choice.Variant != split.Stable || adm.Choice.Release.Digest != v1.Digest {
		t.Fatalf("Admit = %+v, %v, want the stable release serving alone", adm.Choice, err)
	}
}

func TestAReleaseWithANewerSchemaThanTheRuntimeKnowsIsRefused(t *testing.T) {
	r := newRig(t)
	v1 := r.release(t, "stable")
	it := r.item("dev", 1, v1)
	it.SchemaVersion = fleet.SupportedSchemaVersion + 1
	if err := r.writer.Activate(ctx, it, nil); err != nil {
		t.Fatal(err)
	}
	_, err := r.provider(t, r.reader).Admit(ctx, r.acct, r.agent, "dev", split.Conversation{ID: "conv-1"})
	if !errors.Is(err, configprovider.ErrUnsupportedSchema) {
		t.Fatalf("err = %v, want ErrUnsupportedSchema", err)
	}
}

func TestAnAgentThatIsNotActiveAdmitsNoNewConversation(t *testing.T) {
	r := newRig(t)
	_, err := r.provider(t, r.reader).Admit(ctx, r.acct, r.agent, "dev", split.Conversation{ID: "conv-1"})
	if !errors.Is(err, releasestore.ErrNotActive) {
		t.Fatalf("err = %v, want ErrNotActive", err)
	}
}

// The pointer cache reads the database once for many conversations, learns of a change from the database's
// notification, and falls back to its time to live when it is not listening.
func TestThePointerCacheIsToldWhenThePointerMovesAndExpiresWhenNobodyTellsIt(t *testing.T) {
	r := newRig(t)
	v1, v2 := r.release(t, "first"), r.release(t, "second")
	if err := r.writer.Activate(ctx, r.item("dev", 1, v1), nil); err != nil {
		t.Fatal(err)
	}
	cache, err := configprovider.NewPointerCache(r.reader, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	p := r.provider(t, cache)
	for i := range 30 {
		r.admit(t, p, fmt.Sprintf("a-%d", i))
	}
	if n := cache.Reads(); n != 1 {
		t.Fatalf("the pointer was read %d times for 30 conversations, want 1", n)
	}

	// Without notifications a long time to live keeps the old pointer: that is its bound, not a bug.
	if err := r.writer.Activate(ctx, r.item("dev", 2, v2), nil); err != nil {
		t.Fatal(err)
	}
	if got := r.admit(t, p, "b-0"); got.Choice.Release.Digest != v1.Digest {
		t.Fatalf("without a notification the cache must still hold the old pointer, got %s", got.Choice.Release.Digest)
	}

	// With the listener running the change is seen at once.
	lctx, stop := context.WithCancel(ctx)
	t.Cleanup(stop)
	go func() { _ = cache.Listen(lctx, r.db.WriterURL, nil) }()
	time.Sleep(300 * time.Millisecond)                                        // the listener connects and drops what it holds
	if got := r.admit(t, p, "warm"); got.Choice.Release.Digest != v2.Digest { // the cache holds the pointer again
		t.Fatalf("after the listener connected the pointer must be re-read, got %s", got.Choice.Release.Digest)
	}
	v3 := r.release(t, "third")
	if err := r.writer.Activate(ctx, r.item("dev", 3, v3), nil); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for i := 0; ; i++ {
		got := r.admit(t, p, fmt.Sprintf("c-%d", i))
		if got.Choice.Release.Digest == v3.Digest {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the pointer change was not seen within 2 s of its notification (admitted %s)", strings.TrimPrefix(got.Choice.Release.Digest, "sha256:")[:8])
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// The engine's view: a run that names an agent acts for the release its conversation is pinned to.
func TestTheEngineAdmitsARunToThePinnedRelease(t *testing.T) {
	r := newRig(t)
	v1, v2 := r.release(t, "You are the stable agent."), r.release(t, "You are the candidate agent.")
	if err := r.writer.Activate(ctx, r.item("dev", 1, v1), candidate(v2, 100)); err != nil {
		t.Fatal(err)
	}
	admitter := r.provider(t, r.reader).ForEngine("dev")
	got, err := admitter.Admit(ctx, r.acct, r.agent, "conv-1", engine.Origin{})
	if err != nil {
		t.Fatal(err)
	}
	if got.Digest != v2.Digest || got.Variant != "candidate" || got.Instructions != "You are the candidate agent." || got.Provider != "openai" || got.Model != "gpt-test" {
		t.Fatalf("admitted %+v, want the candidate release the conversation was pinned to", got)
	}
	if _, err := admitter.Admit(ctx, r.acct, uuid.NewString(), "conv-1", engine.Origin{}); !errors.Is(err, releasestore.ErrNotActive) {
		t.Fatalf("an agent that is not active: err = %v, want ErrNotActive", err)
	}
}

// Experiment E7: what admitting a conversation costs once the caches are warm, with only the data database to
// ask. A conversation the node has seen costs no database call; a new one costs one insert (its pin). The numbers are
// logged (-v); the known-conversation bound is asserted because it is what every turn after the first pays.
func TestAdmissionLatencyWithTheCachesWarm(t *testing.T) {
	r := newRig(t)
	v1 := r.release(t, "You are the stable agent.")
	if err := r.writer.Activate(ctx, r.item("dev", 1, v1), nil); err != nil {
		t.Fatal(err)
	}
	cache, err := configprovider.NewPointerCache(r.reader, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	p := r.provider(t, cache)
	measure := func(n int, id func(int) string) (p50, p99 time.Duration) {
		d := make([]time.Duration, n)
		for i := range n {
			start := time.Now()
			if _, err := p.Admit(ctx, r.acct, r.agent, "dev", split.Conversation{ID: id(i)}); err != nil {
				t.Fatal(err)
			}
			d[i] = time.Since(start)
		}
		slices.Sort(d)
		return d[n/2], d[n*99/100]
	}
	n50, n99 := measure(1000, func(i int) string { return fmt.Sprintf("new-%d", i) })
	k50, k99 := measure(10000, func(i int) string { return fmt.Sprintf("new-%d", i%1000) })
	t.Logf("a new conversation (one pin insert): p50 %v, p99 %v; a known one: p50 %v, p99 %v; pointer reads: %d", n50, n99, k50, k99, cache.Reads())
	if k99 > 5*time.Millisecond {
		t.Fatalf("a known conversation costs p99 %v, want under 5 ms", k99)
	}
	if cache.Reads() != 1 {
		t.Fatalf("the pointer was read %d times for 11000 admissions, want once", cache.Reads())
	}
}

// A canary that matches a label serves only the conversations that carry it, end to end through the engine's view:
// the labels of the admission are what the rollout's match is evaluated over.
func TestTheEngineAdmitsOnlyConversationsWithTheMatchingLabelToTheCandidate(t *testing.T) {
	r := newRig(t)
	v1, v2 := r.release(t, "You are the stable agent."), r.release(t, "You are the candidate agent.")
	c := candidate(v2, 100)
	c.Match = "tier=beta"
	if err := r.writer.Activate(ctx, r.item("dev", 1, v1), c); err != nil {
		t.Fatal(err)
	}
	admitter := r.provider(t, r.reader).ForEngine("dev")
	for name, tc := range map[string]struct {
		labels map[string]string
		want   string
	}{
		"a beta user":   {map[string]string{"tier": "beta"}, "candidate"},
		"a free user":   {map[string]string{"tier": "free"}, "stable"},
		"no claims":     {nil, "stable"},
		"another claim": {map[string]string{"region": "eu"}, "stable"},
	} {
		got, err := admitter.Admit(ctx, r.acct, r.agent, "conv-"+name, engine.Origin{Labels: tc.labels})
		if err != nil || got.Variant != tc.want {
			t.Errorf("%s: variant %q, err %v; want %s", name, got.Variant, err, tc.want)
		}
	}
}

// The channel and the caller class are what the server knows about how the conversation arrived, and a canary can
// match on them: here only gateway callers on a websocket get the candidate.
func TestTheEngineAdmitsToTheCandidateByChannelAndCallerClass(t *testing.T) {
	r := newRig(t)
	v1, v2 := r.release(t, "You are the stable agent."), r.release(t, "You are the candidate agent.")
	c := candidate(v2, 100)
	c.Match = "robotelos.io/channel=ws,robotelos.io/caller-class=gateway"
	if err := r.writer.Activate(ctx, r.item("dev", 1, v1), c); err != nil {
		t.Fatal(err)
	}
	admitter := r.provider(t, r.reader).ForEngine("dev")
	for name, tc := range map[string]struct {
		origin engine.Origin
		want   string
	}{
		"gateway over ws":   {engine.Origin{Channel: "ws", CallerClass: "gateway"}, "candidate"},
		"direct over ws":    {engine.Origin{Channel: "ws", CallerClass: "direct"}, "stable"},
		"gateway over grpc": {engine.Origin{Channel: "grpc", CallerClass: "gateway"}, "stable"},
		"an unknown origin": {engine.Origin{}, "stable"},
	} {
		got, err := admitter.Admit(ctx, r.acct, r.agent, "conv-"+name, tc.origin)
		if err != nil || got.Variant != tc.want {
			t.Errorf("%s: variant %q, err %v; want %s", name, got.Variant, err, tc.want)
		}
	}
}

// Through the engine's admitter, against the real release store: a personal agent's release runs for its owner's subject
// only. Another subject, or none, is refused, also for a conversation that the owner already started (it is pinned).
func TestAPersonalReleaseRunsForItsOwnerThroughTheEngineAndForNoOneElse(t *testing.T) {
	r := newRig(t)
	v := r.release(t, "You are the personal agent.")
	it := r.item("dev", 1, v)
	it.AllowedPrincipal = "par_owner"
	if err := r.writer.Activate(ctx, it, nil); err != nil {
		t.Fatal(err)
	}
	admitter := r.provider(t, r.reader).ForEngine("dev")

	got, err := admitter.Admit(ctx, r.acct, r.agent, "conv-owner", engine.Origin{Principal: "par_owner"})
	if err != nil {
		t.Fatalf("the owner's run: %v", err)
	}
	if got.Digest != v.Digest {
		t.Fatalf("the owner's run admitted %s, want the personal release", got.Digest)
	}
	for _, subject := range []string{"par_mallory", ""} {
		if _, err := admitter.Admit(ctx, r.acct, r.agent, "conv-owner", engine.Origin{Principal: subject}); !errors.Is(err, configprovider.ErrPrincipalNotAllowed) {
			t.Fatalf("subject %q in the owner's pinned conversation: err = %v, want ErrPrincipalNotAllowed", subject, err)
		}
		if _, err := admitter.Admit(ctx, r.acct, r.agent, "conv-new-"+subject, engine.Origin{Principal: subject}); !errors.Is(err, configprovider.ErrPrincipalNotAllowed) {
			t.Fatalf("subject %q in a new conversation: err = %v, want ErrPrincipalNotAllowed", subject, err)
		}
	}
}

// pinned compiles a real release of the agent that has calendar.busy carried out by a tool of the release (ADR 0058).
func (r rig) pinned(t *testing.T) releases.Artifact {
	t.Helper()
	a, err := releases.Compile(releases.Source{
		Agent: releases.AgentInfo{ID: r.agent, Name: "support"}, Version: 1,
		Spec:  releases.Spec{Strategy: "goal_task"},
		Model: releases.ModelRef{VersionID: uuid.NewString(), Provider: "openai", Model: "gpt-test"},
		Tools: []releases.ToolRef{{
			VersionID: "t1", Definition: map[string]any{"name": "agenda_occupied", "inputSchema": map[string]any{"type": "object"}},
			Server: &releases.ServerRef{ID: "s1", VersionID: "sv1", Name: "agenda", Transport: "streamable_http", AuthType: "none"},
		}},
		Capabilities: []releases.CapabilityRef{{
			Capability: "calendar.busy", ContractVersion: "1", ServerID: "s1", Tool: "agenda_occupied", ToolVersionID: "t1", Access: "read", ReadOnlyHint: true,
			Input:  map[string]string{"from": "start", "to": "end"},
			Output: map[string]string{"busy": "slots", "busy.start": "slots.begins", "busy.end": "slots.ends"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// The engine is handed the pins the compiler froze in the release its conversation is admitted to, in development. In any other
// environment the same release admits no run: nothing there executes its capabilities.
func TestTheEngineIsHandedTheCapabilityPinsOfTheReleaseInDevelopmentOnly(t *testing.T) {
	r := newRig(t)
	a := r.pinned(t)
	if err := r.writer.Activate(ctx, r.item("dev", 1, a), nil); err != nil {
		t.Fatal(err)
	}
	if err := r.writer.Activate(ctx, r.item("prod", 1, a), nil); err != nil {
		t.Fatal(err)
	}
	p := r.provider(t, r.reader)
	got, err := p.ForEngine("dev").Admit(ctx, r.acct, r.agent, "conv-1", engine.Origin{})
	if err != nil {
		t.Fatal(err)
	}
	want := engine.Pin{
		Capability: "calendar.busy", ContractVersion: "1", ServerID: "s1", Tool: "agenda_occupied", Access: "read", ReadOnlyHint: true,
		Input:  map[string]string{"from": "start", "to": "end"},
		Output: map[string]string{"busy": "slots", "busy.start": "slots.begins", "busy.end": "slots.ends"},
	}
	if got.Digest != a.Digest || len(got.Capabilities) != 1 || !reflect.DeepEqual(got.Capabilities[0], want) {
		t.Fatalf("admitted %+v, want the release with its pin %+v", got, want)
	}
	if _, err := p.ForEngine("prod").Admit(ctx, r.acct, r.agent, "conv-2", engine.Origin{}); !errors.Is(err, configprovider.ErrUnsupportedSchema) {
		t.Fatalf("in production: err = %v, want ErrUnsupportedSchema", err)
	}
}
