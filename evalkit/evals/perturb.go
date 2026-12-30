// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals

import (
	"math/rand"
	"strings"
	"unicode"
)

// Perturbations of what the customer writes or says (voice-quality-test-plan.md, Q8; the robustness work of LAUG, Liu et al. 2021). They
// change the words around a value and never the value: a failure after one is the system's, not the generator's. Which words carry a
// value is what the utterance says in Entities, and any word with a digit. They read no word of any language: they cut, double and
// swap letters and words, so the same generator works in every language.

// Kinds added to the first three (typos, filler, shout).
const (
	ModChars   = "chars"   // delete, double or replace a letter in a share (Rate) of the words
	ModDrop    = "drop"    // leave out a share (Rate) of the words
	ModRepeat  = "repeat"  // say a share (Rate) of the words twice, as a stutter does
	ModNoPunct = "nopunct" // no punctuation, as a transcript of speech has none
	ModLower   = "lower"   // no capitals
)

// protection tells which words of a text a perturbation must not touch.
type protection struct{ words map[string]bool }

func newProtection(entities []string) protection {
	p := protection{words: map[string]bool{}}
	for _, e := range entities {
		for w := range strings.FieldsSeq(e) {
			if w = trimWord(w); w != "" {
				p.words[w] = true
			}
		}
	}
	return p
}

// trimWord lower-cases a word and takes the punctuation from its ends.
func trimWord(w string) string {
	return strings.ToLower(strings.TrimFunc(w, func(r rune) bool { return unicode.IsPunct(r) || unicode.IsSymbol(r) }))
}

// holds says whether the word carries a value: it is a word of an entity, or it has a digit.
func (p protection) holds(word string) bool {
	if p.words[trimWord(word)] {
		return true
	}
	return strings.IndexFunc(word, unicode.IsDigit) >= 0
}

// ApplyModifiersProtecting is ApplyModifiers for an utterance whose entities must stay as they are.
func ApplyModifiersProtecting(text string, mods []Modifier, salt int, entities []string) string {
	prot := newProtection(entities)
	for _, m := range mods {
		seed := m.Seed + int64(salt)
		switch m.Kind {
		case ModTypos:
			text = typos(text, m.Rate, seed, prot)
		case ModChars:
			text = chars(text, m.Rate, seed, prot)
		case ModDrop:
			text = drop(text, m.Rate, seed, prot)
		case ModRepeat:
			text = repeat(text, m.Rate, seed, prot)
		case ModNoPunct:
			text = noPunct(text, prot)
		case ModLower:
			text = strings.ToLower(text)
		case ModFiller:
			text = m.Text + " " + text
		case ModShout:
			text = strings.ToUpper(text)
		}
	}
	return text
}

// chars deletes, doubles or replaces one inner letter of about rate of the words of three or more letters.
func chars(text string, rate float64, seed int64, prot protection) string {
	rng := rand.New(rand.NewSource(seed))
	words := strings.Fields(text)
	for i, w := range words {
		r := []rune(w)
		if len(r) < 3 || prot.holds(w) || rng.Float64() >= rate {
			continue
		}
		j := 1 + rng.Intn(len(r)-2)
		if !unicode.IsLetter(r[j]) {
			continue
		}
		switch rng.Intn(3) {
		case 0: // delete
			r = append(r[:j], r[j+1:]...)
		case 1: // double
			r = append(r[:j+1], r[j:]...)
		default: // replace by another letter of the alphabet
			r[j] = rune('a' + rng.Intn(26))
		}
		words[i] = string(r)
	}
	return strings.Join(words, " ")
}

// drop leaves out about rate of the words that carry no value.
func drop(text string, rate float64, seed int64, prot protection) string {
	rng := rand.New(rand.NewSource(seed))
	var kept []string
	for w := range strings.FieldsSeq(text) {
		if !prot.holds(w) && rng.Float64() < rate {
			continue
		}
		kept = append(kept, w)
	}
	return strings.Join(kept, " ")
}

// repeat says about rate of the words that carry no value twice.
func repeat(text string, rate float64, seed int64, prot protection) string {
	rng := rand.New(rand.NewSource(seed))
	var out []string
	for w := range strings.FieldsSeq(text) {
		out = append(out, w)
		if !prot.holds(w) && rng.Float64() < rate {
			out = append(out, w)
		}
	}
	return strings.Join(out, " ")
}

// noPunct takes the punctuation from the words that carry no value (19:00 keeps its colon).
func noPunct(text string, prot protection) string {
	var out []string
	for w := range strings.FieldsSeq(text) {
		if !prot.holds(w) {
			w = strings.Map(func(r rune) rune {
				if unicode.IsPunct(r) {
					return -1
				}
				return r
			}, w)
		}
		if w != "" {
			out = append(out, w)
		}
	}
	return strings.Join(out, " ")
}
