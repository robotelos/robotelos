// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package prompts holds the prompts the runtime sends to models. A prompt is an
// artefact: it has an id, a version and a hash, lives in a file, and is recorded with
// every call, so a change is visible in logs, recordings and evaluation results.
//
// A prompt file starts with "id:" and "version:" lines, then a blank line, then the
// text. The text is the system part only; what varies per call (conversation, facts,
// the user's words) is passed as data by the caller, inside its own tags.
package prompts

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"strings"
)

//go:embed files/*.md
var files embed.FS

// Prompt is one versioned prompt.
type Prompt struct {
	ID      string
	Version string
	Text    string
	Hash    string // first 12 hex digits of the SHA-256 of Text
}

// Ref names the prompt for logs and recordings: "id@version#hash".
func (p Prompt) Ref() string { return p.ID + "@" + p.Version + "#" + p.Hash }

// Interpreter is the prompt that classifies one user turn.
func Interpreter() Prompt { return mustLoad("interpreter") }

// Narrator is the prompt that writes the agent's messages from facts.
func Narrator() Prompt { return mustLoad("narrator") }

// CatalogPlaceholder marks the one place in the planner prompt where the capabilities of the
// catalog are put in. The rest of the text is the same for every request.
const CatalogPlaceholder = "{{capabilities}}"

// Planner is the prompt that turns a request for work into a plan.
func Planner() Prompt { return mustLoad("planner") }

// Selector is the prompt that chooses, from an index of one line for each capability, the few that a request needs.
func Selector() Prompt { return mustLoad("selector") }

// Rhythm is the prompt that says whether a schedule repeats in a rhythm that a calendar of weekdays can hold.
func Rhythm() Prompt { return mustLoad("rhythm") }

// Refer is the prompt that says which of the person's earlier things a new one is for.
func Refer() Prompt { return mustLoad("refer") }

// ReferTerms is Refer for a call that carries the terms of the types: they say what a type means, and the prompt does not (ADR 0062). Only
// evaluations use it so far.
func ReferTerms() Prompt { return mustLoad("refer-terms") }

// Ending is the prompt that says which of the person's things a step that ends one is about.
func Ending() Prompt { return mustLoad("ending") }

// Load reads a prompt by file name (without extension).
func Load(name string) (Prompt, error) {
	raw, err := files.ReadFile("files/" + name + ".md")
	if err != nil {
		return Prompt{}, fmt.Errorf("prompts: %s: %w", name, err)
	}
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	head, body, ok := strings.Cut(text, "\n\n")
	if !ok {
		return Prompt{}, fmt.Errorf("prompts: %s: no blank line after the header", name)
	}
	p := Prompt{Text: strings.TrimSpace(body)}
	for line := range strings.SplitSeq(head, "\n") {
		k, v, _ := strings.Cut(line, ":")
		switch strings.TrimSpace(k) {
		case "id":
			p.ID = strings.TrimSpace(v)
		case "version":
			p.Version = strings.TrimSpace(v)
		}
	}
	if p.ID == "" || p.Version == "" || p.Text == "" {
		return Prompt{}, fmt.Errorf("prompts: %s: id, version and text are required", name)
	}
	sum := sha256.Sum256([]byte(p.Text))
	p.Hash = hex.EncodeToString(sum[:])[:12]
	return p, nil
}

func mustLoad(name string) Prompt {
	p, err := Load(name)
	if err != nil {
		panic(err) // the files are embedded: this is a build-time defect, covered by a test
	}
	return p
}

// ContactRequest is the prompt that says which contact details a person asked for (narrator.ContactModel).
func ContactRequest() Prompt { return mustLoad("contact-request") }

// WorkChooser is the prompt that picks, from the pieces of work that are open, the one a wish of the person is about.
func WorkChooser() Prompt { return mustLoad("work-chooser") }

// OptionChooser is the prompt that reads which option of an open choice an answer picks.
func OptionChooser() Prompt { return mustLoad("option-chooser") }

// InstructionsPlaceholder and PersonalityPlaceholder mark where the instructions and the personality of the
// agent are put into the ReAct prompt. They are filled in one pass, with the text escaped.
const (
	InstructionsPlaceholder = "{{instructions}}"
	PersonalityPlaceholder  = "{{personality}}"
)

// React is the system prompt of one step of a ReAct run.
func React() Prompt { return mustLoad("react") }
