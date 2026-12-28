// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package split_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/releasestore"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/split"
	"github.com/robotelos/robotelos/runtime/internal/domain/releaseadmit"
)

// reactDoc is a react release that keeps every rule; edit changes it before it is encoded.
func reactDoc(edit func(doc map[string]any)) string {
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
		panic(err)
	}
	return string(b)
}

const (
	secretRefValue = "secret://very-private-ref"
	baseURLValue   = "http://very-private-host.example:11434"
)

// refusals are the react releases the data plane refuses at run time, each with the rule that refuses it.
func refusals() map[string]struct {
	artifact string
	want     error
} {
	model := func(doc map[string]any) map[string]any { return doc["model"].(map[string]any) }
	tools := func(doc map[string]any) map[string]any { return doc["tools"].([]any)[0].(map[string]any) }
	return map[string]struct {
		artifact string
		want     error
	}{
		"skills": {reactDoc(func(d map[string]any) {
			d["skills"] = []any{map[string]any{"versionId": "v", "metadata": map[string]any{"name": "triage"}}}
		}), split.ErrReactSkills},
		"a model secretRef":                {reactDoc(func(d map[string]any) { model(d)["secretRef"] = secretRefValue }), split.ErrReactSecretRef},
		"forwardUserToken":                 {reactDoc(func(d map[string]any) { tools(d)["server"].(map[string]any)["forwardUserToken"] = true }), split.ErrReactForwardUserToken},
		"a model address":                  {reactDoc(func(d map[string]any) { model(d)["authConfig"] = map[string]any{"baseURL": baseURLValue} }), split.ErrReactModelAddress},
		"a bad model addr":                 {reactDoc(func(d map[string]any) { model(d)["authConfig"] = map[string]any{"baseURL": ""} }), releaseadmit.ErrModelAddress},
		"no model":                         {reactDoc(func(d map[string]any) { delete(d, "model") }), releaseadmit.ErrNoModel},
		"an unreadable field":              {reactDoc(func(d map[string]any) { d["tools"] = "nope" }), releaseadmit.ErrReactRule},
		"a document that is not an object": {reactDoc(func(d map[string]any) { d["model"] = "nope" }), releaseadmit.ErrReadRelease},
		"a check rule":                     {reactDoc(func(d map[string]any) { tools(d)["definition"].(map[string]any)["name"] = "fetch_skill" }), releaseadmit.ErrReactRule},
	}
}

func TestCheckRunnableRefusesEveryReactRuleWithItsOwnErrorAndNeverQuotesTheRelease(t *testing.T) {
	for name, tc := range refusals() {
		err := split.CheckRunnable("react", []byte(tc.artifact))
		if !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tc.want)
		}
		if !errors.Is(err, split.ErrReactRefused) || !errors.Is(err, fleet.ErrUnsupportedStrategy) {
			t.Errorf("%s: err = %v, want ErrReactRefused and ErrUnsupportedStrategy", name, err)
		}
		if err != nil && (strings.Contains(err.Error(), secretRefValue) || strings.Contains(err.Error(), "very-private-host")) {
			t.Errorf("%s: the error quotes the release: %v", name, err)
		}
	}
}

func TestCheckRunnableKeepsACleanReactReleaseAtTheClosedGate(t *testing.T) {
	err := split.CheckRunnable("react", []byte(reactDoc(nil)))
	if !errors.Is(err, fleet.ErrUnsupportedStrategy) || !strings.Contains(err.Error(), "not wired for execution") {
		t.Fatalf("err = %v, want ErrUnsupportedStrategy: not wired for execution", err)
	}
	if errors.Is(err, split.ErrReactRefused) {
		t.Fatalf("a clean react release is refused by a rule: %v", err)
	}
	if err := split.CheckRunnable("goal_task", []byte(`{}`)); err != nil {
		t.Fatalf("goal_task = %v", err)
	}
	if err := split.CheckRunnable("other", []byte(`{}`)); !errors.Is(err, fleet.ErrUnsupportedStrategy) {
		t.Fatalf("other = %v", err)
	}
}

func reactRelease(id, artifact string) releasestore.Release {
	return releasestore.Release{ReleaseID: id, Digest: fleet.ReleaseDigest([]byte(artifact)), SchemaVersion: fleet.SupportedSchemaVersion, Artifact: artifact}
}

func TestARefusedReactStableReleaseIsNeverPinned(t *testing.T) {
	for name, tc := range refusals() {
		a := active(-1, "")
		a.Stable = reactRelease("stable", tc.artifact)
		pins := &memPins{}
		_, err := router(t, &fixedPointer{active: a}, pins, nil).Route(context.Background(), acct, agent, "dev", conv("c1"))
		if !errors.Is(err, tc.want) || !errors.Is(err, split.ErrReactRefused) {
			t.Errorf("%s: err = %v, want %v", name, err, tc.want)
		}
		if pins.puts != 0 {
			t.Errorf("%s: %d pins were written for a refused release", name, pins.puts)
		}
	}
}

func TestARefusedReactCandidateFallsBackToTheStableRelease(t *testing.T) {
	for name, tc := range refusals() {
		a := active(100, "")
		a.Candidate.Artifact = tc.artifact
		a.Candidate.Digest = fleet.ReleaseDigest([]byte(tc.artifact))
		pins := &memPins{}
		got, err := router(t, &fixedPointer{active: a}, pins, nil).Route(context.Background(), acct, agent, "dev", conv("c1"))
		if err != nil || got.Variant != split.Stable || got.Release.ReleaseID != "stable" || pins.puts != 1 {
			t.Errorf("%s: got %+v, %v, puts %d, want the stable release pinned", name, got, err, pins.puts)
		}
	}
}

func TestAPinnedReactReleaseThatBreaksARuleIsRefused(t *testing.T) {
	for name, tc := range refusals() {
		pins := &memPins{pins: map[string]split.Choice{}}
		pins.pins[pins.key(uuid.MustParse(acct), uuid.MustParse(agent), "dev", "c1")] = split.Choice{Variant: split.Stable, Release: reactRelease("pinned", tc.artifact)}
		_, err := router(t, &fixedPointer{}, pins, nil).Route(context.Background(), acct, agent, "dev", conv("c1"))
		if !errors.Is(err, tc.want) || !errors.Is(err, split.ErrReactRefused) {
			t.Errorf("%s: err = %v, want %v", name, err, tc.want)
		}
	}
}
