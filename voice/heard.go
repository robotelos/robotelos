// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voice

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/robotelos/robotelos/protocol"
)

// The heard marker of a message the session cut off (ADR 0038 M2, M5, M6; design-voice-barge-in.md 4.2).
const (
	// speakingRate is the agent's estimated speaking rate in characters per second. total_ms is estimated from it for the whole text,
	// because an interrupt stops the synthesis and the audio made so far is only a part (owner decision of 2026-12-09 on issue #198: a
	// fixed rate of about 15, to be calibrated on real audio later).
	speakingRate = 15
	// heardMargin is taken off the played time before heard_text is chosen ("less a safety margin", design 4.2, which gives no number).
	// played_ms counts whole frames, the silence that pads the last one included, and the listener's jitter buffer is not seen.
	heardMargin = 300 * time.Millisecond
)

// estimateHeard is the marker of a message with text of which played was heard before it was cut off. Whitespace is collapsed as the
// server does before it counts runes. total_ms never exceeds the server's cap, played_ms is within [0, total_ms], and heard_text is the
// longest word-boundary prefix within the played share less heardMargin. method is set here as well, although the client sets it too.
//
// full is a message played out in full (A4b: a choice question): it is not interrupted, heard_text is the whole text, and played_ms is
// the measured time within total_ms, at least 1 when any audio was played. The audio can be shorter than the rate's estimate, so
// played_ms may stay below total_ms. A message without audio or without words keeps played_ms 0 and an empty heard_text.
func estimateHeard(text string, played time.Duration, full bool) protocol.HeardContent {
	flat := strings.Join(strings.Fields(text), " ")
	runes := utf8.RuneCountInString(flat)
	total := min((runes*1000+speakingRate-1)/speakingRate, protocol.HeardTotalCapMs(text))
	if full {
		h := protocol.HeardContent{TotalMs: total, Method: protocol.HeardMethodEstimate}
		if played > 0 && total > 0 {
			h.PlayedMs = min(max(int(played.Milliseconds()), 1), total)
			h.HeardText = flat
		}
		return h
	}
	return protocol.HeardContent{
		Interrupted: true,
		PlayedMs:    min(max(int(played.Milliseconds()), 0), total),
		TotalMs:     total,
		HeardText:   heardPrefix(text, flat, runes, played-heardMargin, total),
		Method:      protocol.HeardMethodEstimate,
	}
}

// heardPrefix is the longest prefix of flat, the collapsed text of runes runes, that ends at a word boundary of text and holds at most
// the share heard/total of its runes.
func heardPrefix(text, flat string, runes int, heard time.Duration, total int) string {
	if heard <= 0 || total == 0 {
		return ""
	}
	limit := int(int64(runes) * heard.Milliseconds() / int64(total))
	if limit >= runes {
		return flat
	}
	end := 0
	for range limit {
		_, size := utf8.DecodeRuneInString(flat[end:])
		end += size
	}
	for end > 0 {
		if cut := strings.TrimRight(flat[:end], " "); cut != "" && protocol.HeardTextIsPrefix(text, cut) {
			return cut
		}
		_, size := utf8.DecodeLastRuneInString(flat[:end])
		end -= size
	}
	return ""
}
