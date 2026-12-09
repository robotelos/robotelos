// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package protocol

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Heard marker limits (ADR 0038 M2). A spoken message is not played slower than half a second per
// character, and a start-up delay of two seconds is allowed on top.
const (
	heardMsPerRune = 500
	heardSlackMs   = 2000
)

// MessageText is the text of a message: its text parts, joined with one space.
func MessageText(parts []Part) string {
	var texts []string
	for _, p := range parts {
		if p.Text != nil {
			texts = append(texts, *p.Text)
		}
	}
	return strings.Join(texts, " ")
}

// HeardTotalCapMs is the largest total_ms a heard marker may claim for a message: 500 ms per rune of
// the whitespace-normalised text plus 2000 ms. Runes are counted, not bytes.
func HeardTotalCapMs(messageText string) int {
	return utf8.RuneCountInString(collapse(messageText))*heardMsPerRune + heardSlackMs
}

// collapse replaces every run of whitespace by one space and trims both ends.
func collapse(s string) string { return strings.Join(strings.Fields(s), " ") }

// noSpaceScripts are the scripts written without spaces between words: any rune boundary may end a
// heard text there.
var noSpaceScripts = []*unicode.RangeTable{
	unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar,
}

func inNoSpaceScript(r rune) bool { return unicode.In(r, noSpaceScripts...) }

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) }

// HeardTextIsPrefix reports whether heardText is a word-boundary prefix of messageText. A gateway
// that speaks sentence by sentence loses the spacing between them, so both texts are compared with
// whitespace collapsed. The text must be valid UTF-8 and end at a word boundary: before whitespace,
// before or after punctuation, at the end of the text, or at any rune boundary in a script written
// without spaces (Han, kana, Thai, Lao, Khmer, Myanmar). A combining mark or a zero width joiner is
// never split from its base. The empty text is a prefix of every message.
func HeardTextIsPrefix(messageText, heardText string) bool {
	if !utf8.ValidString(heardText) || !utf8.ValidString(messageText) {
		return false
	}
	h, m := collapse(heardText), collapse(messageText)
	if !strings.HasPrefix(m, h) {
		return false
	}
	if h == "" || len(h) == len(m) {
		return true
	}
	last, _ := utf8.DecodeLastRuneInString(h)
	rest := m[len(h):]
	next, size := utf8.DecodeRuneInString(rest)
	switch {
	case unicode.IsMark(next) || next == '‍' || last == '‍':
		return false // inside a grapheme
	case unicode.IsSpace(next):
		return true
	case inNoSpaceScript(last) || inNoSpaceScript(next):
		return true
	case unicode.IsPunct(next) || unicode.IsSymbol(next):
		// An apostrophe, a hyphen or a point between two word characters stays inside the word
		// (don't, well-known, 3.14).
		after, _ := utf8.DecodeRuneInString(rest[size:])
		return !(isInnerPunct(next) && isWordRune(last) && isWordRune(after))
	case unicode.IsPunct(last) || unicode.IsSymbol(last):
		// Cutting right after an apostrophe, hyphen or point inside a word splits the word too
		// (don', 3.). A comma or colon ends a clause, so a cut after it is fine (Hello,world).
		before, _ := utf8.DecodeLastRuneInString(h[:len(h)-utf8.RuneLen(last)])
		return !(isInnerPunct(last) && last != ',' && last != ':' && isWordRune(next) && isWordRune(before))
	}
	return false
}

func isInnerPunct(r rune) bool {
	switch r {
	case '\'', '’', '-', '.', ',', ':', '·':
		return true
	}
	return false
}
