// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package simuser

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// number is one number: runs of digits joined by a single ":", ".", "," or "-". Letters may touch it.
var number = regexp.MustCompile(`\p{Nd}+(?:[:.,\-]\p{Nd}+)*`)

// chains returns the numbers of text in groups: numbers with nothing but space within a line between them belong together, as the
// groups of a telephone number do.
func chains(text string) [][]string {
	var out [][]string
	end := 0
	for _, at := range number.FindAllStringIndex(text, -1) {
		apart := strings.IndexFunc(text[end:at[0]], func(r rune) bool {
			return !unicode.IsSpace(r) || strings.ContainsRune("\n\r  ", r)
		}) >= 0
		if len(out) == 0 || apart {
			out = append(out, nil)
		}
		out[len(out)-1] = append(out[len(out)-1], text[at[0]:at[1]])
		end = at[1]
	}
	return out
}

// uncovered returns the first number of text that no source covers. A group of a source covers every place where the text has all
// of it, so a part of the group covers nothing.
func uncovered(text string, sources []string) (string, bool) {
	var given [][]string
	for _, s := range sources {
		given = append(given, chains(s)...)
	}
	for _, said := range chains(text) {
		covered := make([]bool, len(said))
		for _, g := range given {
			for i := 0; i+len(g) <= len(said); i++ {
				if slices.Equal(said[i:i+len(g)], g) {
					for j := range g {
						covered[i+j] = true
					}
				}
			}
		}
		if i := slices.Index(covered, false); i >= 0 {
			return said[i], true
		}
	}
	return "", false
}

// wordingIn returns the fact's value, or else one of its wordings, as the text has it.
func wordingIn(text string, f evals.UserFact) (string, bool) {
	for _, w := range append([]string{f.Value}, f.Say...) {
		if found, ok := find(text, strings.TrimSpace(w)); ok {
			return found, true
		}
	}
	return "", false
}

// find returns the first place of phrase in text that stands at word edges and cuts no number apart, in any case.
func find(text, phrase string) (string, bool) {
	if phrase == "" {
		return "", false
	}
	re := regexp.MustCompile("(?i)" + regexp.QuoteMeta(phrase))
	numbers := number.FindAllStringIndex(text, -1)
	cuts := func(at int) bool {
		return slices.ContainsFunc(numbers, func(n []int) bool { return n[0] < at && at < n[1] })
	}
	for from := 0; from < len(text); {
		at := re.FindStringIndex(text[from:])
		if at == nil {
			break
		}
		start, end := from+at[0], from+at[1]
		first, size := utf8.DecodeRuneInString(text[start:])
		last, _ := utf8.DecodeLastRuneInString(text[:end])
		before, _ := utf8.DecodeLastRuneInString(text[:start])
		after, _ := utf8.DecodeRuneInString(text[end:])
		// Where there is no neighbour the decoded rune is the error rune, which is no part of a word.
		if (!inWord(first) || !inWord(before)) && (!inWord(last) || !inWord(after)) && !cuts(start) && !cuts(end) {
			return text[start:end], true
		}
		from = start + size
	}
	return "", false
}

func inWord(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) }
