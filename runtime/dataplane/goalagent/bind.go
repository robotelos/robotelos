// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"strings"
	"unicode"

	"github.com/robotelos/robotelos/protocol"
)

// bindChoice decides whether a message answers one of the open choices. It is exact on
// purpose: a wrong binding would act for a person on a guess, so anything that is not
// clearly one option of one choice is not bound and flows on to the normal turn handling.
//
// It binds when, after small filler words are removed, the message is
//   - the label of exactly one option ("coffee"),
//   - the position of one option ("2", "the second one", "die zweite"),
//
// and exactly one open choice has such an option. With two open choices that both would
// match, nothing binds.
func bindChoice(text string, choices []protocol.OpenChoice) (protocol.AnswerEffect, bool) {
	words := normalize(text)
	if words == "" {
		return protocol.AnswerEffect{}, false
	}
	var found []protocol.AnswerEffect
	for _, c := range choices {
		matches := 0
		var hit protocol.Option
		for i, o := range c.Options {
			if words == normalize(o.Label) || words == normalize(o.ID) || positionOf(words) == i+1 {
				matches++
				hit = o
			}
		}
		if matches == 1 {
			found = append(found, protocol.AnswerEffect{ObligationID: c.ObligationID, Version: c.Version, OptionID: hit.ID, Label: hit.Label})
		}
	}
	if len(found) != 1 {
		return protocol.AnswerEffect{}, false
	}
	return found[0], true
}

// fillers are words that may surround an answer without changing it.
var fillers = map[string]bool{
	"i": true, "d": true, "ll": true, "ill": true, "id": true, "would": true, "like": true, "want": true, "take": true, "choose": true,
	"pick": true, "the": true, "a": true, "one": true, "please": true, "option": true, "number": true, "go": true, "with": true,
	"ich": true, "nehme": true, "möchte": true, "moechte": true, "bitte": true, "den": true, "die": true, "das": true,
	"nimm": true, "nehm": true, "wähle": true, "waehle": true, "bitte,": true, "mit": true, "nummer": true, "eine": true,
}

// normalize lowercases, strips punctuation and removes filler words, but keeps "one" when
// it is the whole answer ("one" is then a position).
func normalize(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsSpace(r) {
			return unicode.ToLower(r)
		}
		return ' '
	}, s)
	all := strings.Fields(s)
	var kept []string
	for _, w := range all {
		if !fillers[w] {
			kept = append(kept, w)
		}
	}
	if len(kept) == 0 && len(all) == 1 {
		return all[0]
	}
	return strings.Join(kept, " ")
}

var positions = map[string]int{
	"1": 1, "first": 1, "erste": 1, "ersten": 1, "erstes": 1, "one": 1, "eins": 1,
	"2": 2, "second": 2, "zweite": 2, "zweiten": 2, "zweites": 2, "two": 2, "zwei": 2,
	"3": 3, "third": 3, "dritte": 3, "dritten": 3, "drittes": 3, "three": 3, "drei": 3,
	"4": 4, "fourth": 4, "vierte": 4, "vierten": 4, "four": 4, "vier": 4,
	"5": 5, "fifth": 5, "fünfte": 5, "fuenfte": 5, "five": 5, "fünf": 5,
}

// positionOf returns the 1-based position a normalized answer names, or 0.
func positionOf(words string) int { return positions[words] }
