// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voice_test

import (
	"testing"
	"time"

	"github.com/robotelos/robotelos/voice"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }

// The stages of a turn, in the order the system goes through them: the person's last words are recognized, the turn waits for the quiet that
// ends it, it is sent, the agent answers, the first audio of the answer is made, and the answer is spoken.
func TestATimelineNamesTheStagesOfATurn(t *testing.T) {
	c := &clock{t: time.Unix(1000, 0)}
	tl := voice.NewTimeline(c.now)
	tl.FinalTranscript() // the last words of the turn were recognized
	c.advance(900 * time.Millisecond)
	tl.TurnSent()
	c.advance(300 * time.Millisecond)
	id := tl.AgentReply()
	c.advance(50 * time.Millisecond)
	tl.SpeakStarted(id)
	c.advance(700 * time.Millisecond)
	tl.FirstAudio(id)
	c.advance(2 * time.Second)
	tl.Spoken(id)

	got := tl.Stages()
	if len(got) != 1 {
		t.Fatalf("%d turns, want 1: %+v", len(got), got)
	}
	want := voice.Stages{Turn: 1, TurnWaitMS: 900, AgentMS: 300, TTSFirstAudioMS: 700, SpeakMS: 2000, FinalAtUnixMS: 1000_000}
	if got[0] != want {
		t.Errorf("stages %+v, want %+v", got[0], want)
	}
}

// Several recognized pieces make one turn: the stage starts at the last one. A second turn is a second row. An agent message that answers
// no turn (the agent speaks first) and a turn that is not answered yet leave a stage out as zero, never a wrong number.
func TestATimelineKeepsTurnsApartAndNeverInventsAStage(t *testing.T) {
	c := &clock{t: time.Unix(2000, 0)}
	tl := voice.NewTimeline(c.now)
	tl.FinalTranscript()
	c.advance(400 * time.Millisecond)
	tl.FinalTranscript()
	c.advance(1000 * time.Millisecond)
	tl.TurnSent()
	if got := tl.Stages(); len(got) != 1 || got[0].TurnWaitMS != 1000 || got[0].AgentMS != 0 {
		t.Fatalf("the wait runs from the last recognized piece, and an unanswered turn has no agent time: %+v", got)
	}
	c.advance(200 * time.Millisecond)
	id := tl.AgentReply()
	tl.SpeakStarted(id)
	tl.FirstAudio(id)
	tl.Spoken(id)
	if again := tl.AgentReply(); again != 0 {
		t.Errorf("a second message of the same turn is a stage of nothing: turn %d", again)
	}

	tl.FinalTranscript()
	c.advance(900 * time.Millisecond)
	tl.TurnSent()
	got := tl.Stages()
	if len(got) != 2 || got[0].Turn != 1 || got[1].Turn != 2 || got[1].TurnWaitMS != 900 {
		t.Errorf("two turns: %+v", got)
	}

	other := voice.NewTimeline(c.now)
	if id := other.AgentReply(); id != 0 { // the agent speaks first, no turn of the person
		t.Errorf("an agent message without a turn got turn %d", id)
	}
	other.SpeakStarted(0)
	other.FirstAudio(0)
	if got := other.Stages(); len(got) != 0 {
		t.Errorf("an agent message without a turn is no row: %+v", got)
	}
}

// A timeline is read while the session writes to it from several goroutines.
func TestATimelineIsSafeForConcurrentUse(_ *testing.T) {
	tl := voice.NewTimeline(time.Now)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 200 {
			tl.FinalTranscript()
			tl.TurnSent()
			id := tl.AgentReply()
			tl.SpeakStarted(id)
			tl.FirstAudio(id)
			tl.Spoken(id)
		}
	}()
	for range 200 {
		_ = tl.Stages()
	}
	<-done
}
