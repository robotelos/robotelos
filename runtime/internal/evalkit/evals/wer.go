// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals

import (
	"strings"
	"unicode"
)

// WordErrorRate is the edit distance between what was said and what was heard, in words
// (substitutions, deletions and insertions), divided by the number of words said. Case and
// punctuation do not count. It can exceed 1. Nothing said and nothing heard is 0; nothing said
// but something heard is 1.
func WordErrorRate(said, heard string) float64 {
	ref, hyp := words(said), words(heard)
	if len(ref) == 0 {
		if len(hyp) == 0 {
			return 0
		}
		return 1
	}
	prev := make([]int, len(hyp)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ref); i++ {
		cur := make([]int, len(hyp)+1)
		cur[0] = i
		for j := 1; j <= len(hyp); j++ {
			cost := 1
			if ref[i-1] == hyp[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return float64(prev[len(hyp)]) / float64(len(ref))
}

// words lower-cases the text and splits it into words, dropping punctuation.
func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\''
	})
}
