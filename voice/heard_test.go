// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voice

import (
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
)

// rateMs is the estimated total of a text whose whitespace-collapsed form has n runes: ceil(n * 1000 / 15).
func rateMs(n int) int { return (n*1000 + 14) / 15 }

func TestEstimateHeard(t *testing.T) {
	const greeting = "Hello there, how are you today?" // 31 runes
	for name, tc := range map[string]struct {
		text      string
		played    time.Duration
		total     int
		playedMs  int
		heardText string
	}{
		"nothing played":            {text: greeting, played: 0, total: rateMs(31), playedMs: 0, heardText: ""},
		"within the safety margin":  {text: greeting, played: heardMargin, total: rateMs(31), playedMs: 300, heardText: ""},
		"cut back to a word":        {text: greeting, played: 1300 * time.Millisecond, total: rateMs(31), playedMs: 1300, heardText: "Hello there,"},
		"played above total":        {text: greeting, played: 10 * time.Second, total: rateMs(31), playedMs: rateMs(31), heardText: greeting},
		"negative played":           {text: greeting, played: -time.Second, total: rateMs(31), playedMs: 0, heardText: ""},
		"multi-byte":                {text: "Grüße aus München, schön!", played: time.Second, total: rateMs(25), playedMs: 1000, heardText: "Grüße aus"},
		"no spaces between words":   {text: "今日は良い天気ですね", played: 500 * time.Millisecond, total: rateMs(10), playedMs: 500, heardText: "今日"},
		"one long word":             {text: "Supercalifragilistic", played: time.Second, total: rateMs(20), playedMs: 1000, heardText: ""},
		"empty text":                {text: "", played: time.Second, total: 0, playedMs: 0, heardText: ""},
		"whitespace is not counted": {text: "a" + strings.Repeat(" ", 100) + "b", played: 0, total: rateMs(3), playedMs: 0, heardText: ""},
		"whole text, spaces kept":   {text: "One  two\nthree", played: 10 * time.Second, total: rateMs(13), playedMs: rateMs(13), heardText: "One two three"},
	} {
		t.Run(name, func(t *testing.T) {
			h := estimateHeard(tc.text, tc.played, false)
			if h.TotalMs != tc.total || h.PlayedMs != tc.playedMs || h.HeardText != tc.heardText {
				t.Errorf("%+v, want total %d played %d heard %q", h, tc.total, tc.playedMs, tc.heardText)
			}
			if !h.Interrupted || h.Method != protocol.HeardMethodEstimate {
				t.Errorf("%+v, want interrupted and method estimate", h)
			}
			checkHeardRules(t, tc.text, h)
		})
	}
}

// A message played in full (A4b: a choice question) is heard whole: not interrupted, the whole text, played_ms as measured within
// total_ms. Nothing measured stays nothing.
func TestEstimateHeardOfAFullPlay(t *testing.T) {
	const greeting = "Hello there, how are you today?" // 31 runes
	for name, tc := range map[string]struct {
		text      string
		played    time.Duration
		total     int
		playedMs  int
		heardText string
	}{
		"played in full":           {text: greeting, played: 1300 * time.Millisecond, total: rateMs(31), playedMs: 1300, heardText: greeting},
		"played above total":       {text: greeting, played: 10 * time.Second, total: rateMs(31), playedMs: rateMs(31), heardText: greeting},
		"under a millisecond":      {text: greeting, played: 500 * time.Microsecond, total: rateMs(31), playedMs: 1, heardText: greeting},
		"no audio":                 {text: greeting, played: 0, total: rateMs(31), playedMs: 0, heardText: ""},
		"negative played":          {text: greeting, played: -time.Second, total: rateMs(31), playedMs: 0, heardText: ""},
		"blank text":               {text: "  ", played: time.Second, total: 0, playedMs: 0, heardText: ""},
		"whitespace collapsed":     {text: "One  two\nthree", played: 600 * time.Millisecond, total: rateMs(13), playedMs: 600, heardText: "One two three"},
		"within the safety margin": {text: greeting, played: heardMargin, total: rateMs(31), playedMs: 300, heardText: greeting},
	} {
		t.Run(name, func(t *testing.T) {
			h := estimateHeard(tc.text, tc.played, true)
			if h.TotalMs != tc.total || h.PlayedMs != tc.playedMs || h.HeardText != tc.heardText {
				t.Errorf("%+v, want total %d played %d heard %q", h, tc.total, tc.playedMs, tc.heardText)
			}
			if h.Interrupted || h.Method != protocol.HeardMethodEstimate {
				t.Errorf("%+v, want not interrupted and method estimate", h)
			}
			checkHeardRules(t, tc.text, h)
		})
	}
}

// Every estimate passes the server's checks (ADR 0038 M2), whatever was played.
func TestEstimateHeardAlwaysPassesTheServerChecks(t *testing.T) {
	texts := []string{
		"", " ", "Hi", "Hello there, how are you today?", "don't stop well-known 3.14 now", "Grüße aus München, schön!",
		"今日は良い天気ですね", "été café", "👩‍💻 codes", "a" + strings.Repeat(" ", 100) + "b",
		strings.Repeat("word ", 200),
	}
	for _, text := range texts {
		for played := -100 * time.Millisecond; played <= 20*time.Second; played += 37 * time.Millisecond {
			checkHeardRules(t, text, estimateHeard(text, played, false))
			checkHeardRules(t, text, estimateHeard(text, played, true))
		}
	}
}

func checkHeardRules(t *testing.T, text string, h protocol.HeardContent) {
	t.Helper()
	switch {
	case h.PlayedMs < 0 || h.PlayedMs > h.TotalMs:
		t.Fatalf("%q: played %d of %d", text, h.PlayedMs, h.TotalMs)
	case h.TotalMs > protocol.HeardTotalCapMs(text):
		t.Fatalf("%q: total %d above the cap %d", text, h.TotalMs, protocol.HeardTotalCapMs(text))
	case !protocol.HeardTextIsPrefix(text, h.HeardText):
		t.Fatalf("%q: %q is no word-boundary prefix", text, h.HeardText)
	case h.PlayedMs == 0 && h.HeardText != "":
		t.Fatalf("%q: heard %q with nothing played", text, h.HeardText)
	}
}
