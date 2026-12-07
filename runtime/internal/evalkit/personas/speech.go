// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package personas

import (
	"math/rand/v2"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// The density of the insertions: one for every started block of this many words.
const (
	wordsPerFiller     = 8
	wordsPerCorrection = 20
)

// Apply returns text as the persona says it: the same text with fillers and self-corrections of speech inserted. The same inputs
// give the same result. Only speech.fillers and speech.self_corrections change the text; style, pause_ms and rate do not.
//
// Density: a word is a run without white space that is more than punctuation and symbols. A text of n words gets one
// self-correction for every started 20 words and one filler for every started 8 words. Each goes between two words, at most one in
// a place, never before the first word or after the last. The self-corrections take their places first; where the places run out,
// there are fewer insertions. The seed chooses the places and the strings. An insertion is a space and the persona's string, put
// before the white space that is there, so every byte of text stays. Blank strings are left out.
//
// Protected are the words with a digit and the words of the entities. No insertion goes between two protected words and no
// self-correction directly after one; punctuation standing on its own does not count as a word for this.
func Apply(text string, entities []string, speech *controlplanev1.PersonaSpeech, seed int64) string {
	corrections := spoken(speech.GetSelfCorrections())
	fillers := spoken(speech.GetFillers())
	if len(corrections) == 0 && len(fillers) == 0 {
		return text
	}
	prot := newProtection(entities)
	gaps, words := gapsOf(text, prot)

	rng := rand.New(rand.NewPCG(uint64(seed), 0)) //nolint:gosec // G404, G115: a repeatable choice of words, not a secret
	rng.Shuffle(len(gaps), func(i, j int) { gaps[i], gaps[j] = gaps[j], gaps[i] })
	inserted := map[int]string{} // byte offset in text
	place := func(from []string, perWords int, allowed func(gap) bool) {
		if len(from) == 0 {
			return
		}
		left := (words + perWords - 1) / perWords
		for _, g := range gaps {
			if _, taken := inserted[g.at]; left == 0 || taken || !allowed(g) {
				continue
			}
			inserted[g.at] = from[rng.IntN(len(from))]
			left--
		}
	}
	place(corrections, wordsPerCorrection, func(g gap) bool { return !g.afterHeld })
	place(fillers, wordsPerFiller, func(g gap) bool { return !g.afterHeld || !g.beforeHeld })

	offsets := make([]int, 0, len(inserted))
	for at := range inserted {
		offsets = append(offsets, at)
	}
	slices.Sort(offsets)
	var out strings.Builder
	done := 0
	for _, at := range offsets {
		out.WriteString(text[done:at])
		out.WriteString(" " + inserted[at])
		done = at
	}
	out.WriteString(text[done:])
	return out.String()
}

// spoken is the strings that say something.
func spoken(in []string) []string {
	return slices.DeleteFunc(slices.Clone(in), func(s string) bool { return strings.TrimSpace(s) == "" })
}

// gap is a place between two words: at the end of what stands before the second one, before its white space.
type gap struct {
	at                    int
	afterHeld, beforeHeld bool
}

// gapsOf returns the places between the words of text, and the number of words.
func gapsOf(text string, prot protection) (gaps []gap, words int) {
	end, held := 0, false // end of the last token; whether the last word is protected
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		if unicode.IsSpace(r) {
			i += size
			continue
		}
		n := strings.IndexFunc(text[i:], unicode.IsSpace)
		if n < 0 {
			n = len(text) - i
		}
		token := text[i : i+n]
		i += n
		h := prot.holds(token)
		if h || trimWord(token) != "" {
			if words > 0 {
				gaps = append(gaps, gap{at: end, afterHeld: held, beforeHeld: h})
			}
			words, held = words+1, h
		}
		end = i
	}
	return gaps, words
}

// protection, newProtection, trimWord and holds are the rule of runtime/internal/evalkit/evals/perturb.go, copied so that this package
// does not depend on the evals.

// protection tells which words of a text an insertion must not separate.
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
