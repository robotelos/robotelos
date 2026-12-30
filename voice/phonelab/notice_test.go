// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package phonelab

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/voice"
)

const (
	noticeFrame = voice.TTSRate / 50
	queueRoom   = 12 // as the playout queue of voice/rtp
)

var errQueueFull = errors.New("rtp: playout queue is full")

type stallMode int

const (
	producerStalls stallMode = iota // the sender kept ticking
	processStalls                   // the sender stalled too, and its ticker delivers only one late tick
)

// queueLeg is a leg with the playout queue of the real RTP transport: it holds 12 frames and sends one every 20 ms.
type queueLeg struct {
	mode    stallMode
	stalls  map[int]time.Duration // by the number of the Play call, from 1
	refusal error                 // refuses every Play

	mu       sync.Mutex
	calls    int
	queued   int
	peak     int
	refused  int
	last     time.Time
	accepted [][]int16
}

func (*queueLeg) Join(context.Context) error      { return nil }
func (*queueLeg) SetAudioHandler(func([]int16))   {}
func (*queueLeg) Interrupt()                      {}
func (*queueLeg) SendCaption(voice.Caption) error { return nil }
func (*queueLeg) Done() <-chan struct{}           { return nil }
func (*queueLeg) Close() error                    { return nil }

func (l *queueLeg) Play(pcm []int16) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.refusal != nil {
		return l.refusal
	}
	if l.last.IsZero() {
		l.last = time.Now()
	}
	sent := int(time.Since(l.last) / frameTime)
	l.queued = max(0, l.queued-sent)
	l.last = l.last.Add(time.Duration(sent) * frameTime)
	l.calls++
	if l.queued >= queueRoom {
		l.refused++
		return errQueueFull
	}
	l.queued++
	l.peak = max(l.peak, l.queued)
	l.accepted = append(l.accepted, slices.Clone(pcm))
	if stall := l.stalls[l.calls]; stall > 0 {
		time.Sleep(stall)
		if l.mode == processStalls {
			l.queued = max(0, l.queued-1)
			l.last = time.Now()
		}
	}
	return nil
}

// noticeSpeech is speech of n frames, each with its number in its first sample.
func noticeSpeech(n int) []int16 {
	pcm := make([]int16, n*noticeFrame)
	for i := range n {
		pcm[i*noticeFrame] = int16(i + 1)
	}
	return pcm
}

func checkWholeNotice(t *testing.T, l *queueLeg, n int) {
	t.Helper()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.refused != 0 {
		t.Errorf("the queue refused %d frames", l.refused)
	}
	if len(l.accepted) != n {
		t.Fatalf("the leg has %d frames, want %d", len(l.accepted), n)
	}
	for i, frame := range l.accepted {
		if len(frame) != noticeFrame || frame[0] != int16(i+1) {
			t.Fatalf("frame %d is frame %d of %d samples", i+1, frame[0], len(frame))
		}
	}
}

func TestTheNoticeSurvivesAStall(t *testing.T) {
	const frames, stall = 80, 400 * time.Millisecond
	for name, mode := range map[string]stallMode{"only the producer": producerStalls, "the whole process": processStalls} {
		t.Run(name, func(t *testing.T) {
			l := &queueLeg{mode: mode, stalls: map[int]time.Duration{10: stall, 25: stall, 40: stall, 55: stall}}
			if err := play(context.Background(), l, noticeSpeech(frames)); err != nil {
				t.Fatalf("play: %v", err)
			}
			checkWholeNotice(t, l, frames)
			l.mu.Lock()
			defer l.mu.Unlock()
			t.Logf("peak depth %d", l.peak)
			// Three frames ahead, the one due now and two of jitter. A backlog that grows with every stall fails this.
			if l.peak > 6 {
				t.Errorf("the queue held %d frames, want at most 6", l.peak)
			}
		})
	}
}

func TestTheNoticeKeepsItsPaceWithoutAStall(t *testing.T) {
	const frames, ahead = 80, 3
	l := &queueLeg{}
	began := time.Now()
	if err := play(context.Background(), l, noticeSpeech(frames)); err != nil {
		t.Fatalf("play: %v", err)
	}
	took := time.Since(began)
	checkWholeNotice(t, l, frames)
	if want := (frames-ahead-1)*frameTime - 5*time.Millisecond; took < want {
		t.Errorf("the notice took %v, want at least %v", took, want)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	t.Logf("peak depth %d, took %v", l.peak, took)
}

func TestARefusedNoticeStillEndsTheSetup(t *testing.T) {
	refusal := errors.New("rtp: join before playout")
	err := play(context.Background(), &queueLeg{refusal: refusal}, noticeSpeech(5))
	if !errors.Is(err, refusal) || !strings.Contains(err.Error(), "phonelab: play the notice") {
		t.Fatalf("play: %v", err)
	}
}

func TestTheNoticeStopsWhenTheCallEnds(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if err := play(ctx, &queueLeg{}, noticeSpeech(80)); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("play: %v", err)
	}
}
