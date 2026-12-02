// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package protocol

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// ErrGap means a frame did not follow the cursor contiguously; the client
// must resubscribe (resnapshot).
var ErrGap = errors.New("protocol: gap in view sequence")

// StateKey identifies a state event slot.
type StateKey struct {
	Type string
	Key  string
}

// View is the client-side reducer: the current state plus the ordered
// timeline of one conversation. One reducer serves every client.
type View struct {
	Cursor   Cursor
	State    map[StateKey]Event
	Timeline []Event
	loaded   bool
}

// Loaded reports whether a snapshot has been applied.
func (v *View) Loaded() bool { return v.loaded }

// ApplySnapshot replaces the view with a snapshot.
func (v *View) ApplySnapshot(s Snapshot) {
	v.Cursor = s.Cursor
	v.State = make(map[StateKey]Event, len(s.State))
	for _, e := range s.State {
		v.State[keyOf(e)] = e
	}
	v.Timeline = append([]Event(nil), s.Timeline.Events...)
	v.loaded = true
}

// ApplyResume records a successful resume at cursor c on an existing view.
func (v *View) ApplyResume(c Cursor) { v.Cursor = c }

// ApplyFrame applies the next frame. A frame at or before the cursor is a
// duplicate and is ignored (false, nil); a frame beyond cursor+1 is a gap.
func (v *View) ApplyFrame(f Frame) (applied bool, err error) {
	switch {
	case f.Cursor.Sequence <= v.Cursor.Sequence:
		return false, nil
	case f.Cursor.Sequence != v.Cursor.Sequence+1:
		return false, fmt.Errorf("%w: have %d, got %d", ErrGap, v.Cursor.Sequence, f.Cursor.Sequence)
	}
	if v.State == nil {
		v.State = map[StateKey]Event{}
	}
	if f.Event.IsState() {
		v.State[keyOf(f.Event)] = f.Event
	} else {
		v.Timeline = append(v.Timeline, f.Event)
	}
	v.Cursor = f.Cursor
	return true, nil
}

func keyOf(e Event) StateKey {
	k := StateKey{Type: e.Type}
	if e.StateKey != nil {
		k.Key = *e.StateKey
	}
	return k
}

// NewID returns a time-ordered opaque identifier with the given prefix.
func NewID(prefix string) string {
	var b [16]byte
	ms := uint64(time.Now().UnixMilli())
	for i := 5; i >= 0; i-- {
		b[i] = byte(ms)
		ms >>= 8
	}
	if _, err := rand.Read(b[6:]); err != nil {
		panic("protocol: no randomness: " + err.Error())
	}
	return prefix + "_" + hex.EncodeToString(b[:])
}

// CommandDigest returns a digest of the canonical payload of a command, used
// to tell a retry from a conflicting reuse of a command_id. The command_id
// itself is not part of the payload. Object keys are sorted (encoding/json
// sorts map keys); full RFC 8785 number canonicalization is not implemented.
func CommandDigest(c Command) (string, error) {
	canon := func(raw json.RawMessage) (any, error) {
		if len(raw) == 0 {
			return nil, nil
		}
		var v any
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&v); err != nil {
			return nil, fmt.Errorf("decode command JSON: %w", err)
		}
		return v, nil
	}
	target, err := canon(c.Target)
	if err != nil {
		return "", fmt.Errorf("canonicalize target: %w", err)
	}
	content, err := canon(c.Content)
	if err != nil {
		return "", fmt.Errorf("canonicalize content: %w", err)
	}
	b, err := json.Marshal(map[string]any{
		"type":            c.Type,
		"conversation_id": c.ConversationID,
		"target":          target,
		"content":         content,
	})
	if err != nil {
		return "", fmt.Errorf("marshal canonical payload: %w", err)
	}
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}
