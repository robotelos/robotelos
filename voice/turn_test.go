// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voice

import (
	"sync"
	"testing"
	"time"
)

type turns struct {
	mu  sync.Mutex
	got []string
}

func (t *turns) add(s string) { t.mu.Lock(); t.got = append(t.got, s); t.mu.Unlock() }
func (t *turns) list() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]string(nil), t.got...)
}

func TestPhrasesOfOneBreathBecomeOneTurn(t *testing.T) {
	var got turns
	b := &TurnBuilder{Quiet: 120 * time.Millisecond, OnTurn: got.add}
	b.Add(Transcript{Text: "Book a table", Final: true})
	time.Sleep(60 * time.Millisecond) // a pause for a breath: shorter than the quiet time
	b.Add(Transcript{Text: "for two at seven", Final: true})
	time.Sleep(60 * time.Millisecond)
	if len(got.list()) != 0 {
		t.Fatalf("the turn ended while the person was still speaking: %v", got.list())
	}
	time.Sleep(250 * time.Millisecond)
	if l := got.list(); len(l) != 1 || l[0] != "Book a table for two at seven" {
		t.Fatalf("%q", l)
	}
}

func TestInterimSpeechPostponesTheEndOfTheTurn(t *testing.T) {
	var got turns
	b := &TurnBuilder{Quiet: 150 * time.Millisecond, OnTurn: got.add}
	b.Add(Transcript{Text: "Hello", Final: true})
	for range 4 {
		time.Sleep(80 * time.Millisecond)
		b.Add(Transcript{Text: "and then", Final: false}) // still talking
	}
	if len(got.list()) != 0 {
		t.Fatalf("interim speech did not postpone the turn: %v", got.list())
	}
	time.Sleep(300 * time.Millisecond)
	if l := got.list(); len(l) != 1 || l[0] != "Hello" {
		t.Fatalf("%q", l)
	}
}

func TestSeparateStretchesOfSpeechAreSeparateTurns(t *testing.T) {
	var got turns
	b := &TurnBuilder{Quiet: 80 * time.Millisecond, OnTurn: got.add}
	b.Add(Transcript{Text: "first", Final: true})
	time.Sleep(250 * time.Millisecond)
	b.Add(Transcript{Text: "second", Final: true})
	time.Sleep(250 * time.Millisecond)
	if l := got.list(); len(l) != 2 || l[0] != "first" || l[1] != "second" {
		t.Fatalf("%q", l)
	}
}

func TestNoiseAndEmptyTranscriptsMakeNoTurn(t *testing.T) {
	var got turns
	b := &TurnBuilder{Quiet: 50 * time.Millisecond, OnTurn: got.add}
	b.Add(Transcript{Text: "uh", Final: false})
	b.Add(Transcript{Text: "   ", Final: true})
	time.Sleep(200 * time.Millisecond)
	if l := got.list(); len(l) != 0 {
		t.Fatalf("a turn without words: %q", l)
	}
}

func TestFlushEndsTheTurnAtOnceAndStopDropsIt(t *testing.T) {
	var got turns
	b := &TurnBuilder{Quiet: time.Hour, OnTurn: got.add}
	b.Add(Transcript{Text: "bye", Final: true})
	b.Flush()
	if l := got.list(); len(l) != 1 || l[0] != "bye" {
		t.Fatalf("%q", l)
	}
	b.Add(Transcript{Text: "never said", Final: true})
	b.Stop()
	b.Flush()
	if l := got.list(); len(l) != 1 {
		t.Fatalf("a stopped turn was delivered: %q", l)
	}
}
