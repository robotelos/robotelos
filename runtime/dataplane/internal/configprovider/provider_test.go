// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package configprovider_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/releasestore"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/configprovider"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/split"
	"github.com/robotelos/robotelos/runtime/internal/domain/releaseadmit"
)

const artifactJSON = `{"agent":{"id":"a1","name":"support"},"apiVersion":"robotelos.io/v1","instructions":{"personality":{"content":"warm","versionId":"p2"},"prompt":{"content":"You help.","versionId":"p1"}},"kind":"AgentRelease","model":{"model":"gpt-test","parameters":{"temperature":0.2},"provider":"openai","secretRef":"secret://k","versionId":"m1"},"schemaVersion":4,"settings":{"strategy":"goal_task"},"skills":[],"subAgents":[],"tools":[{"definition":{"name":"search"},"versionId":"t1"}]}`

func release(artifact string) releasestore.Release {
	return releasestore.Release{ReleaseID: "r1", Digest: fleet.ReleaseDigest([]byte(artifact)), SchemaVersion: 4, Artifact: artifact}
}

func TestAReleaseIsParsedIntoTheAgentItDescribes(t *testing.T) {
	cfg, err := configprovider.Parse(release(artifactJSON))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AgentID != "a1" || cfg.AgentName != "support" || cfg.Instructions != "You help." || cfg.Personality != "warm" ||
		cfg.Model.Provider != "openai" || cfg.Model.Name != "gpt-test" || cfg.Model.SecretRef != "secret://k" || cfg.Model.Parameters["temperature"] != 0.2 || len(cfg.Tools) != 1 || cfg.Tools[0].Name != "search" {
		t.Fatalf("config = %+v", cfg)
	}
	if cfg.Strategy != "goal_task" || cfg.Settings["strategy"] != "goal_task" {
		t.Fatalf("strategy = %q/%v, want pinned goal_task", cfg.Strategy, cfg.Settings["strategy"])
	}
}

// A release written before strategies were pinned keeps running, as the Goal strategy it always was: its pinned
// conversations and its stable release do not stop at an upgrade.
func TestAReleaseOfAnEarlierSchemaIsAdmittedAsGoalTask(t *testing.T) {
	earlier := strings.Replace(strings.Replace(artifactJSON, `"schemaVersion":4`, `"schemaVersion":3`, 1), `"strategy":"goal_task"`, `"executionType":"standard"`, 1)
	r := release(earlier)
	r.SchemaVersion = 3
	cfg, err := configprovider.Parse(r)
	if err != nil || cfg.Strategy != "goal_task" || cfg.AgentName != "support" {
		t.Fatalf("Parse = %+v, %v; want the same agent as goal_task", cfg, err)
	}
	p, err := configprovider.New(&countingRouter{release: r}, configprovider.Sizes{})
	if err != nil {
		t.Fatal(err)
	}
	adm, err := p.Admit(context.Background(), "acct", "agent", "dev", split.Conversation{ID: "earlier"})
	if err != nil || adm.Config.Strategy != "goal_task" {
		t.Fatalf("Admit = %+v, %v; want admitted as goal_task", adm, err)
	}
}

func TestAReleaseClaimMustMatchItsArtifactSchema(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*releasestore.Release)
		want   error
	}{
		"release metadata is stale": {func(r *releasestore.Release) { r.SchemaVersion = 3 }, configprovider.ErrUnsupportedSchema},
		"artifact has no pinned strategy": {func(r *releasestore.Release) {
			r.Artifact = strings.Replace(r.Artifact, `"strategy":"goal_task"`, `"strategy":""`, 1)
			r.Digest = fleet.ReleaseDigest([]byte(r.Artifact))
		}, configprovider.ErrUnsupportedStrategy},
	} {
		t.Run(name, func(t *testing.T) {
			r := release(artifactJSON)
			tc.change(&r)
			if _, err := configprovider.Parse(r); !errors.Is(err, tc.want) {
				t.Fatalf("Parse = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestAReleaseThatCannotBeTrustedOrReadIsRefused(t *testing.T) {
	tampered := release(artifactJSON)
	tampered.Artifact += " "
	newerArtifact := strings.Replace(artifactJSON, `"schemaVersion":4`, `"schemaVersion":5`, 1)
	newer := release(newerArtifact)
	newer.SchemaVersion = 5
	for name, tc := range map[string]struct {
		r    releasestore.Release
		want error
	}{
		"text that does not match its digest": {tampered, releasestore.ErrDigestMismatch},
		"a newer schema than the runtime":     {newer, configprovider.ErrUnsupportedSchema},
	} {
		if _, err := configprovider.Parse(tc.r); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tc.want)
		}
	}
	for name, artifact := range map[string]string{"text that is not JSON": `nope`, "a release with no model": `{"schemaVersion":1}`} {
		if _, err := configprovider.Parse(release(artifact)); err == nil {
			t.Errorf("%s was parsed", name)
		}
	}
}

type countingRouter struct {
	calls   atomic.Int64
	release releasestore.Release
	err     error
	// last is the conversation of the latest route.
	last atomic.Pointer[split.Conversation]
	// follows counts the calls of Follow; ordinary makes Route return an ordinary pin whatever the call asks.
	follows  atomic.Int64
	ordinary bool
}

func (c *countingRouter) Route(_ context.Context, _, _, _ string, conv split.Conversation) (split.Choice, error) {
	c.calls.Add(1)
	c.last.Store(&conv)
	follows := conv.Attributes.Follows && !c.ordinary
	return split.Choice{Release: c.release, Variant: split.Stable, Follows: follows}, c.err
}

func (c *countingRouter) Follow(_ context.Context, _, _, _ string, conv split.Conversation) (split.Choice, error) {
	c.follows.Add(1)
	c.last.Store(&conv)
	return split.Choice{Release: c.release, Variant: split.Stable, Follows: true}, c.err
}

// A conversation that follows the eligible release (ADR 0063) is chosen again at every admission; its pin is read once.
// A conversation the router answers with an ordinary pin is kept, even when the call asked to follow (decision 5).
func TestTheProviderChoosesAgainForAConversationThatFollows(t *testing.T) {
	router := &countingRouter{release: release(artifactJSON)}
	p, err := configprovider.New(router, configprovider.Sizes{})
	if err != nil {
		t.Fatal(err)
	}
	follows := split.Conversation{ID: "assistant", Attributes: split.Attributes{Follows: true}}
	for range 3 {
		adm, err := p.Admit(context.Background(), "acct", "agent", "dev", follows)
		if err != nil || !adm.Choice.Follows {
			t.Fatalf("Admit = %+v, %v", adm, err)
		}
	}
	if router.calls.Load() != 1 || router.follows.Load() != 2 || p.CachedConfigs() != 1 {
		t.Fatalf("routed %d times and followed %d times, %d configs cached: want one route, then a choice at every admission",
			router.calls.Load(), router.follows.Load(), p.CachedConfigs())
	}
	ordinary := &countingRouter{release: release(artifactJSON), ordinary: true}
	q, _ := configprovider.New(ordinary, configprovider.Sizes{})
	for range 3 {
		if _, err := q.Admit(context.Background(), "acct", "agent", "dev", follows); err != nil {
			t.Fatal(err)
		}
	}
	if ordinary.calls.Load() != 1 || ordinary.follows.Load() != 0 {
		t.Fatalf("an ordinary pin was routed %d times and followed %d times, want it kept", ordinary.calls.Load(), ordinary.follows.Load())
	}
}

func TestTheProviderRoutesAConversationOnceAndParsesAReleaseOnce(t *testing.T) {
	router := &countingRouter{release: release(artifactJSON)}
	p, err := configprovider.New(router, configprovider.Sizes{Pins: 2, Configs: 2})
	if err != nil {
		t.Fatal(err)
	}
	for range 5 {
		adm, err := p.Admit(context.Background(), "acct", "agent", "dev", split.Conversation{ID: "c1"})
		if err != nil || adm.Config.AgentName != "support" || adm.Config.Strategy != "goal_task" || adm.Choice.Variant != split.Stable {
			t.Fatalf("Admit = %+v, %v", adm, err)
		}
	}
	if router.calls.Load() != 1 || p.CachedConfigs() != 1 {
		t.Fatalf("routed %d times, %d configs cached: want one of each", router.calls.Load(), p.CachedConfigs())
	}
	// The cache is bounded: a third conversation evicts the oldest, which is then routed again.
	for _, id := range []string{"c2", "c3", "c1"} {
		if _, err := p.Admit(context.Background(), "acct", "agent", "dev", split.Conversation{ID: id}); err != nil {
			t.Fatal(err)
		}
	}
	if router.calls.Load() != 4 {
		t.Fatalf("routed %d times, want 4: the oldest pin was evicted and read again", router.calls.Load())
	}
}

func TestAdmissionRefusesReActUntilItsRuntimeIsWired(t *testing.T) {
	reactArtifact := strings.Replace(artifactJSON, `"strategy":"goal_task"`, `"strategy":"react"`, 1)
	router := &countingRouter{release: release(reactArtifact)}
	p, err := configprovider.New(router, configprovider.Sizes{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Admit(context.Background(), "acct", "agent", "dev", split.Conversation{ID: "react-conversation"}); !errors.Is(err, configprovider.ErrUnsupportedStrategy) {
		t.Fatalf("Admit = %v, want ErrUnsupportedStrategy", err)
	}
}

func TestTheProviderReturnsWhyAConversationCannotBeAdmitted(t *testing.T) {
	if _, err := configprovider.New(nil, configprovider.Sizes{}); err == nil {
		t.Fatal("a provider without a router was built")
	}
	boom := errors.New("not active")
	p, _ := configprovider.New(&countingRouter{err: boom}, configprovider.Sizes{})
	if _, err := p.Admit(context.Background(), "a", "b", "dev", split.Conversation{ID: "c"}); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want the router's", err)
	}
	broken := release("nope")
	p, _ = configprovider.New(&countingRouter{release: broken}, configprovider.Sizes{})
	if _, err := p.Admit(context.Background(), "a", "b", "dev", split.Conversation{ID: "c"}); err == nil {
		t.Fatal("a release that cannot be parsed was admitted")
	}
}

type echoModel struct{ got configprovider.ModelRequest }

func (e *echoModel) Respond(_ context.Context, req configprovider.ModelRequest) (string, error) {
	e.got = req
	if req.Input == "fail" {
		return "", errors.New("model down")
	}
	return "ok", nil
}

func TestATurnRunsOnTheModelAndInstructionsOfTheAdmittedRelease(t *testing.T) {
	cfg, _ := configprovider.Parse(release(artifactJSON))
	adm := configprovider.Admission{Choice: split.Choice{Release: release(artifactJSON), Variant: split.Candidate}, Config: cfg}
	m := &echoModel{}
	reply, err := configprovider.RunTurn(context.Background(), adm, "hello", m)
	if err != nil || reply.Text != "ok" || reply.Digest != adm.Choice.Release.Digest || reply.Variant != split.Candidate {
		t.Fatalf("reply = %+v, %v", reply, err)
	}
	if m.got.Provider != "openai" || m.got.Model != "gpt-test" || m.got.Instructions != "You help." || m.got.Personality != "warm" || m.got.SecretRef != "secret://k" || m.got.Input != "hello" {
		t.Fatalf("the model was asked %+v", m.got)
	}
	if _, err := configprovider.RunTurn(context.Background(), adm, "fail", m); err == nil {
		t.Error("a model failure was swallowed")
	}
	if _, err := configprovider.RunTurn(context.Background(), adm, "x", nil); err == nil {
		t.Error("a turn without a model ran")
	}
}

type fakeSource struct {
	reads  atomic.Int64
	digest atomic.Value
	err    error
}

func (f *fakeSource) AdmitSplit(context.Context, string, string, string) (releasestore.Active, error) {
	f.reads.Add(1)
	if f.err != nil {
		return releasestore.Active{}, f.err
	}
	d, _ := f.digest.Load().(string)
	return releasestore.Active{Stable: releasestore.Release{Digest: d}}, nil
}

func TestThePointerCacheReadsOnceUntilItIsToldOrItExpires(t *testing.T) {
	src := &fakeSource{}
	src.digest.Store("d1")
	cache, err := configprovider.NewPointerCache(src, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	read := func() string {
		a, err := cache.AdmitSplit(context.Background(), "acct", "agent", "dev")
		if err != nil {
			t.Fatal(err)
		}
		return a.Stable.Digest
	}
	for range 10 {
		if read() != "d1" {
			t.Fatal("wrong pointer")
		}
	}
	if cache.Reads() != 1 {
		t.Fatalf("%d reads for ten admissions, want 1", cache.Reads())
	}
	src.digest.Store("d2")
	if read() != "d1" {
		t.Fatal("the cache must hold the pointer until it is told")
	}
	cache.Invalidate("acct/agent/dev")
	if read() != "d2" || cache.Reads() != 2 {
		t.Fatalf("after Invalidate the pointer must be read again (reads %d)", cache.Reads())
	}
	// Another key is not touched by it.
	cache.Invalidate("acct/other/dev")
	if cache.Reads() != 2 {
		t.Fatal("an unrelated invalidation read the source")
	}
	// A short time to live bounds how stale it can be.
	short, _ := configprovider.NewPointerCache(src, 20*time.Millisecond)
	if _, err := short.AdmitSplit(context.Background(), "a", "b", "dev"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(40 * time.Millisecond)
	if _, err := short.AdmitSplit(context.Background(), "a", "b", "dev"); err != nil || short.Reads() != 2 {
		t.Fatalf("an expired entry must be read again (reads %d, err %v)", short.Reads(), err)
	}
}

func TestThePointerCacheNeverKeepsAFailureAndRefusesNonsense(t *testing.T) {
	if _, err := configprovider.NewPointerCache(nil, time.Second); err == nil {
		t.Error("a cache without a source was built")
	}
	if _, err := configprovider.NewPointerCache(&fakeSource{}, 0); err == nil {
		t.Error("a cache without a time to live was built")
	}
	src := &fakeSource{err: releasestore.ErrNotActive}
	cache, _ := configprovider.NewPointerCache(src, time.Hour)
	for range 3 {
		if _, err := cache.AdmitSplit(context.Background(), "a", "b", "dev"); !errors.Is(err, releasestore.ErrNotActive) {
			t.Fatalf("err = %v", err)
		}
	}
	if src.reads.Load() != 3 {
		t.Fatalf("a failure was cached: %d reads for 3 calls", src.reads.Load())
	}
}

func TestTheEngineLearnsHowLongTheAgentsQuestionsStayOpen(t *testing.T) {
	limited := strings.Replace(artifactJSON, `"settings":{`, `"settings":{"runtimeBehavior":{"questions":{"maxOpenSeconds":7200}},`, 1)
	if limited == artifactJSON {
		t.Fatal("the artifact has no settings to put the limit in")
	}
	p, _ := configprovider.New(&countingRouter{release: release(limited)}, configprovider.Sizes{})
	agent, err := p.ForEngine("dev").Admit(context.Background(), "acct", "agent", "conv", engine.Origin{})
	if err != nil || agent.QuestionLimit != 2*time.Hour {
		t.Fatalf("limit = %v, %v", agent.QuestionLimit, err)
	}
}

func TestTheEngineViewOfTheProviderCarriesTheReleaseToTheRun(t *testing.T) {
	p, _ := configprovider.New(&countingRouter{release: release(artifactJSON)}, configprovider.Sizes{})
	agent, err := p.ForEngine("dev").Admit(context.Background(), "acct", "agent", "conv", engine.Origin{})
	if err != nil || agent.Instructions != "You help." || agent.Model != "gpt-test" || agent.Variant != "stable" || agent.Digest == "" || agent.Personality != "warm" {
		t.Fatalf("agent = %+v, %v", agent, err)
	}
	broken, _ := configprovider.New(&countingRouter{err: errors.New("no")}, configprovider.Sizes{})
	if _, err := broken.ForEngine("dev").Admit(context.Background(), "a", "b", "c", engine.Origin{}); err == nil {
		t.Fatal("an admission failure was swallowed")
	}
}

func TestTheEngineViewHandsTheLabelsOfTheConversationToTheRouter(t *testing.T) {
	router := &countingRouter{release: release(artifactJSON)}
	p, _ := configprovider.New(router, configprovider.Sizes{})
	if _, err := p.ForEngine("dev").Admit(context.Background(), "acct", "agent", "conv-7", engine.Origin{Channel: "grpc", CallerClass: "gateway", Labels: map[string]string{"tier": "beta"}}); err != nil {
		t.Fatal(err)
	}
	got := router.last.Load()
	if got == nil || got.ID != "conv-7" || got.Attributes.Labels["tier"] != "beta" || got.Attributes.Channel != "grpc" || got.Attributes.CallerClass != "gateway" {
		t.Fatalf("the router was asked about %+v, want conv-7 over grpc as a gateway caller with tier=beta", got)
	}
}

func TestTheEngineViewDropsClaimsThatCannotBeLabelsInsteadOfFailingTheConversation(t *testing.T) {
	router := &countingRouter{release: release(artifactJSON)}
	p, _ := configprovider.New(router, configprovider.Sizes{})
	labels := map[string]string{"tier": "beta", "email": "a b@example.com", "robotelos.io/channel": "preview", "bad key!": "x"}
	if _, err := p.ForEngine("dev").Admit(context.Background(), "acct", "agent", "conv-8", engine.Origin{Labels: labels}); err != nil {
		t.Fatal(err)
	}
	got := router.last.Load().Attributes.Labels
	if len(got) != 1 || got["tier"] != "beta" {
		t.Fatalf("labels = %v, want only tier=beta", got)
	}
}

// reactArtifact is a react release that keeps every run-time rule; edit changes it before it is encoded.
func reactArtifact(t *testing.T, edit func(doc map[string]any)) string {
	t.Helper()
	doc := map[string]any{
		"schemaVersion": 4,
		"settings":      map[string]any{"strategy": "react"},
		"model":         map[string]any{"provider": "ollama", "model": "m1"},
		"tools": []any{map[string]any{
			"versionId":  "t1",
			"definition": map[string]any{"name": "search", "inputSchema": map[string]any{"type": "object"}},
			"server":     map[string]any{"id": "s1", "versionId": "sv1", "name": "crm", "forwardUserToken": false},
		}},
		"skills": []any{},
	}
	if edit != nil {
		edit(doc)
	}
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAdmitRefusesAReactReleaseThatBreaksARunTimeRuleBeforeCachingItAndOnEveryLaterCall(t *testing.T) {
	model := func(d map[string]any) map[string]any { return d["model"].(map[string]any) }
	for name, tc := range map[string]struct {
		edit func(d map[string]any)
		want error
	}{
		"skills":            {func(d map[string]any) { d["skills"] = []any{map[string]any{"versionId": "v"}} }, split.ErrReactSkills},
		"a model secretRef": {func(d map[string]any) { model(d)["secretRef"] = "secret://k" }, split.ErrReactSecretRef},
		"forwardUserToken": {func(d map[string]any) {
			d["tools"].([]any)[0].(map[string]any)["server"].(map[string]any)["forwardUserToken"] = true
		}, split.ErrReactForwardUserToken},
		"a model address":     {func(d map[string]any) { model(d)["authConfig"] = map[string]any{"baseURL": "http://llm.example"} }, split.ErrReactModelAddress},
		"no model":            {func(d map[string]any) { delete(d, "model") }, releaseadmit.ErrNoModel},
		"an unreadable field": {func(d map[string]any) { d["tools"] = "nope" }, releaseadmit.ErrReactRule},
	} {
		router := &countingRouter{release: release(reactArtifact(t, tc.edit))}
		p, err := configprovider.New(router, configprovider.Sizes{Pins: 2, Configs: 2})
		if err != nil {
			t.Fatal(err)
		}
		// The second call finds the pin in the cache and must refuse again.
		for i := range 2 {
			_, err := p.Admit(context.Background(), "acct", "agent", "dev", split.Conversation{ID: "c1"})
			if !errors.Is(err, tc.want) || !errors.Is(err, split.ErrReactRefused) || !errors.Is(err, configprovider.ErrUnsupportedStrategy) {
				t.Errorf("%s, call %d: err = %v, want %v", name, i, err, tc.want)
			}
		}
		if router.calls.Load() != 1 || p.CachedConfigs() != 0 {
			t.Errorf("%s: routed %d times, %d configs cached; want the pin cached once and no config", name, router.calls.Load(), p.CachedConfigs())
		}
	}
}

func TestAdmitKeepsACleanReactReleaseAtTheClosedGate(t *testing.T) {
	p, err := configprovider.New(&countingRouter{release: release(reactArtifact(t, nil))}, configprovider.Sizes{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.Admit(context.Background(), "acct", "agent", "dev", split.Conversation{ID: "c1"})
	if !errors.Is(err, configprovider.ErrUnsupportedStrategy) || errors.Is(err, split.ErrReactRefused) || p.CachedConfigs() != 0 {
		t.Fatalf("Admit = %v (cached %d), want plain ErrUnsupportedStrategy", err, p.CachedConfigs())
	}
}

func TestRunTurnStillRefusesReact(t *testing.T) {
	cfg := configprovider.Config{Strategy: "react", Model: configprovider.Model{Provider: "ollama", Name: "m1"}}
	adm := configprovider.Admission{Choice: split.Choice{Release: release(reactArtifact(t, nil))}, Config: cfg}
	m := &echoModel{}
	if _, err := configprovider.RunTurn(context.Background(), adm, "hello", m); !errors.Is(err, configprovider.ErrUnsupportedStrategy) {
		t.Fatalf("RunTurn = %v, want ErrUnsupportedStrategy", err)
	}
	if m.got.Input != "" {
		t.Fatalf("the model was called with %+v", m.got)
	}
}
