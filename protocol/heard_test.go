// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package protocol_test

import (
	"testing"

	"github.com/robotelos/robotelos/protocol"
)

func TestMessageTextJoinsTheTextPartsWithOneSpace(t *testing.T) {
	data := []byte(`{"a":1}`)
	got := protocol.MessageText([]protocol.Part{
		protocol.TextPart("Hello"), {Data: data}, {URL: "https://example.com"}, protocol.TextPart("world"),
	})
	if got != "Hello world" {
		t.Fatalf("got %q", got)
	}
	if protocol.MessageText(nil) != "" {
		t.Fatal("no parts, no text")
	}
}

func TestHeardTextIsPrefix(t *testing.T) {
	cases := []struct {
		name, message, heard string
		want                 bool
	}{
		{"empty heard text is a prefix of anything", "Hello world", "", true},
		{"empty heard text of an empty message", "", "", true},
		{"whole message", "Hello world", "Hello world", true},
		{"first word", "Hello world", "Hello", true},
		{"first word with trailing space", "Hello world", "Hello ", true},
		{"ends inside a word", "Hello world", "Hello wor", false},
		{"ends inside the first word", "Hello world", "Hel", false},
		{"not a prefix", "Hello world", "world", false},
		{"longer than the message", "Hello", "Hello world", false},
		{"newline lost between sentences", "One.\nTwo three.", "One. Two", true},
		{"spacing collapsed in the message", "One  \t two   three", "One two", true},
		{"spacing collapsed in the heard text", "One two three", "One   two", true},
		{"newline in the heard text", "One two three", "One\ntwo", true},
		{"ends before punctuation", "Hello, world", "Hello", true},
		{"ends after punctuation without a space", "Hello,world", "Hello,", true},
		{"ends before a sentence stop", "Wait. Then go.", "Wait", true},
		{"apostrophe inside a word", "don't go", "don", false},
		{"hyphen inside a word", "well-known fact", "well", false},
		{"decimal point inside a number", "pi is 3.14 today", "pi is 3", false},
		{"cut after the apostrophe", "don't go", "don'", false},
		{"cut after the decimal point", "pi is 3.14 today", "pi is 3.", false},
		{"abbreviation point before a space", "Mr. Smith", "Mr.", true},
		{"decimal number whole", "pi is 3.14 today", "pi is 3.14", true},
		{"cjk may end at any rune", "今日は天気がいい", "今日は天", true},
		{"cjk prefix that differs", "今日は天気がいい", "今日は雨", false},
		{"thai may end at any rune", "สวัสดีครับ", "สวัสดี", true},
		{"hiragana and katakana", "コンニチハ", "コンニ", true},
		{"latin followed by cjk", "OK今日は", "OK", true},
		{"a combining mark is not split off", "e\u0301cole", "e", false},
		{"a word with a combining mark, whole", "e\u0301cole la", "e\u0301cole", true},
		{"a word with a combining mark, cut after the mark", "e\u0301cole", "e\u0301", false},
		{"a combining mark in a cjk text is not split off", "か\u3099き", "か", false},
		{"zero width joiner is not split", "👨\u200d👩 family", "👨", false},
		{"unicode word", "Grüße aus Köln", "Grüße aus", true},
		{"unicode word cut inside", "Grüße aus Köln", "Grüße aus Kö", false},
		{"invalid utf-8 in the heard text", "Hello world", "Hello\xff", false},
		{"invalid utf-8 alone", "Hello world", "\xff", false},
		{"invalid utf-8 in the message", "Hello\xff world", "Hello", false},
		{"case matters", "Hello world", "hello", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := protocol.HeardTextIsPrefix(c.message, c.heard); got != c.want {
				t.Fatalf("HeardTextIsPrefix(%q, %q) = %v, want %v", c.message, c.heard, got, c.want)
			}
		})
	}
}

func TestHeardTotalCapCountsRunesOfTheNormalisedText(t *testing.T) {
	cases := []struct {
		name, text string
		want       int
	}{
		{"empty text still has the slack", "", 2000},
		{"ascii", "Hello", 5*500 + 2000},
		{"whitespace is collapsed", "a \n\t  b", 3*500 + 2000},
		{"runes, not bytes", "今日は", 3*500 + 2000},
		{"combining mark counts as a rune", "e\u0301", 2*500 + 2000},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := protocol.HeardTotalCapMs(c.text); got != c.want {
				t.Fatalf("cap(%q) = %d, want %d", c.text, got, c.want)
			}
		})
	}
}
