// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package protocol

// RunIDBaggageKey is the one W3C Baggage member the protocol accepts. A load test
// run names itself with it, and the server puts it on the request span.
const RunIDBaggageKey = "robotelos.load.run.id"

const (
	// MaxRunIDLen is the longest run id a server accepts.
	MaxRunIDLen = 128
	// MaxBaggageBytes is the longest baggage string a server parses.
	MaxBaggageBytes = 1024
)

// ValidRunID reports whether id may travel as the run id member: 1 to MaxRunIDLen
// bytes of [A-Za-z0-9._-]. Anything else is ignored by a server, never rejected.
func ValidRunID(id string) bool {
	if id == "" || len(id) > MaxRunIDLen {
		return false
	}
	for i := range len(id) {
		c := id[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '.', c == '_', c == '-':
		default:
			return false
		}
	}
	return true
}
