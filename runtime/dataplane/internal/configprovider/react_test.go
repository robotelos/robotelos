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

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/releasestore"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/configprovider"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/split"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
	"github.com/robotelos/robotelos/runtime/internal/domain/releaseadmit"
)

const reactAgent = "agent-1"

// process is the model the test process runs; reactDoc names the same provider and model.
var process = split.ReactProcess{Provider: "ollama", Model: "m1", Temperature: 0}

// reactDoc is a react release of reactAgent that keeps every rule and runs on the process model.
func reactDoc(t *testing.T, edit func(doc map[string]any)) string {
	t.Helper()
	return reactArtifact(t, func(d map[string]any) {
		d["agent"] = map[string]any{"id": reactAgent, "name": "concierge"}
		d["settings"].(map[string]any)["maxSteps"] = 7
		d["settings"].(map[string]any)["runtimeBehavior"] = map[string]any{"mcpToolExecution": map[string]any{"callTimeoutMs": 4500}}
		d["tools"].([]any)[0].(map[string]any)["definition"].(map[string]any)["description"] = "finds a customer"
		if edit != nil {
			edit(d)
		}
	})
}

func reactProvider(t *testing.T, router configprovider.Router, sizes configprovider.Sizes) *configprovider.Provider {
	t.Helper()
	p, err := configprovider.New(router, sizes, configprovider.WithReact(process))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func admitReact(p *configprovider.Provider, conv string) (engine.Agent, error) {
	return p.ForEngine("dev").Admit(context.Background(), "acct", reactAgent, conv, engine.Origin{})
}

func TestTheReactOptionNeedsAProviderAndAModel(t *testing.T) {
	for _, proc := range []split.ReactProcess{{Model: "m1"}, {Provider: "ollama"}, {}} {
		if _, err := configprovider.New(&countingRouter{}, configprovider.Sizes{}, configprovider.WithReact(proc)); err == nil {
			t.Errorf("a provider with the react option %+v was built", proc)
		}
	}
}

func TestAReactReleaseIsAdmittedAsAReactAgentWhenTheOptionIsOn(t *testing.T) {
	doc := reactDoc(t, nil)
	rel := release(doc)
	p := reactProvider(t, &countingRouter{release: rel}, configprovider.Sizes{})
	agent, err := admitReact(p, "c1")
	if err != nil {
		t.Fatal(err)
	}
	if agent.Strategy != steps.StrategyReact || agent.React == nil || agent.Digest != rel.Digest || agent.Variant != "stable" {
		t.Fatalf("agent = %+v, want a react agent of the release", agent)
	}
	spec := agent.React
	if spec.AgentID != reactAgent || spec.ReleaseDigest != rel.Digest || spec.MaxSteps != 7 || len(spec.Tools) != 1 {
		t.Fatalf("spec = %+v, want the agent id, the release digest, 7 steps and one tool", spec)
	}
	tool := spec.Tools[0]
	if tool.ServerID != "s1" || tool.ServerVersionID != "sv1" || tool.Server != "crm" || tool.Name != "search" || tool.ToolVersionID != "t1" ||
		tool.TimeoutMS != 4500 || tool.Description != "finds a customer" || string(tool.InputSchema) != `{"type":"object"}` ||
		tool.ReadOnly || tool.ForwardsUserToken || tool.NeedsApproval == nil || !*tool.NeedsApproval {
		t.Fatalf("tool = %+v, want the pins of the release, a call that needs approval, never read only", tool)
	}
}

func TestEveryAdmitBuildsItsOwnCopyOfTheSpec(t *testing.T) {
	p := reactProvider(t, &countingRouter{release: release(reactDoc(t, nil))}, configprovider.Sizes{})
	first, err := admitReact(p, "c1")
	if err != nil {
		t.Fatal(err)
	}
	first.React.Tools[0].Name = "changed"
	*first.React.Tools[0].NeedsApproval = false
	first.React.Tools[0].InputSchema[0] = 'x'
	first.React.Tools = nil
	second, err := admitReact(p, "c1")
	if err != nil || len(second.React.Tools) != 1 || second.React.Tools[0].Name != "search" || !*second.React.Tools[0].NeedsApproval || second.React.Tools[0].InputSchema[0] != '{' {
		t.Fatalf("second = %+v, %v, want an untouched spec", second.React, err)
	}
}

func TestATimeoutOfTheCallIsNotTheSameAsTheDefaultOfARelease(t *testing.T) {
	p := reactProvider(t, &countingRouter{release: release(reactDoc(t, func(d map[string]any) { delete(d["settings"].(map[string]any), "runtimeBehavior") }))}, configprovider.Sizes{})
	agent, err := admitReact(p, "c1")
	if err != nil || agent.React.Tools[0].TimeoutMS != 60000 {
		t.Fatalf("agent = %+v, %v, want the default timeout of 60 s", agent.React, err)
	}
}

func TestReactReleasesWithAbsentOrEqualParametersAreAdmitted(t *testing.T) {
	equal := reactDoc(t, func(d map[string]any) {
		d["model"].(map[string]any)["parameters"] = map[string]any{"temperature": 0}
		d["settings"].(map[string]any)["temperature"] = 0
		d["settings"].(map[string]any)["maxOutputTokens"] = nil
	})
	for name, doc := range map[string]string{"absent": reactDoc(t, nil), "equal": equal} {
		p := reactProvider(t, &countingRouter{release: release(doc)}, configprovider.Sizes{})
		if _, err := admitReact(p, "c1"); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// reactRefusals are react releases that can never run, with the reason.
func reactRefusals(t *testing.T) map[string]struct {
	doc  string
	want error
} {
	t.Helper()
	model := func(d map[string]any) map[string]any { return d["model"].(map[string]any) }
	settings := func(d map[string]any) map[string]any { return d["settings"].(map[string]any) }
	type c = struct {
		doc  string
		want error
	}
	return map[string]c{
		"skills":            {reactDoc(t, func(d map[string]any) { d["skills"] = []any{map[string]any{"versionId": "v"}} }), split.ErrReactSkills},
		"a model secretRef": {reactDoc(t, func(d map[string]any) { model(d)["secretRef"] = "secret://very-private" }), split.ErrReactSecretRef},
		"a model address": {reactDoc(t, func(d map[string]any) {
			model(d)["authConfig"] = map[string]any{"baseURL": "http://very-private.example"}
		}), split.ErrReactModelAddress},
		"no model":                 {reactDoc(t, func(d map[string]any) { delete(d, "model") }), releaseadmit.ErrNoModel},
		"an unreadable field":      {reactDoc(t, func(d map[string]any) { d["tools"] = "nope" }), releaseadmit.ErrReactRule},
		"another model provider":   {reactDoc(t, func(d map[string]any) { model(d)["provider"] = "azure" }), split.ErrReactModel},
		"another model name":       {reactDoc(t, func(d map[string]any) { model(d)["model"] = "m2" }), split.ErrReactModel},
		"a model temperature":      {reactDoc(t, func(d map[string]any) { model(d)["parameters"] = map[string]any{"temperature": 0.7} }), split.ErrReactParameters},
		"another model parameter":  {reactDoc(t, func(d map[string]any) { model(d)["parameters"] = map[string]any{"seed": 3} }), releaseadmit.ErrReactRule},
		"a settings temperature":   {reactDoc(t, func(d map[string]any) { settings(d)["temperature"] = 0.7 }), split.ErrReactParameters},
		"a settings output limit":  {reactDoc(t, func(d map[string]any) { settings(d)["maxOutputTokens"] = 256 }), split.ErrReactParameters},
		"a tool without a version": {reactDoc(t, func(d map[string]any) { delete(d["tools"].([]any)[0].(map[string]any), "versionId") }), releaseadmit.ErrReactRule},
	}
}

func TestAReactReleaseThatCanNeverRunIsARefusalForGoodOnEveryCallAndQuotesNothing(t *testing.T) {
	for name, tc := range reactRefusals(t) {
		router := &countingRouter{release: release(tc.doc)}
		p := reactProvider(t, router, configprovider.Sizes{})
		var checks atomic.Int64
		configprovider.SpyOnReactChecks(p, func() { checks.Add(1) }, func() {})
		var first error
		for i := range 3 {
			_, err := p.Admit(context.Background(), "acct", reactAgent, "dev", split.Conversation{ID: "c1"})
			if !errors.Is(err, tc.want) || !errors.Is(err, engine.ErrRefused) || !errors.Is(err, split.ErrReactRefused) || !errors.Is(err, fleet.ErrUnsupportedStrategy) {
				t.Fatalf("%s, call %d: err = %v, want a refusal that is %v", name, i, err, tc.want)
			}
			if i == 0 {
				first = err
			} else if !errors.Is(err, first) || err.Error() != first.Error() {
				t.Errorf("%s, call %d: the cached refusal is a new error", name, i)
			}
			for _, secret := range []string{"very-private", "azure", "m2", "0.7", "r1"} {
				if strings.Contains(err.Error(), secret) {
					t.Errorf("%s: the refusal quotes %q: %v", name, secret, err)
				}
			}
		}
		if checks.Load() != 1 {
			t.Errorf("%s: the react check ran %d times for one digest, want 1", name, checks.Load())
		}
		if _, err := admitReact(p, "c1"); !errors.Is(err, engine.ErrRefused) {
			t.Errorf("%s: the engine view = %v, want engine.ErrRefused", name, err)
		}
	}
}

func TestTheReactCheckAndTheParseDoNotRepeatForADigest(t *testing.T) {
	p := reactProvider(t, &countingRouter{release: release(reactDoc(t, nil))}, configprovider.Sizes{})
	var checked, parsed atomic.Int64
	configprovider.SpyOnReactChecks(p, func() { checked.Add(1) }, func() { parsed.Add(1) })
	for i := range 4 {
		if _, err := admitReact(p, "c"+string(rune('a'+i))); err != nil {
			t.Fatal(err)
		}
	}
	if checked.Load() != 1 || parsed.Load() != 1 || p.CachedVerdicts() != 1 {
		t.Fatalf("checked %d, parsed %d, verdicts %d; want one of each", checked.Load(), parsed.Load(), p.CachedVerdicts())
	}
}

func TestTheVerdictCacheIsBounded(t *testing.T) {
	router := &sequenceRouter{}
	for i := range 3 {
		router.releases = append(router.releases, release(reactDoc(t, func(d map[string]any) { d["agent"].(map[string]any)["name"] = "n" + string(rune('a'+i)) })))
	}
	p := reactProvider(t, router, configprovider.Sizes{Configs: 2})
	for i := range 3 {
		if _, err := admitReact(p, "c"+string(rune('a'+i))); err != nil {
			t.Fatal(err)
		}
	}
	if p.CachedVerdicts() != 2 {
		t.Fatalf("verdicts = %d, want the bound of 2", p.CachedVerdicts())
	}
}

// sequenceRouter hands every new conversation the next release.
type sequenceRouter struct {
	releases []releasestore.Release
	n        int
}

func (s *sequenceRouter) Route(context.Context, string, string, string, split.Conversation) (split.Choice, error) {
	r := s.releases[s.n%len(s.releases)]
	s.n++
	return split.Choice{Release: r, Variant: split.Stable}, nil
}

type erroringRouter struct {
	errs []error
	n    int
	ok   releasestore.Release
}

func (e *erroringRouter) Route(context.Context, string, string, string, split.Conversation) (split.Choice, error) {
	if e.n < len(e.errs) {
		err := e.errs[e.n]
		e.n++
		return split.Choice{}, err
	}
	return split.Choice{Release: e.ok, Variant: split.Stable}, nil
}

func TestATimeoutOrALookupErrorIsRetryableAndNeverCached(t *testing.T) {
	router := &erroringRouter{errs: []error{context.DeadlineExceeded, errors.New("the data database is down")}, ok: release(reactDoc(t, nil))}
	p := reactProvider(t, router, configprovider.Sizes{})
	for i := range 2 {
		_, err := admitReact(p, "c1")
		if err == nil || errors.Is(err, engine.ErrRefused) {
			t.Fatalf("call %d: err = %v, want a retryable error", i, err)
		}
		if i == 0 && !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("the deadline is lost: %v", err)
		}
		if p.CachedVerdicts() != 0 {
			t.Fatalf("call %d: %d verdicts cached after a transient error", i, p.CachedVerdicts())
		}
	}
	if _, err := admitReact(p, "c1"); err != nil {
		t.Fatalf("the third call = %v, want the release admitted once the lookup works", err)
	}
}

func TestARefusalOfTheRouterIsARefusalForGoodAndEveryOtherRouterErrorIsNot(t *testing.T) {
	reason := split.CheckRunnable("react", []byte(reactDoc(t, func(d map[string]any) { d["skills"] = []any{map[string]any{"versionId": "v"}} })))
	p := reactProvider(t, &erroringRouter{errs: []error{reason}}, configprovider.Sizes{})
	if _, err := admitReact(p, "c1"); !errors.Is(err, engine.ErrRefused) || !errors.Is(err, split.ErrReactSkills) {
		t.Fatalf("err = %v, want a refusal for good that keeps its reason", err)
	}
	p = reactProvider(t, &erroringRouter{errs: []error{releasestore.ErrNotActive}}, configprovider.Sizes{})
	if _, err := admitReact(p, "c1"); errors.Is(err, engine.ErrRefused) || !errors.Is(err, releasestore.ErrNotActive) {
		t.Fatalf("err = %v, want ErrNotActive as it is today", err)
	}
}

func TestADigestOrSchemaFailureIsNeitherCachedNorARefusal(t *testing.T) {
	bad := release(reactDoc(t, nil))
	bad.Digest = fleet.ReleaseDigest([]byte("something else"))
	p := reactProvider(t, &countingRouter{release: bad}, configprovider.Sizes{})
	for range 2 {
		_, err := admitReact(p, "c1")
		if !errors.Is(err, releasestore.ErrDigestMismatch) || errors.Is(err, engine.ErrRefused) || p.CachedVerdicts() != 0 {
			t.Fatalf("err = %v, verdicts %d, want an uncached digest mismatch", err, p.CachedVerdicts())
		}
	}
	stale := release(reactDoc(t, nil))
	stale.SchemaVersion = 3
	p = reactProvider(t, &countingRouter{release: stale}, configprovider.Sizes{})
	if _, err := admitReact(p, "c1"); !errors.Is(err, configprovider.ErrUnsupportedSchema) || errors.Is(err, engine.ErrRefused) || p.CachedVerdicts() != 0 {
		t.Fatalf("err = %v, verdicts %d, want an uncached schema failure", err, p.CachedVerdicts())
	}
}

func TestAReleaseOfAnotherAgentIsRefusedForGood(t *testing.T) {
	p := reactProvider(t, &countingRouter{release: release(reactDoc(t, nil))}, configprovider.Sizes{})
	_, err := p.ForEngine("dev").Admit(context.Background(), "acct", "another-agent", "c1", engine.Origin{})
	if !errors.Is(err, engine.ErrRefused) || strings.Contains(err.Error(), reactAgent) || strings.Contains(err.Error(), "another-agent") {
		t.Fatalf("err = %v, want a refusal that names no agent", err)
	}
}

type variantRouter struct{ variant split.Variant }

func (v variantRouter) Route(context.Context, string, string, string, split.Conversation) (split.Choice, error) {
	return split.Choice{Release: release(reactDoc2()), Variant: v.variant}, nil
}

func reactDoc2() string {
	b, _ := json.Marshal(map[string]any{
		"schemaVersion": 4, "agent": map[string]any{"id": reactAgent, "name": "c"}, "settings": map[string]any{"strategy": "react"},
		"model": map[string]any{"provider": "ollama", "model": "m1"}, "skills": []any{},
		"tools": []any{map[string]any{
			"versionId":  "t1",
			"definition": map[string]any{"name": "search", "inputSchema": map[string]any{"type": "object"}},
			"server":     map[string]any{"id": "s1", "versionId": "sv1", "name": "crm", "forwardUserToken": false},
		}},
	})
	return string(b)
}

func TestOnlyAStableOrACandidateReleaseRunsAsAReactAgent(t *testing.T) {
	for _, v := range []split.Variant{split.Stable, split.Candidate} {
		if _, err := admitReact(reactProvider(t, variantRouter{v}, configprovider.Sizes{}), "c1"); err != nil {
			t.Errorf("%s: %v", v, err)
		}
	}
	for _, v := range []split.Variant{"", "preview"} {
		if _, err := admitReact(reactProvider(t, variantRouter{v}, configprovider.Sizes{}), "c1"); !errors.Is(err, engine.ErrRefused) {
			t.Errorf("variant %q: err = %v, want a refusal", v, err)
		}
	}
}

func TestGoalTaskIsUnaffectedByTheReactOption(t *testing.T) {
	// The goal release names a model and a temperature the process does not run: only react releases are held to the process.
	p := reactProvider(t, &countingRouter{release: release(artifactJSON)}, configprovider.Sizes{})
	agent, err := p.ForEngine("dev").Admit(context.Background(), "acct", "agent", "c1", engine.Origin{})
	if err != nil || agent.Strategy != "" || agent.React != nil || agent.Model != "gpt-test" || agent.Parameters["temperature"] != 0.2 {
		t.Fatalf("agent = %+v, %v, want the goal agent as it is without the option", agent, err)
	}
	if p.CachedVerdicts() != 0 || p.CachedConfigs() != 1 {
		t.Fatalf("verdicts %d, configs %d, want the goal config only", p.CachedVerdicts(), p.CachedConfigs())
	}
}

func TestWithTheOptionOffAReactReleaseIsStillNotAdmittedAndNotARefusalForGood(t *testing.T) {
	p, err := configprovider.New(&countingRouter{release: release(reactDoc(t, nil))}, configprovider.Sizes{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = admitReact(p, "c1")
	if !errors.Is(err, configprovider.ErrUnsupportedStrategy) || errors.Is(err, engine.ErrRefused) || p.CachedVerdicts() != 0 {
		t.Fatalf("err = %v, want plain ErrUnsupportedStrategy", err)
	}
}

func TestAReactReleaseOfAnotherSubjectIsStillRefusedBeforeAnyCheck(t *testing.T) {
	rel := release(reactDoc(t, nil))
	rel.AllowedPrincipal = "someone"
	p := reactProvider(t, &countingRouter{release: rel}, configprovider.Sizes{})
	var checks atomic.Int64
	configprovider.SpyOnReactChecks(p, func() { checks.Add(1) }, func() {})
	if _, err := admitReact(p, "c1"); !errors.Is(err, configprovider.ErrPrincipalNotAllowed) || checks.Load() != 0 {
		t.Fatalf("err = %v, checks %d, want ErrPrincipalNotAllowed before the react check", err, checks.Load())
	}
}

// A conversation that follows takes the same choice as a new one: these routers do not tell them apart.
func (s *sequenceRouter) Follow(ctx context.Context, a, g, e string, c split.Conversation) (split.Choice, error) {
	return s.Route(ctx, a, g, e, c)
}

func (e *erroringRouter) Follow(ctx context.Context, a, g, env string, c split.Conversation) (split.Choice, error) {
	return e.Route(ctx, a, g, env, c)
}

func (v variantRouter) Follow(ctx context.Context, a, g, e string, c split.Conversation) (split.Choice, error) {
	return v.Route(ctx, a, g, e, c)
}
