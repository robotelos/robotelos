// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package split_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/split"
)

// process is the model the process runs: reactDoc names the same provider and model.
var process = split.ReactProcess{Provider: "ollama", Model: "m1", Temperature: 0}

func reactRouter(t *testing.T, p *fixedPointer, pins split.Pins) *split.Router {
	t.Helper()
	r, err := split.NewRouterWithPins(p, pins, split.WithReact(process))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// processRefusals are react releases that pass every release rule and still do not run on this process.
func processRefusals() map[string]struct {
	artifact string
	want     error
} {
	model := func(d map[string]any) map[string]any { return d["model"].(map[string]any) }
	settings := func(d map[string]any) map[string]any { return d["settings"].(map[string]any) }
	return map[string]struct {
		artifact string
		want     error
	}{
		"another model provider":         {reactDoc(func(d map[string]any) { model(d)["provider"] = "azure" }), split.ErrReactModel},
		"another model name":             {reactDoc(func(d map[string]any) { model(d)["model"] = "m2" }), split.ErrReactModel},
		"a model temperature":            {reactDoc(func(d map[string]any) { model(d)["parameters"] = map[string]any{"temperature": 0.7} }), split.ErrReactParameters},
		"a settings temperature":         {reactDoc(func(d map[string]any) { settings(d)["temperature"] = 0.7 }), split.ErrReactParameters},
		"a settings temperature of text": {reactDoc(func(d map[string]any) { settings(d)["temperature"] = "warm" }), split.ErrReactParameters},
		"settings maxOutputTokens":       {reactDoc(func(d map[string]any) { settings(d)["maxOutputTokens"] = 256 }), split.ErrReactParameters},
	}
}

func TestAReactReleaseThatMatchesTheProcessIsAdmittedAndPinnedForStableAndCandidate(t *testing.T) {
	equal := reactDoc(func(d map[string]any) {
		d["model"].(map[string]any)["parameters"] = map[string]any{"temperature": 0}
		d["settings"].(map[string]any)["temperature"] = 0
		d["settings"].(map[string]any)["maxOutputTokens"] = nil
	})
	for name, artifact := range map[string]string{"absent parameters": reactDoc(nil), "equal parameters": equal} {
		stable := active(-1, "")
		stable.Stable = reactRelease("stable", artifact)
		pins := &memPins{}
		got, err := reactRouter(t, &fixedPointer{active: stable}, pins).Route(context.Background(), acct, agent, "dev", conv("c1"))
		if err != nil || got.Variant != split.Stable || got.Release.ReleaseID != "stable" || pins.puts != 1 {
			t.Errorf("%s, stable: got %+v, %v, puts %d, want the react release pinned", name, got, err, pins.puts)
		}
		cand := active(100, "")
		cand.Candidate.Artifact = artifact
		cand.Candidate.Digest = fleet.ReleaseDigest([]byte(artifact))
		pins = &memPins{}
		got, err = reactRouter(t, &fixedPointer{active: cand}, pins).Route(context.Background(), acct, agent, "dev", conv("c1"))
		if err != nil || got.Variant != split.Candidate || pins.puts != 1 {
			t.Errorf("%s, candidate: got %+v, %v, puts %d, want the react candidate pinned", name, got, err, pins.puts)
		}
	}
}

func TestAPinnedCleanReactReleaseRunsWhenTheOptionIsOnAndIsRefusedWhenItIsOff(t *testing.T) {
	pins := &memPins{pins: map[string]split.Choice{}}
	pins.pins[pins.key(uuid.MustParse(acct), uuid.MustParse(agent), "dev", "c1")] = split.Choice{Variant: split.Stable, Release: reactRelease("pinned", reactDoc(nil))}
	if _, err := reactRouter(t, &fixedPointer{}, pins).Route(context.Background(), acct, agent, "dev", conv("c1")); err != nil {
		t.Fatalf("option on: %v", err)
	}
	_, err := router(t, &fixedPointer{}, pins, nil).Route(context.Background(), acct, agent, "dev", conv("c1"))
	if !errors.Is(err, fleet.ErrUnsupportedStrategy) || !strings.Contains(err.Error(), "not wired for execution") {
		t.Fatalf("option off: err = %v, want not wired for execution", err)
	}
}

func TestAReactReleaseThatDiffersFromTheProcessIsRefusedForGoodInEveryRole(t *testing.T) {
	for name, tc := range processRefusals() {
		stable := active(-1, "")
		stable.Stable = reactRelease("stable", tc.artifact)
		pins := &memPins{}
		_, err := reactRouter(t, &fixedPointer{active: stable}, pins).Route(context.Background(), acct, agent, "dev", conv("c1"))
		if !errors.Is(err, tc.want) || !errors.Is(err, split.ErrReactRefused) || !errors.Is(err, fleet.ErrUnsupportedStrategy) || pins.puts != 0 {
			t.Errorf("%s, stable: err = %v, puts %d, want %v and nothing pinned", name, err, pins.puts, tc.want)
		}

		// A mismatched candidate is never pinned: the conversation gets the stable release.
		a := active(100, "")
		a.Candidate.Artifact = tc.artifact
		a.Candidate.Digest = fleet.ReleaseDigest([]byte(tc.artifact))
		pins = &memPins{}
		got, err := reactRouter(t, &fixedPointer{active: a}, pins).Route(context.Background(), acct, agent, "dev", conv("c1"))
		if err != nil || got.Variant != split.Stable || pins.puts != 1 {
			t.Errorf("%s, candidate: got %+v, %v, puts %d, want the stable release pinned", name, got, err, pins.puts)
		}

		pins = &memPins{pins: map[string]split.Choice{}}
		pins.pins[pins.key(uuid.MustParse(acct), uuid.MustParse(agent), "dev", "c1")] = split.Choice{Variant: split.Stable, Release: reactRelease("pinned", tc.artifact)}
		_, err = reactRouter(t, &fixedPointer{}, pins).Route(context.Background(), acct, agent, "dev", conv("c1"))
		if !errors.Is(err, tc.want) || !errors.Is(err, split.ErrReactRefused) {
			t.Errorf("%s, pinned: err = %v, want %v", name, err, tc.want)
		}
	}
}

func TestTheReleaseRulesStillRefuseWithTheOptionOnAndNoRefusalQuotesTheRelease(t *testing.T) {
	for name, tc := range refusals() {
		err := split.CheckRunnable("react", []byte(tc.artifact))
		_, _, admitErr := split.AdmitReact([]byte(tc.artifact), process)
		if !errors.Is(admitErr, tc.want) || !errors.Is(admitErr, split.ErrReactRefused) || (err == nil) != (admitErr == nil) {
			t.Errorf("%s: AdmitReact = %v, want %v", name, admitErr, tc.want)
		}
	}
	for name, tc := range processRefusals() {
		_, _, err := split.AdmitReact([]byte(tc.artifact), process)
		if err == nil || strings.Contains(err.Error(), "azure") || strings.Contains(err.Error(), "m2") || strings.Contains(err.Error(), "0.7") {
			t.Errorf("%s: err = %v, want a refusal that quotes nothing", name, err)
		}
	}
}

func TestAdmitReactReturnsTheReleaseAndItsCheckedTools(t *testing.T) {
	cfg, checked, err := split.AdmitReact([]byte(reactDoc(nil)), process)
	if err != nil || cfg.Model.Name != "m1" || len(checked.Tools) != 1 || checked.Tools[0].Name != "search" || checked.Tools[0].Server != "crm" {
		t.Fatalf("AdmitReact = %+v, %+v, %v", cfg, checked, err)
	}
}

func TestGoalTaskIsUnaffectedByTheReactOption(t *testing.T) {
	a := active(-1, "")
	a.Stable.Artifact = `{"schemaVersion":4,"settings":{"strategy":"goal_task"},"model":{"provider":"openai","model":"other","parameters":{"temperature":0.9}}}`
	a.Stable.Digest = fleet.ReleaseDigest([]byte(a.Stable.Artifact))
	pins := &memPins{}
	got, err := reactRouter(t, &fixedPointer{active: a}, pins).Route(context.Background(), acct, agent, "dev", conv("c1"))
	if err != nil || got.Variant != split.Stable || pins.puts != 1 {
		t.Fatalf("got %+v, %v, puts %d, want the goal_task release pinned", got, err, pins.puts)
	}
}

func TestTheReactOptionNeedsAProviderAndAModel(t *testing.T) {
	for _, p := range []split.ReactProcess{{Model: "m1"}, {Provider: "ollama"}, {}} {
		if _, err := split.NewRouterWithPins(&fixedPointer{}, &memPins{}, split.WithReact(p)); err == nil {
			t.Errorf("a router with the react option %+v was built", p)
		}
	}
}

