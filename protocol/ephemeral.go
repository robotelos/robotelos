// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package protocol

import (
	"encoding/json"
	"errors"
	"fmt"
)

// Ephemeral frames (proposal section 6.4, INV-12): live information for the clients that
// are listening at this moment. An ephemeral frame has no cursor, is never part of a
// snapshot, is never replayed after a resume, and is never a business fact. A client that
// was not connected simply does not get it; the committed events repair anything that matters.
const (
	// PushEphemeral is the push kind of an ephemeral frame.
	PushEphemeral = "ephemeral"

	// FeatureEphemeralFrames is the server feature and the agreed capability name.
	FeatureEphemeralFrames = "ephemeral_frames"

	// EphemeralProgress is a short status line about work that is running: "I found a
	// table and am booking it now." Its data is ProgressData. Other kinds (typing,
	// partial_transcript, token_delta) are named in the proposal and not built yet.
	EphemeralProgress = "progress"

	// MaxEphemeralDataBytes bounds the data of one frame. It leaves room to carry a frame
	// across processes in a notification payload.
	MaxEphemeralDataBytes = 4096
)

// EphemeralFrame is the body of an "ephemeral" push.
type EphemeralFrame struct {
	ConversationID string `json:"conversation_id"`
	// Kind says what the data means: progress.
	Kind string `json:"kind"`
	// Key identifies the frame, for example "<run>/<milestone>". A producer sends one key
	// once; a client may drop a repeat of a key it already showed.
	Key  string          `json:"key"`
	Data json.RawMessage `json:"data,omitempty"`
}

// ProgressData is the data of a progress frame. The text is written once, by the
// producer, and is the same for every client.
type ProgressData struct {
	Text string `json:"text"`
}

// Validate checks a frame before it is published.
func (f EphemeralFrame) Validate() error {
	switch {
	case f.ConversationID == "":
		return errors.New("ephemeral frame: no conversation")
	case f.Kind != EphemeralProgress:
		return fmt.Errorf("ephemeral frame: unknown kind %q", f.Kind)
	case f.Key == "" || len(f.Key) > 256:
		return errors.New("ephemeral frame: the key must be 1 to 256 characters")
	case len(f.Data) > MaxEphemeralDataBytes:
		return fmt.Errorf("ephemeral frame: %d bytes of data, the limit is %d", len(f.Data), MaxEphemeralDataBytes)
	}
	if f.Kind == EphemeralProgress {
		var p ProgressData
		if err := json.Unmarshal(f.Data, &p); err != nil || p.Text == "" {
			return errors.New("ephemeral frame: a progress frame carries {\"text\": ...}")
		}
	}
	return nil
}

// Progress returns the data of a progress frame.
func (f EphemeralFrame) Progress() (ProgressData, bool) {
	var p ProgressData
	if f.Kind != EphemeralProgress || json.Unmarshal(f.Data, &p) != nil {
		return ProgressData{}, false
	}
	return p, true
}

// clientCapabilities is the part of the client's capabilities the server reads.
type clientCapabilities struct {
	Delivery struct {
		Ephemeral bool `json:"ephemeral"`
	} `json:"delivery"`
}

// WantsEphemeral reports whether the client asked for ephemeral frames
// (capabilities.delivery.ephemeral).
func (r InitializeRequest) WantsEphemeral() bool {
	var c clientCapabilities
	return len(r.Capabilities) > 0 && json.Unmarshal(r.Capabilities, &c) == nil && c.Delivery.Ephemeral
}

// EphemeralCapabilities is the client capability that asks for ephemeral frames.
func EphemeralCapabilities() json.RawMessage {
	return json.RawMessage(`{"delivery":{"ephemeral":true}}`)
}
