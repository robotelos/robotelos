// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voice

import (
	"context"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/client"
)

// firstAudioCall is a call and a voice service in one: it measures the wall-clock time from the moment the voice service hands over the
// first audio of a message until that audio reaches Transport.Play.
type firstAudioCall struct {
	done  chan struct{}
	chunk []int16
	first chan time.Duration

	mu      sync.Mutex
	emitted time.Time
	waiting bool
}

func (c *firstAudioCall) Join(context.Context) error    { return nil }
func (c *firstAudioCall) SetAudioHandler(func([]int16)) {}
func (c *firstAudioCall) Interrupt()                    {}
func (c *firstAudioCall) SendCaption(Caption) error     { return nil }
func (c *firstAudioCall) Done() <-chan struct{}         { return c.done }
func (c *firstAudioCall) Close() error                  { return nil }

func (c *firstAudioCall) Play([]int16) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.waiting {
		c.waiting = false
		c.first <- time.Since(c.emitted)
	}
	return nil
}

func (c *firstAudioCall) Synthesize(_ context.Context, _ string, _ TTSOptions, emit func([]int16) error) error {
	c.mu.Lock()
	c.emitted, c.waiting = time.Now(), true
	c.mu.Unlock()
	return emit(c.chunk)
}

// BenchmarkFirstAudioWithoutBargeIn measures the time from the voice service's first audio of a message to Transport.Play, with barge-in
// off (issue #381, acceptance 6). sec/op is the time from the delivered message to its first Play; first-play-ns/op the part from the first
// audio to Play, as fine as the machine's clock is (coarse on Windows). The rest of an iteration waits for the audio to be played.
func BenchmarkFirstAudioWithoutBargeIn(b *testing.B) {
	call := &firstAudioCall{done: make(chan struct{}), chunk: make([]int16, 100*TTSRate/1000), first: make(chan time.Duration, 1)}
	conv := chanConversation{msgs: make(chan client.Message)}
	s := &Session{Conversation: conv, STT: silentSTT{}, TTS: call, Transport: call, Log: slog.New(slog.DiscardHandler)}
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	go func() { ended <- s.Run(ctx) }()
	defer func() {
		cancel()
		if err := <-ended; err != nil {
			b.Error(err)
		}
	}()
	var total time.Duration
	n := 0
	for b.Loop() {
		conv.msgs <- agentMessage("hello")
		total += <-call.first
		n++
		b.StopTimer()
		time.Sleep(150 * time.Millisecond) // the 100 ms of audio are played
		b.StartTimer()
	}
	b.ReportMetric(float64(total.Nanoseconds())/float64(n), "first-play-ns/op")
}
