//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/robotelos/robotelos/internal/repo"
)

// TestTheAssistantFilesImportFromTheCommandLine imports the prompt and the skills of assistant/ into a new
// account and reads them back.
func TestTheAssistantFilesImportFromTheCommandLine(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, dev := tn.Account.ID, tn.Developer.UserID
	root := repo.Path(t, "assistant")
	read := func(path string) string {
		t.Helper()
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	// create runs a create command and decodes what it printed.
	create := func(into any, args ...string) {
		t.Helper()
		out, err := h.runArgs(dev, append(args, "-o", "json")...)
		if err != nil {
			t.Fatalf("robotelos %q: %v\n%s", args, err, out)
		}
		if err := json.Unmarshal([]byte(out), into); err != nil {
			t.Fatalf("decode %s: %v", out, err)
		}
	}
	show := func(into any, kind, id string) {
		t.Helper()
		create(into, kind, "show", acct, id)
	}

	promptFile := filepath.Join(root, "prompt.md")
	content := read(promptFile)
	// A prompt is applied from a file; the content goes in as a JSON string, which YAML reads as it is.
	quoted, err := json.Marshal(content)
	if err != nil {
		t.Fatal(err)
	}
	promptDocument := "apiVersion: robotelos.io/v1\nkind: Prompt\nmetadata:\n  name: robotelos-platform-agent-system-prompt\nspec:\n  type: chat\n  content: " + string(quoted) + "\n"
	var applied []struct {
		Prompt struct {
			ID string `json:"id"`
		} `json:"prompt"`
	}
	out, err := h.runArgs(dev, "apply", "-f", writeRaw(t, "prompt.yaml", promptDocument), "--account", acct, "-o", "json")
	if err != nil || json.Unmarshal([]byte(out), &applied) != nil || len(applied) != 1 {
		t.Fatalf("apply of the prompt = %v\n%s", err, out)
	}
	var prompt struct {
		Content    string `json:"content"`
		PromptType string `json:"promptType"`
	}
	show(&prompt, "prompt", applied[0].Prompt.ID)
	if prompt.Content != content || prompt.PromptType != "chat" {
		t.Errorf("stored prompt = %+v, want the chat prompt of %s", prompt, promptFile)
	}

	for _, name := range []string{"robotelos-discovery", "robotelos-model-and-prompts", "robotelos-agent-builder", "robotelos-skill-studio", "robotelos-platform-ops"} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(root, "skills", name)
			var file struct {
				Name        string   `json:"name"`
				Description string   `json:"description"`
				Channels    []string `json:"channels"`
				Modality    string   `json:"modality"`
				Tools       []string `json:"tools"`
			}
			if err := json.Unmarshal([]byte(read(filepath.Join(dir, "skill.json"))), &file); err != nil {
				t.Fatal(err)
			}
			if file.Name != name || file.Description == "" || file.Modality != "both" || len(file.Tools) == 0 ||
				!slices.Equal(file.Channels, []string{"app", "web", "ivr"}) {
				t.Fatalf("skill.json = %+v", file)
			}
			instructionsFile := filepath.Join(dir, "instructions.md")
			var examples []string
			examplesFile := filepath.Join(dir, "examples.json")
			if _, err := os.Stat(examplesFile); err == nil {
				if err := json.Unmarshal([]byte(read(examplesFile)), &examples); err != nil {
					t.Fatal(err)
				}
			}
			// The Skill file: JSON strings and lists are YAML, so the long parts go in as they are.
			quote := func(v any) string {
				raw, err := json.Marshal(v)
				if err != nil {
					t.Fatal(err)
				}
				return string(raw)
			}
			document := "apiVersion: robotelos.io/v1\nkind: Skill\nmetadata:\n  name: " + file.Name + "\nspec:\n  description: " + quote(file.Description) +
				"\n  instructions: " + quote(read(instructionsFile)) + "\n  modality: " + file.Modality + "\n  channels: " + quote(file.Channels) + "\n"
			if len(examples) > 0 {
				document += "  examples: " + quote(examples) + "\n"
			}
			type skill struct {
				ID           string   `json:"id"`
				Name         string   `json:"name"`
				Description  string   `json:"description"`
				Instructions string   `json:"instructions"`
				Modality     string   `json:"modality"`
				Channels     []string `json:"channels"`
				Examples     []string `json:"examples"`
			}
			var created []skill
			var stored skill
			out, err := h.runArgs(dev, "apply", "-f", writeRaw(t, "skill.yaml", document), "--account", acct, "-o", "json")
			if err != nil || json.Unmarshal([]byte(out), &created) != nil || len(created) != 1 {
				t.Fatalf("apply of %s = %v\n%s", name, err, out)
			}
			show(&stored, "skill", created[0].ID)
			if stored.Name != name || stored.Description != file.Description || stored.Modality != file.Modality {
				t.Errorf("stored = %q %q %q, want what skill.json says", stored.Name, stored.Description, stored.Modality)
			}
			if stored.Instructions != read(instructionsFile) {
				t.Errorf("stored instructions = %q", stored.Instructions)
			}
			if !slices.Equal(stored.Channels, file.Channels) {
				t.Errorf("stored channels = %v, want %v", stored.Channels, file.Channels)
			}
			if !slices.Equal(stored.Examples, examples) {
				t.Errorf("stored examples = %q, want %q", stored.Examples, examples)
			}
		})
	}
}
