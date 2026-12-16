// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voice

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
)

// The edges of approvals by voice (ADR 0038 M14) that the session tests do not reach.

// The approval questions a turn waits for are bounded: the oldest goes first.
func TestTheApprovalQuestionsAwaitedAreBounded(t *testing.T) {
	h := newHeardMarks(nil, slog.New(slog.DiscardHandler))
	for i := range markMemory + 1 {
		h.reading(fmt.Sprintf("q%d", i), true)
	}
	got := h.approvalsPending()
	if len(got) != markMemory || got[0] != "q1" || got[markMemory-1] != fmt.Sprintf("q%d", markMemory) {
		t.Fatalf("%d awaited, first %q, want %d from q1", len(got), got[0], markMemory)
	}
}

// An approval question read and then not spoken is no longer awaited by a turn.
func TestAnApprovalQuestionNotSpokenIsNotAwaited(t *testing.T) {
	h := newHeardMarks(nil, slog.New(slog.DiscardHandler))
	h.reading("q", true)
	h.reading("other", true)
	h.notSpoken("q")
	if got := h.approvalsPending(); len(got) != 1 || got[0] != "other" {
		t.Fatalf("awaited %q, want only other", got)
	}
}

// A protected message is protected also when it is fully written and still playing out, and no longer once it has played.
func TestAProtectedMessageIsProtectedUntilItHasPlayedOut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, _, stop := startPlayout(t)
		defer stop()
		m, err := p.begin()
		if err != nil {
			t.Fatal(err)
		}
		m.setProtected(true)
		if err := m.append(tagged(1, 200*testMS)); err != nil {
			t.Fatal(err)
		}
		m.end()
		sleep(150 * time.Millisecond)
		p.mu.Lock()
		draining := len(p.draining) == 1 && len(p.queue) == 0
		p.mu.Unlock()
		if !draining {
			t.Fatal("setup: the message is not fully written and playing out")
		}
		if !p.protectedPlaying(time.Now()) {
			t.Error("a fully written protected message that still plays is not protected")
		}
		sleep(100 * time.Millisecond)
		if p.protectedPlaying(time.Now()) {
			t.Error("a protected message that has played out is still protected")
		}
	})
}

// failingSTT is a recognizer with Busy whose stream the test can break: its writes fail, or its transcripts end.
type failingSTT struct {
	ch        chan Transcript
	close     sync.Once
	failWrite atomic.Bool
}

func (s *failingSTT) Open(ctx context.Context, _ STTOptions) (STTStream, error) {
	context.AfterFunc(ctx, s.end)
	return s, nil
}

func (s *failingSTT) end() { s.close.Do(func() { close(s.ch) }) }

func (s *failingSTT) Write([]int16) error {
	if s.failWrite.Load() {
		return errors.New("the recognizer is gone")
	}
	return nil
}

func (s *failingSTT) Transcripts() <-chan Transcript { return s.ch }
func (*failingSTT) Close() error                     { return nil }
func (*failingSTT) Busy() bool                       { return false }

// A recognizer that fails within the margin after the question played in full makes the marker "unknown", although the call's audio
// covered the whole window. The session ends on the failure; the one marker is sent by the end of the session, not before the window
// is over.
func TestARecognizerFailingWithinTheMarginGivesUnknown(t *testing.T) {
	for name, fail := range map[string]func(*failingSTT){
		"its writes fail":     func(s *failingSTT) { s.failWrite.Store(true) },
		"its transcripts end": func(s *failingSTT) { s.end() },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				stt := &failingSTT{ch: make(chan Transcript)}
				j := &markJournal{choiceConversation: &choiceConversation{}}
				r := &bargeRig{
					t:    t,
					call: &sessionCall{playoutFake: &playoutFake{start: time.Now()}, done: make(chan struct{})},
					tts:  &gateTTS{calls: make(chan *synthCall, 100)},
					conv: chanConversation{msgs: make(chan client.Message)},
					log:  &logBuffer{},
				}
				j.chanConversation = r.conv
				r.s = &Session{
					Conversation: featureJournal{j}, STT: stt, TTS: r.tts, Transport: r.call, Quiet: 50 * time.Millisecond,
					Log: slog.New(slog.NewTextHandler(r.log, nil)),
				}
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				ended := make(chan error, 1)
				go func() { ended <- r.s.Run(ctx) }()
				synctest.Wait()
				stopAudio := silence(r) // the call's audio goes on all the time
				defer stopAudio()

				started := playApproval(r)
				sleep(500*time.Millisecond + spokeMargin/2) // played out; within the margin
				fail(stt)
				sleep(heardWait + time.Second)
				select {
				case err := <-ended:
					if err == nil {
						t.Error("the session ended without the recognizer's failure")
					}
				default:
					t.Fatal("the session did not end on the recognizer's failure")
				}
				m := j.marks()
				if len(m) != 1 || m[0].eventID != "ev-a" {
					t.Fatalf("markers %+v, want exactly one of ev-a", m)
				}
				if m[0].heard.SpokeBeforeEnd != protocol.SpokeUnknown {
					t.Errorf("spoke_before_end %q, want unknown", m[0].heard.SpokeBeforeEnd)
				}
				if after := m[0].at.Sub(started); after < 500*time.Millisecond+spokeMargin {
					t.Errorf("the marker went out %v after the playout began, before its window was over", after)
				}
			})
		})
	}
}
