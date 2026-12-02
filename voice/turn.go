// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voice

import (
	"strings"
	"sync"
	"time"
)

// DefaultQuiet is how long the person must be silent before what they said counts as one turn.
const DefaultQuiet = 900 * time.Millisecond

// TurnBuilder joins the final transcripts of one stretch of speech into one turn. A
// recognizer finalizes phrase by phrase; a person who pauses for a breath has not finished.
// The turn ends when nothing new has been heard for Quiet. This is the first, simple
// endpointing of the gateway; turn detection by meaning and barge-in come with slice V3.
type TurnBuilder struct {
	Quiet time.Duration // zero selects DefaultQuiet
	// OnTurn receives the finished turn. It is called from a timer goroutine.
	OnTurn func(text string)

	mu    sync.Mutex
	parts []string
	timer *time.Timer
}

// Add takes what the recognizer heard. Any transcript, interim or final, shows the person
// is still speaking and postpones the end of the turn.
func (b *TurnBuilder) Add(t Transcript) {
	b.mu.Lock()
	defer b.mu.Unlock()
	text := strings.TrimSpace(t.Text)
	if t.Final && text != "" {
		b.parts = append(b.parts, text)
	}
	if len(b.parts) == 0 && !t.Final {
		return // an interim guess before any phrase is final does not start a turn
	}
	quiet := b.Quiet
	if quiet <= 0 {
		quiet = DefaultQuiet
	}
	if b.timer == nil {
		b.timer = time.AfterFunc(quiet, b.fire)
	} else {
		b.timer.Reset(quiet)
	}
}

func (b *TurnBuilder) fire() {
	b.mu.Lock()
	text := strings.Join(b.parts, " ")
	b.parts = nil
	b.mu.Unlock()
	if text != "" && b.OnTurn != nil {
		b.OnTurn(text)
	}
}

// Flush ends the turn now, for example when the call ends.
func (b *TurnBuilder) Flush() {
	b.mu.Lock()
	if b.timer != nil {
		b.timer.Stop()
	}
	b.mu.Unlock()
	b.fire()
}

// Stop drops a turn that has not ended.
func (b *TurnBuilder) Stop() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.timer != nil {
		b.timer.Stop()
	}
	b.parts = nil
}
