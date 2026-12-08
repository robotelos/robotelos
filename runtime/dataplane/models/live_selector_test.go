// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models_test

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/platform"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// An opt-in measurement of the choice from the index (progressive disclosure) against a real model, over the catalog of the product with the
// platform capabilities: 31 capabilities, one line each. It skips unless ROBOTELOS_EVAL_OLLAMA_URL is set. A case passes when the model chose
// every capability of want and, for each set of either, at least one.

type selectCase struct {
	say    string
	want   []string
	either [][]string
}

var selectCases = []selectCase{
	{say: "Rename the agent billing-bot to billing", want: []string{"platform.agents.update"}},
	{say: "Benenne den Agenten Support in Hilfe um", want: []string{"platform.agents.update"}},
	{say: "Which AI models can I use?", want: []string{"platform.models.list"}},
	{say: "Welche MCP-Server gibt es in unserem Workspace?", want: []string{"platform.mcp_servers.list"}},
	{say: "Archive the model gpt-old", want: []string{"platform.models.archive"}},
	{say: "Bring the archived MCP server docs back", want: []string{"platform.mcp_servers.unarchive"}},
	{say: "Publish the draft of my support agent", want: []string{"platform.agents.publish"}},
	{say: "Make a copy of the billing agent", want: []string{"platform.agents.duplicate"}},
	{say: "Show me the prompt called greeting", want: []string{"platform.prompts.get"}},
	{say: "List my skills", want: []string{"platform.skills.list"}},
	{say: "Remind me tomorrow at 9 to call Anna", want: []string{"reminder.create"}},
	{say: "Book a table for two at 19:00 and a taxi to it", want: []string{"restaurant.reserve", "taxi.book"}},
	{say: "Is my support agent deployed to production?", either: [][]string{{"platform.deployments.status", "platform.deployments.list"}}},
	{say: "Zeig mir alle Versionen des Agenten Support", want: []string{"platform.agents.versions.list"}},
}

func TestLiveSelectionFromTheIndexAgainstOllama(t *testing.T) {
	url := os.Getenv("ROBOTELOS_EVAL_OLLAMA_URL")
	if url == "" {
		t.Skip("set ROBOTELOS_EVAL_OLLAMA_URL to measure the choice from the index against a real model")
	}
	name := os.Getenv("ROBOTELOS_EVAL_MODEL")
	if name == "" {
		name = "qwen3:8b"
	}
	ctx := context.Background()
	m, err := models.Open(ctx, models.Config{OllamaURL: url, Interpreter: models.Spec{Name: name}, Narrator: models.Spec{Name: name}, Planner: models.Spec{Name: name}})
	if err != nil {
		t.Fatal(err)
	}
	defs, err := platform.Defs()
	if err != nil {
		t.Fatal(err)
	}
	catalog := append(capabilities.Registry().List(), defs...)
	reg, err := taskplanner.NewRegistry(catalog...)
	if err != nil {
		t.Fatal(err)
	}
	system, _, _ := taskplanner.RenderSelection(taskplanner.SelectionInput{Catalog: catalog, Request: "x"})
	full, _, _ := taskplanner.RenderPlanning(taskplanner.PlanningInput{Catalog: catalog, Request: "x"})
	t.Logf("prompt of the choice: %d characters; the planning prompt with the whole catalog: %d", len(system), len(full))

	const k = 3
	var passed, runs, extra int
	for _, c := range selectCases {
		ok := 0
		for range k {
			input, _ := json.Marshal(map[string]any{"input": taskplanner.SelectionInput{Catalog: catalog, Request: c.say}})
			raw, err := m.Planner().Complete(ctx, engine.ModelRequest{Kind: "select", Input: input})
			runs++
			if err != nil {
				t.Logf("%q: %v", c.say, err)
				continue
			}
			ids, err := taskplanner.DecodeSelection(raw, reg)
			if err != nil {
				t.Logf("%q: %v (%s)", c.say, err, raw)
				continue
			}
			good := true
			for _, w := range c.want {
				good = good && slices.Contains(ids, w)
			}
			for _, set := range c.either {
				hit := false
				for _, w := range set {
					hit = hit || slices.Contains(ids, w)
				}
				good = good && hit
			}
			want := len(c.want) + len(c.either)
			extra += max(len(ids)-want, 0)
			if good {
				ok++
				passed++
			} else {
				t.Logf("miss: %q chose %v", c.say, ids)
			}
		}
		t.Logf("%d of %d: %s", ok, k, strings.TrimSpace(c.say))
	}
	t.Logf("the choice found what the request needs in %d of %d runs; %d capabilities chosen beyond what was asked", passed, runs, extra)
	if float64(passed) < 0.75*float64(runs) {
		t.Errorf("only %d of %d choices were right", passed, runs)
	}
}

// The whole path with a real model: the choice from the index, the narrowed catalog, the planning call, and the derivation of the read that
// the write needs. The request names the agent and not its version.
func TestLiveChoiceThenPlanThenDerivationAgainstOllama(t *testing.T) {
	url := os.Getenv("ROBOTELOS_EVAL_OLLAMA_URL")
	if url == "" {
		t.Skip("set ROBOTELOS_EVAL_OLLAMA_URL to measure the two-stage planner against a real model")
	}
	name := os.Getenv("ROBOTELOS_EVAL_MODEL")
	if name == "" {
		name = "qwen3:8b"
	}
	ctx := context.Background()
	m, err := models.Open(ctx, models.Config{OllamaURL: url, Interpreter: models.Spec{Name: name}, Narrator: models.Spec{Name: name}, Planner: models.Spec{Name: name}})
	if err != nil {
		t.Fatal(err)
	}
	defs, _ := platform.Defs()
	catalog := append(capabilities.Registry().List(), defs...)
	reg, _ := taskplanner.NewRegistry(catalog...)
	now := time.Date(2026, 11, 16, 14, 5, 0, 0, time.UTC)
	type pathCase struct {
		say, write, read string
	}
	cases := []pathCase{
		{"Rename the agent agent-1 to Support", "platform.agents.update", "platform.agents.get"},
		{"Archive the model model-7", "platform.models.archive", "platform.models.get"},
		{"Publish the draft of the agent agent-2", "platform.agents.publish", "platform.agents.draft.get"},
		{"Bring the MCP server server-3 back", "platform.mcp_servers.unarchive", "platform.mcp_servers.get"},
	}
	const k = 3
	var good, runs, selChars, planChars int
	for _, c := range cases {
		for range k {
			runs++
			sel, _ := json.Marshal(map[string]any{"input": taskplanner.SelectionInput{Catalog: catalog, Request: c.say}})
			raw, err := m.Planner().Complete(ctx, engine.ModelRequest{Kind: "select", Input: sel})
			if err != nil {
				t.Logf("%q: choice: %v", c.say, err)
				continue
			}
			ids, err := taskplanner.DecodeSelection(raw, reg)
			if err != nil {
				t.Logf("%q: %v", c.say, err)
				continue
			}
			narrowed := taskplanner.NarrowCatalog(ids, catalog)
			in := taskplanner.PlanningInput{Catalog: narrowed, Now: now, Zone: "UTC", Request: c.say}
			system, _, _ := taskplanner.RenderPlanning(in)
			planChars += len(system)
			s, _, _ := taskplanner.RenderSelection(taskplanner.SelectionInput{Catalog: catalog, Request: c.say})
			selChars += len(s)
			call, _ := json.Marshal(map[string]any{"input": in})
			answer, err := m.Planner().Complete(ctx, engine.ModelRequest{Kind: "plan", Input: call})
			if err != nil {
				t.Logf("%q: plan: %v", c.say, err)
				continue
			}
			nreg, _ := taskplanner.NewRegistry(narrowed...)
			d := taskplanner.NextPlanningFor([]json.RawMessage{answer}, nreg, taskplanner.When{Request: c.say, Now: now, Zone: "UTC"})
			var keys []string
			for _, st := range d.Proposal.Steps {
				keys = append(keys, st.Capability)
			}
			if d.Kind == taskplanner.DecidePlan && slices.Contains(keys, c.write) && slices.Contains(keys, c.read) {
				good++
			} else {
				t.Logf("miss: %q chose %v, decision %v, steps %v, answer %s", c.say, ids, d.Kind, keys, answer)
			}
		}
	}
	t.Logf("choice, plan and derivation right in %d of %d runs; mean prompt size: choice %d + plan %d characters (one call with the whole catalog is about 17,700)", good, runs, selChars/runs, planChars/runs)
	if float64(good) < 0.75*float64(runs) {
		t.Errorf("only %d of %d paths were right", good, runs)
	}
}
