// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package releases_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/releases"
)

func agentDoc(t *testing.T, a releases.Artifact) map[string]any {
	t.Helper()
	var doc struct {
		Agent map[string]any `json:"agent"`
	}
	if err := json.Unmarshal(a.Bytes, &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Agent
}

// An agent that is not public compiles exactly as before: the same bytes and the same digest, so no
// existing release, pointer or pin changes because visibility exists.
func TestAnInternalAgentCompilesToTheSameDigestAsOneWithoutVisibility(t *testing.T) {
	base := mustCompile(t, baseSource())
	for _, v := range []string{"", "internal"} {
		src := baseSource()
		src.Agent.Visibility = v
		src.Agent.Description = "described but not public"
		if got := mustCompile(t, src); got.Digest != base.Digest {
			t.Errorf("visibility %q changed the digest", v)
		}
	}
}

func TestAPublicAgentCarriesItsVisibilityAndDescription(t *testing.T) {
	src := baseSource()
	src.Agent.Visibility = "public"
	src.Agent.Description = "Extracts invoice fields."
	a := mustCompile(t, src)
	doc := agentDoc(t, a)
	if doc["visibility"] != "public" || doc["description"] != "Extracts invoice fields." {
		t.Errorf("agent document: %v", doc)
	}
	if a.Digest == mustCompile(t, baseSource()).Digest {
		t.Error("making an agent public must produce a different release")
	}
}

func TestAPublicAgentWithoutADescriptionOmitsIt(t *testing.T) {
	src := baseSource()
	src.Agent.Visibility = "public"
	if _, has := agentDoc(t, mustCompile(t, src))["description"]; has {
		t.Error("an empty description must not be written")
	}
}

func TestChangingTheDescriptionOfAPublicAgentChangesTheDigest(t *testing.T) {
	a, b := baseSource(), baseSource()
	a.Agent.Visibility, b.Agent.Visibility = "public", "public"
	a.Agent.Description, b.Agent.Description = "one", "two"
	if mustCompile(t, a).Digest == mustCompile(t, b).Digest {
		t.Error("the description is part of the card, so part of the release")
	}
}

func TestAnUnknownVisibilityIsRefused(t *testing.T) {
	for _, v := range []string{"Public", "private", "world", " public"} {
		src := baseSource()
		src.Agent.Visibility = v
		if _, err := releases.Compile(src); !errors.Is(err, releases.ErrInvalidSource) {
			t.Errorf("visibility %q: %v", v, err)
		}
	}
}

func TestAgentDocMatchesTellsWhetherAReleaseStillStatesTheAgentAsItIs(t *testing.T) {
	cases := []struct {
		name    string
		release releases.AgentInfo // what was released
		now     releases.AgentInfo // what the agent is now
		want    bool
	}{
		{"unchanged internal", releases.AgentInfo{ID: "a", Name: "n"}, releases.AgentInfo{ID: "a", Name: "n", Visibility: "internal"}, true},
		{"description of an internal agent is not in the release", releases.AgentInfo{ID: "a", Name: "n"}, releases.AgentInfo{ID: "a", Name: "n", Description: "new"}, true},
		{"unchanged public", releases.AgentInfo{ID: "a", Name: "n", Visibility: "public", Description: "d"}, releases.AgentInfo{ID: "a", Name: "n", Visibility: "public", Description: "d"}, true},
		{"made public", releases.AgentInfo{ID: "a", Name: "n"}, releases.AgentInfo{ID: "a", Name: "n", Visibility: "public"}, false},
		{"withdrawn", releases.AgentInfo{ID: "a", Name: "n", Visibility: "public"}, releases.AgentInfo{ID: "a", Name: "n", Visibility: "internal"}, false},
		{"description of a public agent", releases.AgentInfo{ID: "a", Name: "n", Visibility: "public", Description: "d"}, releases.AgentInfo{ID: "a", Name: "n", Visibility: "public", Description: "e"}, false},
		{"renamed", releases.AgentInfo{ID: "a", Name: "n"}, releases.AgentInfo{ID: "a", Name: "m"}, false},
	}
	for _, c := range cases {
		src := baseSource()
		src.Agent = c.release
		art := mustCompile(t, src)
		if got := releases.AgentDocMatches(art.Bytes, c.now); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	if releases.AgentDocMatches([]byte("not json"), releases.AgentInfo{ID: "a", Name: "n"}) {
		t.Error("an artifact that cannot be read never matches: a new release is made")
	}
}
