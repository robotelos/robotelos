// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package protocol

import (
	"errors"
	"testing"
)

func frame(seq uint64, typ string, stateKey *string) Frame {
	return Frame{
		Type: "frame", Cursor: Cursor{ProjectionID: "v", Epoch: "e1", Sequence: seq},
		Event: Event{EventID: "evt", Type: typ, StateKey: stateKey},
	}
}

func TestViewApplyFrame(t *testing.T) {
	var v View
	v.ApplySnapshot(Snapshot{Cursor: Cursor{Sequence: 2}})
	key := "k"

	if ok, err := v.ApplyFrame(frame(2, TypeMessage, nil)); ok || err != nil {
		t.Fatalf("a duplicate must be ignored: %v, %v", ok, err)
	}
	if ok, err := v.ApplyFrame(frame(3, TypeMessage, nil)); !ok || err != nil {
		t.Fatalf("next frame: %v, %v", ok, err)
	}
	if _, err := v.ApplyFrame(frame(5, TypeMessage, nil)); !errors.Is(err, ErrGap) {
		t.Fatalf("a skipped sequence must be a gap, got %v", err)
	}
	if ok, _ := v.ApplyFrame(frame(4, TypeParticipant, &key)); !ok {
		t.Fatal("state frame not applied")
	}
	if len(v.Timeline) != 1 || len(v.State) != 1 || v.Cursor.Sequence != 4 {
		t.Fatalf("view = %+v", v)
	}
}

func TestCommandDigestIgnoresKeyOrderAndCommandID(t *testing.T) {
	a := Command{CommandID: "1", Type: "t", Content: []byte(`{"a":1,"b":[1,2]}`)}
	b := Command{CommandID: "2", Type: "t", Content: []byte(`{ "b":[1,2], "a":1 }`)}
	da, _ := CommandDigest(a)
	db, _ := CommandDigest(b)
	if da != db {
		t.Fatalf("digests differ: %s vs %s", da, db)
	}
	c := Command{CommandID: "1", Type: "t", Content: []byte(`{"a":2,"b":[1,2]}`)}
	if dc, _ := CommandDigest(c); dc == da {
		t.Fatal("different payloads must differ")
	}
}
