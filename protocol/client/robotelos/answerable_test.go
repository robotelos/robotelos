// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package robotelos

import (
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
)

// As on the server: a choice stops being answerable at its expiry time, and one without a time
// that can be read does not expire.
func TestAnswerableEndsAtTheExpiryTime(t *testing.T) {
	end := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	event := func(expires string) protocol.Event {
		return protocol.Event{Content: []byte(`{"status":"open","responders":["par_a"],"expires_at":"` + expires + `"}`)}
	}
	for name, tc := range map[string]struct {
		e    protocol.Event
		now  time.Time
		want bool
	}{
		"before":     {event(end.Format(time.RFC3339)), end.Add(-time.Second), true},
		"at":         {event(end.Format(time.RFC3339)), end, false},
		"no time":    {event(""), end, true},
		"unreadable": {protocol.Event{Content: []byte(`[`)}, end, false},
	} {
		if _, _, got := answerable(tc.e, "par_a", tc.now); got != tc.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
