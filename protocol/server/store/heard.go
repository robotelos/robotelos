// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"slices"

	"github.com/robotelos/robotelos/protocol"
)

// IsHeardMarkerOf reports whether e is a robotelos.heard event related to the message by
// robotelos.annotation. A stores uses it to implement Reader.HeardMarkers.
func IsHeardMarkerOf(e protocol.Event, messageEventID string) bool {
	return e.Type == protocol.TypeHeard && slices.Contains(e.Relations, protocol.Relation{EventID: messageEventID, RelType: protocol.RelAnnotation})
}

// LatestPerSender keeps, of events in sequence order, the last event of every sender, and returns
// them in sequence order. This is the dedup rule of ADR 0038 M4; the sequence breaks every tie.
func LatestPerSender(events []StoredEvent) []StoredEvent {
	last := map[string]int{}
	for i, st := range events {
		last[st.Event.Sender] = i
	}
	out := make([]StoredEvent, 0, len(last))
	for i, st := range events {
		if last[st.Event.Sender] == i {
			out = append(out, st)
		}
	}
	return out
}
