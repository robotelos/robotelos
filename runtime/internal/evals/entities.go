// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals

import (
	"slices"
	"strings"
	"unicode"
)

// The sources a failed voice run is put down to.
const (
	// AttributionRecognizer: something the customer said that the scenario needs (an entity) did
	// not arrive. The system under test never had the chance to get it right.
	AttributionRecognizer = "asr"
	// AttributionAgent: everything that mattered arrived, and the run failed anyway.
	AttributionAgent = "agent"
	// AttributionUnknown: the speech was heard wrongly, but the scenario names no entity that
	// shows whether it mattered.
	AttributionUnknown = "unattributed"
)

// maxEntities bounds the entities of one utterance.
const maxEntities = 16

// SpokenFact is one spoken utterance as the system heard it.
type SpokenFact struct {
	Said     string   `json:"said"`
	Heard    string   `json:"heard"`
	Entities []string `json:"entities,omitempty"`
	// Over says it was said over the agent; QuietAfterOnsetMS is how long the agent went on then, nil when not measured.
	Over              bool     `json:"over,omitempty"`
	QuietAfterOnsetMS *float64 `json:"quiet_after_onset_ms,omitempty"`
	// Typed says it was typed during the call, not spoken: there is nothing the system heard.
	Typed bool `json:"typed,omitempty"`
}

// EntitiesMissed returns the entities that are not in what was heard. An entity is a name, a
// number, a time or a date: the words that must arrive right, whatever happens to the rest. They
// are compared as words, ignoring case and punctuation, and a time counts whether it is heard as 19:30, 19 30 or 1930. The code
// reads no words of any language: an entity that may be heard in several spellings, such as a number as a digit or as a word, lists
// them in the spec, separated by "|" ("2|two|zwei").
func EntitiesMissed(entities []string, heard string) []string {
	hw := spokenWords(heard)
	var missed []string
	for _, e := range entities {
		var spellings [][]string
		for alt := range strings.SplitSeq(e, "|") {
			if w := spokenWords(alt); len(w) > 0 {
				spellings = append(spellings, w)
			}
		}
		if len(spellings) == 0 {
			continue
		}
		found := false
		for _, ew := range spellings {
			found = found || containsRun(hw, ew) || containsCompact(hw, ew)
		}
		if !found {
			missed = append(missed, e)
		}
	}
	return missed
}

// Attribute puts a failed voice run down to the recognizer or to the agent. It looks only at the
// entities: a recognizer that drops "please" has not hurt the request.
func Attribute(spoken []SpokenFact) string {
	spoken = slices.DeleteFunc(slices.Clone(spoken), func(s SpokenFact) bool { return s.Typed })
	if len(spoken) == 0 {
		return ""
	}
	declared, wrong := false, false
	for _, s := range spoken {
		if len(s.Entities) > 0 {
			declared = true
		}
		if len(EntitiesMissed(s.Entities, s.Heard)) > 0 {
			return AttributionRecognizer
		}
		if WordErrorRate(s.Said, s.Heard) > 0 {
			wrong = true
		}
	}
	if !declared && wrong {
		return AttributionUnknown
	}
	return AttributionAgent
}

func spokenWords(s string) []string {
	fields := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	return fields
}

func containsRun(hay, needle []string) bool {
	for i := 0; i+len(needle) <= len(hay); i++ {
		match := true
		for j := range needle {
			if hay[i+j] != needle[j] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

// containsCompact finds a number or time that was heard in other pieces: 19 30 against 1930.
func containsCompact(hay, needle []string) bool {
	want := strings.Join(needle, "")
	if !allDigits(want) {
		return false
	}
	for i := range hay {
		var got strings.Builder
		for j := i; j < len(hay) && j < i+4 && allDigits(hay[j]); j++ {
			got.WriteString(hay[j])
			if got.String() == want {
				return true
			}
		}
	}
	return false
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}
