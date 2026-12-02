// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package prompts

import (
	"strings"
	"testing"
)

func TestEmbeddedPromptsLoadAndAreStructured(t *testing.T) {
	for _, p := range []Prompt{Interpreter(), Narrator(), Planner(), React()} {
		if p.ID == "" || p.Version == "" || len(p.Hash) != 12 {
			t.Errorf("incomplete prompt %+v", p.Ref())
		}
		// Anthropic's guidance: separate instructions, format and examples with tags.
		for _, tag := range []string{"<role>", "</role>", "<rules>", "</rules>", "<output_format>", "<examples>", "</examples>"} {
			if !strings.Contains(p.Text, tag) {
				t.Errorf("%s lacks %s", p.ID, tag)
			}
		}
		if n := strings.Count(p.Text, "<example>"); n < 3 || n > 5 {
			t.Errorf("%s has %d examples, want 3 to 5", p.ID, n)
		}
		if !strings.Contains(p.Text, "is data") && !strings.Contains(p.Text, "are data") {
			t.Errorf("%s does not tell the model that the user's words are data", p.ID)
		}
	}
}

func TestHashChangesWithText(t *testing.T) {
	if Interpreter().Hash == Narrator().Hash {
		t.Error("different prompts share a hash")
	}
	if _, err := Load("missing"); err == nil {
		t.Error("a missing prompt loaded")
	}
}

// The planner prompt is static per catalog: the capabilities are put in at one marked place,
// so that everything before and after it is the same for every request.
func TestThePlannerPromptHasOneMarkedPlaceForTheCatalog(t *testing.T) {
	p := Planner()
	if p.ID != "task-planner" {
		t.Errorf("id %q", p.ID)
	}
	if n := strings.Count(p.Text, CatalogPlaceholder); n != 1 {
		t.Errorf("the catalog placeholder %q must appear exactly once, found %d", CatalogPlaceholder, n)
	}
	i, j := strings.Index(p.Text, "<capabilities>"), strings.Index(p.Text, "</capabilities>")
	if i < 0 || j < i || !strings.Contains(p.Text[i:j], CatalogPlaceholder) {
		t.Error("the placeholder must stand inside the capabilities tags")
	}
	for _, word := range []string{"CLARIFY", "UNSUPPORTED", "PLAN", "Never clamp, round, shorten"} {
		if !strings.Contains(p.Text, word) {
			t.Errorf("the prompt does not explain %s", word)
		}
	}
}
