// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package terms

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

// The files are concepts of the Open Knowledge Format 0.3 (https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md).
// The name of a term is the name of its file, as the format has it. Only the frontmatter is read: the text below it is for people.

const (
	okfType      = "Term"
	okfDraft     = "draft"
	okfStable    = "stable"
	okfHuman     = "human:"
	ownKeys      = "x-robotelos-"
	wordsKey     = ownKeys + "words"
	maxMeaning   = 300 // characters, as for the description of a capability
	maxWords     = 8   // for each language
	maxWordRunes = 40
)

// okfEvent says who did something to a file, and when.
type okfEvent struct {
	By string `yaml:"by"`
	At string `yaml:"at"`
}

// okfEvents is a list of events. The format lets a single one be written without the list.
type okfEvents []okfEvent

// UnmarshalYAML implements yaml.Unmarshaler.
func (e *okfEvents) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.MappingNode {
		var list []okfEvent
		if err := n.Decode(&list); err != nil {
			return fmt.Errorf("a list of events: %w", err)
		}
		*e = list
		return nil
	}
	var one okfEvent
	if err := n.Decode(&one); err != nil {
		return fmt.Errorf("an event: %w", err)
	}
	*e = okfEvents{one}
	return nil
}

type okfConcept struct {
	Type        string              `yaml:"type"`
	Title       string              `yaml:"title"`
	Description string              `yaml:"description"`
	Status      string              `yaml:"status"`
	Generated   *okfEvent           `yaml:"generated"`
	Verified    okfEvents           `yaml:"verified"`
	Words       map[string][]string `yaml:"x-robotelos-words"`
}

// parseOKF reads the file of one term.
func parseOKF(raw []byte) (*term, error) {
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	rest, ok := strings.CutPrefix(text, "---\n")
	if !ok {
		return nil, errors.New("the file does not start with a frontmatter")
	}
	head, _, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		return nil, errors.New("the frontmatter has no end")
	}
	var c okfConcept
	if err := yaml.Unmarshal([]byte(head), &c); err != nil {
		return nil, fmt.Errorf("read the frontmatter: %w", err)
	}
	var keys map[string]any
	if err := yaml.Unmarshal([]byte(head), &keys); err != nil {
		return nil, fmt.Errorf("read the keys of the frontmatter: %w", err)
	}
	for k := range keys { // keys of others are kept out of the way, a misspelt one of ours is not
		if strings.HasPrefix(k, ownKeys) && k != wordsKey {
			return nil, fmt.Errorf("the key %q is not known", k)
		}
	}
	if c.Type != okfType {
		return nil, fmt.Errorf("the type is %q, not %q", c.Type, okfType)
	}
	if err := checkText("the description", c.Description, maxMeaning); err != nil {
		return nil, err
	}
	words, err := flatWords(c.Words)
	if err != nil {
		return nil, err
	}
	t := &term{meaning: c.Description, words: words}
	reviewed, err := c.reviewed()
	if err != nil {
		return nil, err
	}
	switch c.Status {
	case "", okfStable:
		t.state = stateUnreviewed
		if reviewed {
			t.state = stateReviewed
		}
	case okfDraft:
		t.state = stateUnreviewed
	default: // deprecated, and a status that the format does not name
		t.state = stateRetired
	}
	return t, nil
}

// reviewed says whether a person confirmed the text as it stands: a review from before the last change does not count.
func (c okfConcept) reviewed() (bool, error) {
	var changed time.Time
	if c.Generated != nil {
		at, err := okfTime(c.Generated.At)
		if err != nil {
			return false, fmt.Errorf("generated: %w", err)
		}
		changed = at
	}
	found := false
	for _, v := range c.Verified {
		at, err := okfTime(v.At)
		if err != nil {
			return false, fmt.Errorf("verified: %w", err)
		}
		if who, human := strings.CutPrefix(v.By, okfHuman); human && who != "" && !at.Before(changed) {
			found = true
		}
	}
	return found, nil
}

// okfTime reads a time with its zone, or a date, which is the start of that day in UTC.
func okfTime(s string) (time.Time, error) {
	if at, err := time.Parse(time.RFC3339, s); err == nil {
		return at, nil
	}
	at, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("%q is neither a time with a zone nor a date", s)
	}
	return at, nil
}

// flatWords is the words of all languages, in the order of the language codes, each once.
func flatWords(byLanguage map[string][]string) ([]string, error) {
	var languages []string
	for l := range byLanguage {
		languages = append(languages, l)
	}
	slices.Sort(languages)
	var out []string
	for _, l := range languages {
		if len(byLanguage[l]) > maxWords {
			return nil, fmt.Errorf("%d words for the language %q, at most %d are allowed", len(byLanguage[l]), l, maxWords)
		}
		for _, w := range byLanguage[l] {
			if err := checkText("a word", w, maxWordRunes); err != nil {
				return nil, err
			}
			if !slices.Contains(out, w) {
				out = append(out, w)
			}
		}
	}
	return out, nil
}

// checkText refuses what does not fit on one line of a prompt.
func checkText(what, s string, limit int) error {
	switch {
	case strings.TrimSpace(s) == "":
		return fmt.Errorf("%s is empty", what)
	case utf8.RuneCountInString(s) > limit:
		return fmt.Errorf("%s is longer than %d characters", what, limit)
	case strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' }):
		return fmt.Errorf("%s has a line break or another control character", what)
	}
	return nil
}
