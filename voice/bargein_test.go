// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voice

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
)

// sessionCall is the call of a session under test: what is written to it is recorded by playoutFake.
type sessionCall struct {
	*playoutFake
	done        chan struct{}
	onInterrupt func()
	handler     func([]int16) // guarded by playoutFake.mu
}

func (c *sessionCall) Join(context.Context) error { return nil }
func (c *sessionCall) SendCaption(Caption) error  { return nil }
func (c *sessionCall) Done() <-chan struct{}      { return c.done }
func (c *sessionCall) Close() error               { return nil }

func (c *sessionCall) SetAudioHandler(h func([]int16)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.handler = h
}

// hearAudio is the call delivering the person's audio.
func (c *sessionCall) hearAudio(pcm []int16) {
	c.mu.Lock()
	h := c.handler
	c.mu.Unlock()
	h(pcm)
}

func (c *sessionCall) Interrupt() {
	c.playoutFake.Interrupt()
	if c.onInterrupt != nil {
		c.onInterrupt()
	}
}

type silentSTT struct{}

func (silentSTT) Open(ctx context.Context, _ STTOptions) (STTStream, error) {
	s := silentStream{ch: make(chan Transcript)}
	context.AfterFunc(ctx, func() { close(s.ch) })
	return s, nil
}

type silentStream struct{ ch chan Transcript }

func (silentStream) Write([]int16) error              { return nil }
func (s silentStream) Transcripts() <-chan Transcript { return s.ch }
func (silentStream) Close() error                     { return nil }

type chanConversation struct{ msgs chan client.Message }

func (chanConversation) Send(context.Context, string, ...robotelos.SendOption) error { return nil }

func (chanConversation) MarkHeard(context.Context, string, protocol.HeardContent) error { return nil }

func (c chanConversation) Next(ctx context.Context) (client.Message, error) {
	select {
	case m := <-c.msgs:
		return m, nil
	case <-ctx.Done():
		return client.Message{}, ctx.Err()
	}
}

func agentMessage(text string) client.Message {
	return client.Message{Type: protocol.TypeMessage, Text: text}
}

// synthCall is one call of Synthesize, driven by the test.
type synthCall struct {
	text    string
	ctx     context.Context
	chunks  chan []int16
	emitted chan error
	finish  chan error
}

func (c *synthCall) emit(pcm []int16) error {
	c.chunks <- pcm
	return <-c.emitted
}

// gateTTS hands every call to the test. A deaf one does not end with its context by itself.
type gateTTS struct {
	calls chan *synthCall
	deaf  bool
}

func (g *gateTTS) Synthesize(ctx context.Context, text string, _ TTSOptions, emit func([]int16) error) error {
	c := &synthCall{text: text, ctx: ctx, chunks: make(chan []int16), emitted: make(chan error), finish: make(chan error)}
	g.calls <- c
	done := ctx.Done()
	if g.deaf {
		done = nil
	}
	for {
		select {
		case pcm := <-c.chunks:
			c.emitted <- emit(pcm)
		case err := <-c.finish:
			return err
		case <-done:
			return ctx.Err()
		}
	}
}

type logBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

// problems are the warnings and errors logged so far.
func (l *logBuffer) problems() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []string
	for line := range strings.SplitSeq(l.b.String(), "\n") {
		if strings.Contains(line, "level=WARN") || strings.Contains(line, "level=ERROR") {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

type bargeRig struct {
	t    *testing.T
	s    *Session
	call *sessionCall
	tts  *gateTTS
	conv chanConversation
	log  *logBuffer
	stop func()
}

// newBargeRig starts a session inside the test's bubble and ends it with the test.
func newBargeRig(t *testing.T, bargeIn bool, set ...func(*bargeRig)) *bargeRig {
	t.Helper()
	r := &bargeRig{
		t:    t,
		call: &sessionCall{playoutFake: &playoutFake{start: time.Now()}, done: make(chan struct{})},
		tts:  &gateTTS{calls: make(chan *synthCall, 100)},
		conv: chanConversation{msgs: make(chan client.Message)},
		log:  &logBuffer{},
	}
	r.s = &Session{
		Conversation: r.conv, STT: silentSTT{}, TTS: r.tts, Transport: r.call, BargeIn: bargeIn,
		Log: slog.New(slog.NewTextHandler(r.log, nil)),
	}
	for _, f := range set {
		f(r)
	}
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	go func() { ended <- r.s.Run(ctx) }()
	r.stop = sync.OnceFunc(func() {
		cancel()
		if err := <-ended; err != nil {
			t.Errorf("the session ended with %v", err)
		}
	})
	t.Cleanup(r.stop)
	synctest.Wait()
	return r
}

func (r *bargeRig) say(texts ...string) {
	for _, text := range texts {
		r.conv.msgs <- agentMessage(text)
	}
	synctest.Wait()
}

// next is the synthesis that has started, which must be of the text.
func (r *bargeRig) next(text string) *synthCall {
	r.t.Helper()
	synctest.Wait()
	select {
	case c := <-r.tts.calls:
		if c.text != text {
			r.t.Fatalf("synthesizing %q, want %q", c.text, text)
		}
		return c
	default:
		r.t.Fatalf("%q is not being synthesized", text)
		return nil
	}
}

func (r *bargeRig) noSynthesis() {
	r.t.Helper()
	synctest.Wait()
	select {
	case c := <-r.tts.calls:
		r.t.Fatalf("%q was synthesized, want nothing", c.text)
	default:
	}
}

// speak synthesizes the whole of the next message at once.
func (r *bargeRig) speak(text string, pcm []int16) {
	r.t.Helper()
	c := r.next(text)
	if err := c.emit(pcm); err != nil {
		r.t.Fatalf("emit of %q: %v", text, err)
	}
	c.finish <- nil
	synctest.Wait()
}

// Without barge-in the speech goes through the playout too (issue #381), so that what was played is counted. What matters is kept: one
// synthesis at a time, nothing cancelled or dropped, every message completely and in order. The call now gets paced frames of 20 ms,
// the last of a message padded with silence, instead of the chunks of the synthesis as they came.
func TestSessionWithoutBargeInSpeaksEverythingInOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newBargeRig(t, false)
		r.say("one", "two", "three")
		first := r.next("one")
		if err := first.emit(tagged(1, 700)); err != nil {
			t.Fatal(err)
		}
		r.noSynthesis() // one at a time
		first.finish <- nil
		second := r.next("two")
		r.s.interrupt()
		synctest.Wait()
		if second.ctx.Err() != nil {
			t.Fatal("interrupt cancelled a synthesis with barge-in off")
		}
		if err := second.emit(tagged(2, 100)); err != nil {
			t.Fatal(err)
		}
		second.finish <- nil
		r.speak("three", tagged(3, 900))
		sleep(time.Second)
		for _, w := range r.call.written() {
			if len(w.pcm) != testFrame {
				t.Fatalf("a write of %d samples, want frames of %d", len(w.pcm), testFrame)
			}
		}
		want := slices.Concat(tagged(1, 700), tagged(0, 2*testFrame-700), tagged(2, 100), tagged(0, testFrame-100), tagged(3, 900),
			tagged(0, 2*testFrame-900))
		if !slices.Equal(r.call.samples(), want) {
			t.Error("the spoken audio is not every message completely and in order")
		}
		if n := r.call.interrupted(); n != 0 {
			t.Errorf("Interrupt was called %d times", n)
		}
	})
}

func TestBargeInSpeaksEverythingAndSynthesizesAhead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newBargeRig(t, true)
		start := time.Now()
		r.say("one", "two", "three")
		r.speak("one", tagged(1, 1000*testMS))
		r.speak("two", tagged(2, 1000*testMS+7))
		r.speak("three", tagged(3, 1000*testMS))
		if d := time.Since(start); d != 0 {
			t.Fatalf("synthesis waited %v for playback", d)
		}
		if n := len(r.call.samples()); n > 10*testFrame {
			t.Fatalf("%d samples were in the call at once, want only a short lead", n)
		}
		sleep(4 * time.Second)
		want := slices.Concat(tagged(1, 1000*testMS), tagged(2, 1000*testMS+7), tagged(0, testFrame-7), tagged(3, 1000*testMS))
		if !slices.Equal(r.call.samples(), want) {
			t.Errorf("the call got %d samples, want every message completely and in order (%d)", len(r.call.samples()), len(want))
		}
		if n := r.call.interrupted(); n != 0 {
			t.Errorf("Interrupt was called %d times", n)
		}
		if p := r.log.problems(); p != "" {
			t.Errorf("logged: %s", p)
		}
	})
}

func TestInterruptStopsSpeechAndDropsWhatWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newBargeRig(t, true, func(r *bargeRig) { r.tts.deaf = true })
		r.say("one", "two", "three")
		c := r.next("one")
		if err := c.emit(tagged(1, 1000*testMS)); err != nil {
			t.Fatal(err)
		}
		sleep(200 * time.Millisecond)
		r.s.interrupt()
		synctest.Wait()
		if c.ctx.Err() == nil {
			c.finish <- nil
			t.Fatal("the synthesis was not cancelled")
		}
		heard := len(r.call.samples())
		if err := c.emit(tagged(9, testFrame)); err == nil {
			t.Error("audio of an interrupted message was accepted")
		}
		c.finish <- errors.New("the connection was torn down") // not a context error
		r.noSynthesis()
		sleep(time.Second)
		if got := len(r.call.samples()); got != heard || heard > 16*testFrame {
			t.Errorf("%d samples at the interrupt, %d later", heard, got)
		}
		if n := r.call.interrupted(); n != 1 {
			t.Errorf("Interrupt was called %d times, want once", n)
		}
		r.say("four")
		c = r.next("four")
		if err := c.emit(tagged(4, testFrame)); err != nil {
			t.Fatal(err)
		}
		c.finish <- nil
		sleep(time.Second)
		if got := r.call.samples()[heard:]; !slices.Equal(got, tagged(4, testFrame)) {
			t.Errorf("after the interrupt the call got %d samples, want the new message only", len(got))
		}
		if p := r.log.problems(); p != "" {
			t.Errorf("an interrupt was logged as a problem: %s", p)
		}
	})
}

func TestInterruptDropsAnItemStampedBeforeIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stamped := 0
		r := newBargeRig(t, true, func(r *bargeRig) {
			r.s.afterStamp = func() {
				stamped++
				if stamped == 1 {
					r.s.interrupt() // between reading the epoch and queueing
				}
			}
		})
		r.say("old")
		r.noSynthesis()
		r.say("new")
		r.speak("new", tagged(2, testFrame))
	})
}

func TestAMessageReadDuringAnInterruptIsSpoken(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newBargeRig(t, true)
		r.say("one")
		r.speak("one", tagged(1, 1000*testMS))
		sleep(200 * time.Millisecond)
		r.call.onInterrupt = func() { r.conv.msgs <- agentMessage("during") } // returns once Next has read it
		r.s.interrupt()
		if n := r.call.interrupted(); n != 1 {
			t.Fatalf("Interrupt was called %d times, want once", n)
		}
		r.speak("during", tagged(2, testFrame))
	})
}

func TestInterruptWhenIdleLeavesTheCallAlone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newBargeRig(t, true)
		r.s.interrupt()
		r.say("one")
		r.speak("one", tagged(1, 100*testMS))
		sleep(time.Second)
		r.s.interrupt()
		if n := r.call.interrupted(); n != 0 {
			t.Errorf("Interrupt was called %d times", n)
		}
		r.say("two")
		r.speak("two", tagged(2, testFrame))
		sleep(time.Second)
		if !slices.Equal(r.call.samples(), slices.Concat(tagged(1, 100*testMS), tagged(2, testFrame))) {
			t.Error("an idle interrupt lost speech")
		}
	})
}

// synctest fails the test when a goroutine of the session is left behind.
func TestSessionEndDuringPlaybackLeavesNothingRunning(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newBargeRig(t, true)
		r.say("one", "two", "three")
		r.speak("one", tagged(1, 10_000*testMS))
		if err := r.next("two").emit(tagged(2, testFrame)); err != nil {
			t.Fatal(err)
		}
		sleep(200 * time.Millisecond)
		r.stop()
		synctest.Wait()
		written := len(r.call.written())
		sleep(time.Second)
		if len(r.call.written()) != written {
			t.Error("audio was written after the session ended")
		}
		if r.s.po == nil {
			t.Fatal("the session had no playout")
		}
		if _, err := r.s.po.begin(); !errors.Is(err, errPlayoutStopped) {
			t.Errorf("the playout still runs: %v", err)
		}
		if _, _, _, ok := r.s.takeOver(context.Background(), spoken{text: "late", epoch: r.s.epoch}); ok {
			t.Error("a message was taken over by a stopped playout")
		}
		r.s.interrupt() // harmless afterwards
		if n := r.call.interrupted(); n != 0 {
			t.Errorf("Interrupt was called %d times", n)
		}
	})
}

// More messages than the queues hold, all waiting for playback: an interrupt and the end of the
// session still get through.
func TestFullQueuesDoNotBlockInterruptOrSessionEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newBargeRig(t, true)
		fill := func() {
			for range speakQueue + 2 {
				r.say("m")
				r.speak("m", tagged(1, 500*testMS))
			}
			r.say("waiting", "waiting")
		}
		fill()
		r.s.interrupt()
		synctest.Wait()
		for len(r.tts.calls) > 0 { // what the speak loop had already taken
			<-r.tts.calls
		}
		r.say("after")
		r.speak("after", tagged(2, testFrame))
		sleep(time.Second)
		fill()
		r.stop()
	})
}

func TestBargeInTimings(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tl := NewTimeline(time.Now)
		r := newBargeRig(t, true, func(r *bargeRig) { r.s.Timeline = tl })
		turn := func(text string) *synthCall {
			tl.FinalTranscript()
			tl.TurnSent()
			r.say(text)
			return r.next(text)
		}
		check := func(i int, ttsMS, speakMS, playedMS int64, interrupted bool) {
			t.Helper()
			synctest.Wait()
			s := tl.Stages()[i]
			if s.TTSFirstAudioMS != ttsMS || s.SpeakMS != speakMS || s.PlayedMS != playedMS || s.Interrupted != interrupted {
				t.Errorf("turn %d: %+v, want first audio %d speak %d played %d interrupted %v", i+1, s, ttsMS, speakMS, playedMS, interrupted)
			}
		}

		c := turn("played")
		sleep(100 * time.Millisecond)
		_ = c.emit(tagged(1, 1000*testMS))
		sleep(200 * time.Millisecond)
		c.finish <- nil
		sleep(2 * time.Second)
		check(0, 100, 200, 1000, false)

		c = turn("cut during synthesis")
		_ = c.emit(tagged(2, 1000*testMS))
		sleep(300 * time.Millisecond)
		r.s.interrupt()
		check(1, 0, 0, 300, true)

		c = turn("cut during playback")
		_ = c.emit(tagged(3, 1000*testMS))
		sleep(50 * time.Millisecond)
		c.finish <- nil
		sleep(350 * time.Millisecond)
		r.s.interrupt()
		check(2, 0, 50, 400, true)
	})
}

func TestBargeInLogsFailuresAndGoesOn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newBargeRig(t, true)

		r.say("broken")
		c := r.next("broken")
		_ = c.emit(tagged(1, testFrame/2))
		c.finish <- errors.New("voice service said no")
		sleep(time.Second)
		if p := r.log.problems(); !strings.Contains(p, "voice service said no") {
			t.Errorf("the synthesis error was not logged: %q", p)
		}
		if !slices.Equal(r.call.samples(), slices.Concat(tagged(1, testFrame/2), tagged(0, testFrame/2))) {
			t.Error("the audio made before the error was not played: the message was not ended")
		}

		r.say("too long")
		c = r.next("too long")
		err := c.emit(tagged(2, playoutMaxBuffer+1))
		if !errors.Is(err, errPlayoutFull) {
			c.finish <- nil
			t.Fatalf("emit = %v, want errPlayoutFull", err)
		}
		c.finish <- err
		sleep(time.Second)
		if p := r.log.problems(); !strings.Contains(p, "could not be played") || !strings.Contains(p, errPlayoutFull.Error()) {
			t.Errorf("the cap was not logged as a playback failure: %q", p)
		}

		r.call.mu.Lock()
		r.call.failOn, r.call.failErr = r.call.calls+1, errors.New("the track is gone")
		r.call.mu.Unlock()
		r.say("unplayable")
		r.speak("unplayable", tagged(3, testFrame))
		sleep(time.Second)
		if p := r.log.problems(); !strings.Contains(p, "the track is gone") {
			t.Errorf("the playback error was not logged: %q", p)
		}
		r.say("fine")
		r.speak("fine", tagged(4, testFrame))
		sleep(time.Second)
		if s := r.call.samples(); !slices.Equal(s[len(s)-testFrame:], tagged(4, testFrame)) {
			t.Error("the session stopped speaking after a failure")
		}
	})
}
