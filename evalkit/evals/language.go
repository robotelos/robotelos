// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals

import (
	"strings"
	"unicode"
)

// Words of everyday speech that belong to one of the two languages the platform answers in and
// not to the other. Words both languages use ("in", "an", "was", "die", "bin") are left out.
var (
	germanWords = wordSet("ich", "du", "dich", "mich", "dir", "mir", "ihnen", "sie", "wir", "und", "oder", "nicht", "ist",
		"sind", "wird", "werde", "soll", "sollen", "kann", "kannst", "wann", "wie", "wo", "welche", "welcher", "bitte", "danke",
		"gerne", "klar", "gleich", "sobald", "erledigt", "darum", "kümmere", "melde", "schaue", "mir", "das", "dass", "der", "den",
		"dem", "ein", "eine", "einen", "für", "von", "mit", "auf", "zu", "um", "uhr", "morgen", "heute", "leider", "nur", "es", "noch",
		"habe", "hast", "haben", "erinnern", "erinnere",
		"im", "wenn", "sagt", "steht", "sich", "auch", "bei", "nach", "aus", "über", "vom", "zum", "zur", "kein", "keine", "nichts")
	englishWords = wordSet("i", "i'm", "i'll", "you", "your", "we", "and", "or", "not", "is", "are", "will", "would", "should",
		"can", "could", "when", "what", "where", "which", "please", "thanks", "thank", "sure", "soon", "done", "the", "a", "an",
		"of", "to", "for", "with", "on", "at", "it", "its", "that", "this", "tomorrow", "today", "unfortunately", "only", "still",
		"have", "has", "remind", "tell", "let", "look", "into", "as", "me", "my",
		"there", "nothing", "needed", "be", "been", "no", "i've", "i'd", "don't", "didn't", "can't", "cannot", "but", "from", "by",
		"already", "do", "did", "if", "how", "who", "they", "he", "she", "his", "her", "our", "were", "had", "not",
		"let's", "that's", "says", "said", "then", "about", "any")
)

func wordSet(ws ...string) map[string]bool {
	m := make(map[string]bool, len(ws))
	for _, w := range ws {
		m[w] = true
	}
	return m
}

// DetectLanguage says "de" or "en" when the text uses clearly more words of one than of the
// other, and "" when it cannot tell: too short, no words, or a tie. It is a plain count of
// everyday words, enough to catch a question asked in the wrong language, not a language
// identifier.
func DetectLanguage(text string) string {
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && r != '\'' && r != '’'
	})
	var de, en int
	for _, w := range words {
		w = strings.ReplaceAll(w, "’", "'")
		if germanWords[w] {
			de++
		}
		if englishWords[w] {
			en++
		}
	}
	switch {
	case de >= 2 && de > en:
		return "de"
	case en >= 2 && en > de:
		return "en"
	}
	return ""
}
