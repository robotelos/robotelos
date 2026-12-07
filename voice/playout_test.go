// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voice

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

const (
	testFrame = TTSRate / 50
	testMS    = TTSRate / 1000
)

type playoutWrite struct {
	at         time.Duration // since the target was made
	pcm        []int16
	interrupts int // calls of Interrupt before this write
}

// playoutFake records what is written to the call and when.
type playoutFake struct {
	mu         sync.Mutex
	start      time.Time
	writes     []playoutWrite
	interrupts int
	calls      int
	failOn     int // the number of the Play call that fails, from 1
	failErr    error
	block      chan struct{} // when set, Play waits for it
}

func (f *playoutFake) Play(pcm []int16) error {
	f.mu.Lock()
	f.calls++
	block := f.block
	fail := f.calls == f.failOn
	if !fail {
		f.writes = append(f.writes, playoutWrite{at: time.Since(f.start), pcm: slices.Clone(pcm), interrupts: f.interrupts})
	}
	f.mu.Unlock()
	if block != nil {
		<-block
	}
	if fail {
		return f.failErr
	}
	return nil
}

func (f *playoutFake) Interrupt() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.interrupts++
}

func (f *playoutFake) written() []playoutWrite {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.writes)
}

func (f *playoutFake) samples() []int16 {
	var out []int16
	for _, w := range f.written() {
		out = append(out, w.pcm...)
	}
	return out
}

func (f *playoutFake) interrupted() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.interrupts
}

// startPlayout runs a playout inside the test's bubble and ends it with the test.
func startPlayout(t *testing.T) (*playout, *playoutFake, context.CancelFunc) {
	t.Helper()
	f := &playoutFake{start: time.Now()}
	p := newPlayout(f)
	return p, f, runPlayout(t, p)
}

func runPlayout(t *testing.T, p *playout) context.CancelFunc {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		p.run(ctx)
	}()
	stop := func() {
		cancel()
		<-ended
	}
	t.Cleanup(stop)
	return stop
}

// audio is n samples that count up from first, so that loss, repetition and order show.
func audio(first, n int) []int16 {
	out := make([]int16, n)
	for i := range out {
		out[i] = int16((first+i)%30000 + 1)
	}
	return out
}

func tagged(tag int16, n int) []int16 {
	return slices.Repeat([]int16{tag}, n)
}

func message(t *testing.T, p *playout, pcm []int16, ended bool) *playoutMessage {
	t.Helper()
	m, err := p.begin()
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if err := m.append(pcm); err != nil {
		t.Fatalf("append: %v", err)
	}
	if ended {
		m.end()
	}
	return m
}

func isClosed(c <-chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}

// sleep lets virtual time pass and waits until the writer has done all that is due.
func sleep(d time.Duration) {
	time.Sleep(d)
	synctest.Wait()
}

func wantResult(t *testing.T, name string, m *playoutMessage, outcome playoutOutcome, played time.Duration) {
	t.Helper()
	if !isClosed(m.done) {
		t.Errorf("%s: not done, want outcome %d", name, outcome)
		return
	}
	if r := m.result(); r.outcome != outcome || r.played != played {
		t.Errorf("%s: outcome %d played %v, want outcome %d played %v", name, r.outcome, r.played, outcome, played)
	}
}

func maxAtOnce(writes []playoutWrite) int {
	most, n := 0, 0
	for i, w := range writes {
		if i > 0 && w.at-writes[i-1].at < time.Millisecond {
			n++
		} else {
			n = 1
		}
		most = max(most, n)
	}
	return most
}

func TestPlayoutPacingKeepsTheLead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, f, _ := startPlayout(t)
		in := audio(0, 2000*testMS)
		m := message(t, p, in, true)
		sleep(3 * time.Second)
		writes := f.written()
		if len(writes) != 100 {
			t.Fatalf("writes = %d, want 100", len(writes))
		}
		for i, w := range writes {
			if len(w.pcm) != testFrame {
				t.Fatalf("write %d has %d samples, want %d", i, len(w.pcm), testFrame)
			}
			ahead := time.Duration(i+1)*20*time.Millisecond - w.at
			if ahead > 120*time.Millisecond || ahead <= 0 {
				t.Fatalf("write %d at %v is %v ahead", i, w.at, ahead)
			}
		}
		if last := writes[99].at; last < 1880*time.Millisecond || last > 1901*time.Millisecond {
			t.Errorf("last write at %v, want about 1.9 s", last)
		}
		if !slices.Equal(f.samples(), in) {
			t.Error("the written audio differs from the input")
		}
		wantResult(t, "message", m, playoutPlayed, 2*time.Second)
	})
}

func TestPlayoutResumeAfterPauseDoesNotBurst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, f, _ := startPlayout(t)
		message(t, p, audio(0, 4000*testMS), true)
		sleep(500 * time.Millisecond)
		p.pause()
		synctest.Wait()
		before := len(f.written())
		sleep(2 * time.Second)
		if got := len(f.written()); got != before {
			t.Fatalf("%d frames were written during the pause", got-before)
		}
		p.resume()
		synctest.Wait()
		if got := len(f.written()) - before; got < 1 || got > 6 {
			t.Fatalf("%d frames at once after resume, want 1 to 6", got)
		}
		if f.interrupted() != 0 {
			t.Error("pause called Interrupt")
		}
	})
}

func TestPlayoutAppendStallDoesNotBurst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, f, _ := startPlayout(t)
		m := message(t, p, audio(0, 100*testMS), false)
		sleep(600 * time.Millisecond)
		if !p.speaking() {
			t.Error("an open message must count as speaking")
		}
		if err := m.append(audio(100*testMS, 1000*testMS)); err != nil {
			t.Fatalf("append: %v", err)
		}
		m.end()
		sleep(2 * time.Second)
		writes := f.written()
		if len(writes) != 55 {
			t.Fatalf("writes = %d, want 55", len(writes))
		}
		if got := maxAtOnce(writes); got > 6 {
			t.Errorf("%d frames at once", got)
		}
		if at := writes[len(writes)-1].at; at < 1480*time.Millisecond {
			t.Errorf("last write at %v: the stall was caught up by a burst", at)
		}
		wantResult(t, "message", m, playoutPlayed, 1100*time.Millisecond)
	})
}

func TestPlayoutCompletesWhenPlayedOut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, _, _ := startPlayout(t)
		idle := p.idle()
		m := message(t, p, audio(0, 200*testMS), true)
		sleep(199 * time.Millisecond)
		if isClosed(m.done) || !p.speaking() || isClosed(idle) {
			t.Fatalf("at 199 ms: done %v speaking %v idle %v", isClosed(m.done), p.speaking(), isClosed(idle))
		}
		sleep(time.Millisecond)
		wantResult(t, "message", m, playoutPlayed, 200*time.Millisecond)
		if p.speaking() || !isClosed(idle) {
			t.Errorf("at 200 ms: speaking %v, idle notified %v", p.speaking(), isClosed(idle))
		}
		if isClosed(p.idle()) {
			t.Error("the idle channel was not replaced")
		}
	})
}

func TestPlayoutCompletesWhenEndedAfterTheAudio(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, _, _ := startPlayout(t)
		m := message(t, p, audio(0, 40*testMS), false)
		sleep(time.Second)
		if isClosed(m.done) {
			t.Fatal("done before end")
		}
		m.end()
		synctest.Wait()
		wantResult(t, "message", m, playoutPlayed, 40*time.Millisecond)
		m.end() // a second end changes nothing
		if err := m.append(audio(0, 1)); !errors.Is(err, errPlayoutEnded) {
			t.Errorf("append after end = %v, want errPlayoutEnded", err)
		}
		empty := message(t, p, nil, true)
		synctest.Wait()
		wantResult(t, "empty", empty, playoutPlayed, 0)
		if p.speaking() {
			t.Error("speaking after an empty message")
		}
	})
}

func TestPlayoutPadsTheLastFrameOfAMessage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, f, _ := startPlayout(t)
		a := message(t, p, tagged(1, testFrame+testFrame/2), true)
		b := message(t, p, tagged(2, testFrame), true)
		sleep(time.Second)
		want := slices.Concat(tagged(1, testFrame+testFrame/2), tagged(0, testFrame/2), tagged(2, testFrame))
		if !slices.Equal(f.samples(), want) {
			t.Fatalf("written %d samples, want A, silence to the frame end, then B", len(f.samples()))
		}
		wantResult(t, "a", a, playoutPlayed, 40*time.Millisecond)
		wantResult(t, "b", b, playoutPlayed, 20*time.Millisecond)
	})
}

func TestPlayoutPauseDrainsTheLead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, f, _ := startPlayout(t)
		m := message(t, p, audio(0, 80*testMS), true)
		synctest.Wait()
		p.pause()
		if got := m.played(); got != 0 {
			t.Fatalf("played %v at the start", got)
		}
		sleep(50 * time.Millisecond)
		if got := m.played(); got != 50*time.Millisecond || !p.speaking() {
			t.Fatalf("at 50 ms: played %v speaking %v", got, p.speaking())
		}
		sleep(29 * time.Millisecond)
		if !p.speaking() {
			t.Fatal("not speaking before the lead has drained")
		}
		sleep(time.Millisecond)
		if p.speaking() {
			t.Error("speaking after the lead has drained")
		}
		wantResult(t, "message", m, playoutPlayed, 80*time.Millisecond)
		if len(f.written()) != 4 || f.interrupted() != 0 {
			t.Errorf("writes %d interrupts %d", len(f.written()), f.interrupted())
		}
	})
}

func TestPlayoutPauseAndResumeLoseNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, f, _ := startPlayout(t)
		in := audio(0, 1000*testMS+7)
		m := message(t, p, in, true)
		for range 5 {
			sleep(73 * time.Millisecond)
			p.pause()
			sleep(41 * time.Millisecond)
			if !p.speaking() {
				t.Fatal("a paused message must count as speaking")
			}
			p.resume()
		}
		sleep(2 * time.Second)
		got := f.samples()
		if len(got) != 51*testFrame || !slices.Equal(got[:len(in)], in) {
			t.Fatalf("written %d samples, lost or repeated audio", len(got))
		}
		wantResult(t, "message", m, playoutPlayed, 1020*time.Millisecond)
	})
}

func TestPlayoutPauseWithNothingQueuedIsKept(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, f, _ := startPlayout(t)
		p.pause()
		if p.speaking() {
			t.Error("speaking with nothing queued")
		}
		m := message(t, p, audio(0, 40*testMS), true)
		sleep(time.Second)
		if len(f.written()) != 0 || isClosed(m.done) || !p.speaking() {
			t.Fatalf("held message: writes %d done %v speaking %v", len(f.written()), isClosed(m.done), p.speaking())
		}
		p.resume()
		sleep(time.Second)
		wantResult(t, "message", m, playoutPlayed, 40*time.Millisecond)
	})
}

func TestPlayoutDiscard(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, f, _ := startPlayout(t)
		a := message(t, p, audio(0, 1000*testMS), false)
		b := message(t, p, audio(0, 1000*testMS), true)
		sleep(300 * time.Millisecond)
		idle := p.idle()
		p.discard()
		synctest.Wait()
		writes := len(f.written())
		wantResult(t, "a", a, playoutDiscarded, 300*time.Millisecond)
		wantResult(t, "b", b, playoutDiscarded, 0)
		if f.interrupted() != 1 || p.speaking() || !isClosed(idle) {
			t.Errorf("interrupts %d speaking %v idle %v", f.interrupted(), p.speaking(), isClosed(idle))
		}
		if err := a.append(audio(0, testFrame)); !errors.Is(err, errPlayoutDropped) {
			t.Errorf("append after discard = %v, want errPlayoutDropped", err)
		}
		a.end()
		p.discard()
		sleep(time.Second)
		if len(f.written()) != writes {
			t.Error("audio was written after discard")
		}
		if f.interrupted() != 1 {
			t.Errorf("a second discard called Interrupt: %d", f.interrupted())
		}
		next := message(t, p, tagged(3, testFrame), true)
		sleep(time.Second)
		wantResult(t, "next", next, playoutPlayed, 20*time.Millisecond)
	})
}

// Messages that are written but not yet heard are estimated each by their own frames.
func TestPlayoutDiscardEstimatesEachMessage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, _, _ := startPlayout(t)
		heard := message(t, p, audio(0, 20*testMS), true)
		a := message(t, p, audio(0, 40*testMS), true)
		b := message(t, p, audio(0, 200*testMS), true)
		sleep(30 * time.Millisecond)
		p.discard()
		wantResult(t, "heard", heard, playoutPlayed, 20*time.Millisecond)
		wantResult(t, "a", a, playoutDiscarded, 10*time.Millisecond)
		wantResult(t, "b", b, playoutDiscarded, 0)
	})
}

// A message that is only in the transport's queue is still audible: discard clears it.
func TestPlayoutDiscardOfTheLead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, f, _ := startPlayout(t)
		m := message(t, p, audio(0, 80*testMS), true)
		sleep(10 * time.Millisecond)
		p.discard()
		wantResult(t, "message", m, playoutDiscarded, 10*time.Millisecond)
		if f.interrupted() != 1 || p.speaking() {
			t.Errorf("interrupts %d speaking %v", f.interrupted(), p.speaking())
		}
	})
}

func TestPlayoutDiscardWhenIdle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, f, _ := startPlayout(t)
		p.discard()
		m := message(t, p, audio(0, 40*testMS), true)
		sleep(time.Second)
		p.pause()
		p.discard()
		if f.interrupted() != 0 {
			t.Errorf("Interrupt called %d times with nothing to drop", f.interrupted())
		}
		wantResult(t, "message", m, playoutPlayed, 40*time.Millisecond)
		next := message(t, p, audio(0, 40*testMS), true)
		sleep(time.Second)
		wantResult(t, "discard must clear the pause", next, playoutPlayed, 40*time.Millisecond)
	})
}

func TestPlayoutDiscardWhileWritingWritesNoOldAudio(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, f, _ := startPlayout(t)
		const rounds = 200
		for i := range rounds {
			message(t, p, tagged(int16(i+1), 10*testFrame), true)
			var wg sync.WaitGroup
			wg.Go(p.discard)
			wg.Wait()
		}
		sleep(time.Second)
		for _, w := range f.written() {
			// Each discard drops a queued message, so Interrupt number n ends message n.
			if int(w.pcm[0]) <= w.interrupts {
				t.Fatalf("audio of message %d written after interrupt %d", w.pcm[0], w.interrupts)
			}
		}
		if f.interrupted() != rounds {
			t.Errorf("interrupts = %d, want %d", f.interrupted(), rounds)
		}
	})
}

// Synthesis must not wait for the transport.
func TestPlayoutAppendDoesNotWaitForPlay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &playoutFake{start: time.Now(), block: make(chan struct{})}
		p := newPlayout(f)
		runPlayout(t, p)
		m := message(t, p, audio(0, testFrame), false)
		synctest.Wait() // the writer is inside Play
		if err := m.append(audio(testFrame, testFrame)); err != nil {
			t.Fatalf("append: %v", err)
		}
		m.end()
		_ = p.speaking()
		_ = m.played()
		close(f.block)
		sleep(time.Second)
		wantResult(t, "message", m, playoutPlayed, 40*time.Millisecond)
	})
}

func TestPlayoutAppendCopiesTheData(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, f, _ := startPlayout(t)
		p.pause()
		pcm := tagged(5, testFrame)
		message(t, p, pcm, true)
		clear(pcm)
		p.resume()
		sleep(time.Second)
		if !slices.Equal(f.samples(), tagged(5, testFrame)) {
			t.Error("append kept the caller's slice")
		}
	})
}

// A frame that was chosen before a discard must not be written after it.
func TestPlayoutDiscardBetweenChoiceAndWrite(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, f, _ := startPlayout(t)
		p.out.Lock() // as discard does, while the writer chooses a frame
		m := message(t, p, tagged(1, testFrame), true)
		for range 10000 {
			runtime.Gosched() // let the writer reach the lock; synctest cannot wait for a mutex
		}
		p.dropAll()
		p.out.Unlock()
		sleep(time.Second)
		if len(f.written()) != 0 {
			t.Error("a frame chosen before the discard was written")
		}
		wantResult(t, "message", m, playoutDiscarded, 0)
	})
}

// The cap can end a message while one of its frames is being written.
func TestPlayoutFailureWhilePlayRuns(t *testing.T) {
	for _, playErr := range []error{nil, errors.New("track is closed")} {
		synctest.Test(t, func(t *testing.T) {
			f := &playoutFake{start: time.Now(), block: make(chan struct{}), failErr: playErr}
			if playErr != nil {
				f.failOn = 1
			}
			p := newPlayout(f)
			runPlayout(t, p)
			m := message(t, p, tagged(1, testFrame), false)
			synctest.Wait() // the writer is inside Play
			if err := m.append(tagged(1, 120*TTSRate)); !errors.Is(err, errPlayoutFull) {
				t.Fatalf("append = %v, want errPlayoutFull", err)
			}
			close(f.block)
			synctest.Wait()
			if r := m.result(); !errors.Is(r.err, errPlayoutFull) {
				t.Errorf("result = %+v, want the first failure", r)
			}
			// A frame that did go out is audible until it is played.
			if p.speaking() != (playErr == nil) {
				t.Errorf("speaking = %v with Play error %v", p.speaking(), playErr)
			}
			// The room of the failed message is free again, all of it.
			next := message(t, p, tagged(2, 120*TTSRate), true)
			sleep(121 * time.Second)
			wantResult(t, "next", next, playoutPlayed, 120*time.Second)
		})
	}
}

func TestPlayoutMemoryCap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, f, _ := startPlayout(t)
		p.pause()
		a := message(t, p, tagged(1, 60*TTSRate), true)
		b := message(t, p, tagged(2, 60*TTSRate), false)
		err := b.append(tagged(2, 1))
		if !errors.Is(err, errPlayoutFull) {
			t.Fatalf("append over the cap = %v, want errPlayoutFull", err)
		}
		if !isClosed(b.done) {
			t.Fatal("the message over the cap is not done")
		}
		if r := b.result(); r.outcome != playoutFailed || !errors.Is(r.err, errPlayoutFull) {
			t.Errorf("result = %+v", r)
		}
		if err := b.append(tagged(2, 1)); !errors.Is(err, errPlayoutDropped) {
			t.Errorf("append after failure = %v, want errPlayoutDropped", err)
		}
		// The audio of b is dropped, so there is room again.
		c := message(t, p, tagged(3, 60*TTSRate), true)
		p.resume()
		sleep(121 * time.Second)
		wantResult(t, "a", a, playoutPlayed, 60*time.Second)
		wantResult(t, "c", c, playoutPlayed, 60*time.Second)
		if slices.Contains(f.samples(), 2) {
			t.Error("audio of the failed message was written")
		}
		// Written audio no longer counts.
		d := message(t, p, tagged(4, 120*TTSRate), true)
		sleep(121 * time.Second)
		wantResult(t, "d", d, playoutPlayed, 120*time.Second)
	})
}

func TestPlayoutPlayError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		boom := errors.New("track is closed")
		f := &playoutFake{start: time.Now(), failOn: 3, failErr: boom}
		p := newPlayout(f)
		runPlayout(t, p)
		a := message(t, p, tagged(1, 10*testFrame), false)
		b := message(t, p, tagged(2, 2*testFrame), true)
		synctest.Wait()
		if !isClosed(a.done) {
			t.Fatal("the failed message is not done")
		}
		if r := a.result(); r.outcome != playoutFailed || !errors.Is(r.err, boom) {
			t.Errorf("a = %+v", r)
		}
		if err := a.append(tagged(1, 1)); !errors.Is(err, errPlayoutDropped) {
			t.Errorf("append after failure = %v, want errPlayoutDropped", err)
		}
		// 40 ms of a and 40 ms of b; the failed frame takes no time.
		sleep(79 * time.Millisecond)
		if isClosed(b.done) {
			t.Fatal("b done too early")
		}
		sleep(time.Millisecond)
		wantResult(t, "b", b, playoutPlayed, 40*time.Millisecond)
		want := slices.Concat(tagged(1, 2*testFrame), tagged(2, 2*testFrame))
		if !slices.Equal(f.samples(), want) {
			t.Error("unexpected audio after the failure")
		}
	})
}

func TestPlayoutBeginBeforeRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &playoutFake{start: time.Now()}
		p := newPlayout(f)
		m := message(t, p, audio(0, 40*testMS), true)
		if !p.speaking() {
			t.Error("a queued message must count as speaking")
		}
		sleep(time.Second)
		if len(f.written()) != 0 {
			t.Fatal("written before run")
		}
		runPlayout(t, p)
		sleep(time.Second)
		wantResult(t, "message", m, playoutPlayed, 40*time.Millisecond)
	})
}

func TestPlayoutAfterRunEnded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, f, stop := startPlayout(t)
		m := message(t, p, nil, false)
		stop()
		if err := m.append(audio(0, testFrame)); !errors.Is(err, errPlayoutStopped) {
			t.Errorf("append = %v, want errPlayoutStopped", err)
		}
		if _, err := p.begin(); !errors.Is(err, errPlayoutStopped) {
			t.Errorf("begin = %v, want errPlayoutStopped", err)
		}
		m.end()
		p.pause()
		p.resume()
		p.discard()
		if p.speaking() || f.interrupted() != 0 {
			t.Errorf("speaking %v interrupts %d", p.speaking(), f.interrupted())
		}
	})
}

func TestPlayoutRunEndsWithMessagesPending(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, _, stop := startPlayout(t)
		heard := message(t, p, audio(0, 20*testMS), true)
		draining := message(t, p, audio(0, 40*testMS), true)
		active := message(t, p, audio(0, 1000*testMS), true)
		queued := message(t, p, audio(0, 20*testMS), false)
		idle := p.idle()
		sleep(30 * time.Millisecond)
		stop()
		wantResult(t, "heard", heard, playoutPlayed, 20*time.Millisecond)
		wantResult(t, "draining", draining, playoutRunEnded, 10*time.Millisecond)
		wantResult(t, "active", active, playoutRunEnded, 0)
		wantResult(t, "queued", queued, playoutRunEnded, 0)
		if !isClosed(idle) {
			t.Error("a waiter for idle was left waiting")
		}
		// synctest.Test fails when a goroutine of the bubble is left behind.
	})
}

func TestPlayoutConcurrentUse(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, _, stop := startPlayout(t)
		var mu sync.Mutex
		var all []*playoutMessage
		var wg sync.WaitGroup
		for g := range 4 {
			wg.Go(func() {
				for i := range 50 {
					m, err := p.begin()
					if err != nil {
						return // run has ended
					}
					mu.Lock()
					all = append(all, m)
					mu.Unlock()
					for range 3 {
						if m.append(audio(i, testFrame+13)) != nil {
							break
						}
						time.Sleep(time.Duration(g+1) * time.Millisecond)
					}
					m.end()
					_ = m.played()
					_ = p.speaking()
					_ = p.idle()
				}
			})
		}
		wg.Go(func() {
			for i := range 60 {
				time.Sleep(7 * time.Millisecond)
				switch i % 3 {
				case 0:
					p.pause()
				case 1:
					p.resume()
				default:
					p.discard()
				}
			}
		})
		sleep(250 * time.Millisecond)
		stop()
		wg.Wait()
		mu.Lock()
		defer mu.Unlock()
		if len(all) == 0 {
			t.Fatal("no messages")
		}
		for i, m := range all {
			if !isClosed(m.done) || m.result().outcome == playoutPending {
				t.Fatalf("message %d of %d has no result", i, len(all))
			}
		}
	})
}

// wantTotal checks the result of a finished message: its outcome, how much was heard and the
// whole audio the message held.
func wantTotal(t *testing.T, name string, m *playoutMessage, outcome playoutOutcome, played, total time.Duration) {
	t.Helper()
	if !isClosed(m.done) {
		t.Errorf("%s: not done, want outcome %d", name, outcome)
		return
	}
	if r := m.result(); r.outcome != outcome || r.played != played || r.total != total {
		t.Errorf("%s: outcome %d played %v total %v, want outcome %d played %v total %v",
			name, r.outcome, r.played, r.total, outcome, played, total)
	}
}

func TestPlayoutTotalOfADiscardedMessage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, _, _ := startPlayout(t)
		m := message(t, p, audio(0, 10000*testMS), true)
		sleep(4 * time.Second)
		p.discard()
		wantTotal(t, "message", m, playoutDiscarded, 4*time.Second, 10*time.Second)
	})
}

func TestPlayoutTotalOfAPlayedMessage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, _, _ := startPlayout(t)
		// 70 ms are padded to 80 ms, which both numbers count.
		m := message(t, p, audio(0, 70*testMS), true)
		sleep(time.Second)
		wantTotal(t, "message", m, playoutPlayed, 80*time.Millisecond, 80*time.Millisecond)
		if r := m.result(); r.outcome == playoutDiscarded || r.played != r.total {
			t.Errorf("a played message was reported as cut off: %+v", r)
		}
		empty := message(t, p, nil, true)
		synctest.Wait()
		wantTotal(t, "empty", empty, playoutPlayed, 0, 0)
	})
}

func TestPlayoutTotalOfAQueuedMessage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, _, _ := startPlayout(t)
		p.pause()
		m := message(t, p, audio(0, 50*testMS), true) // rounds up to 3 frames
		sleep(time.Second)
		p.discard()
		wantTotal(t, "queued", m, playoutDiscarded, 0, 60*time.Millisecond)
	})
}

func TestPlayoutTotalWhileSynthesisContinues(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, _, _ := startPlayout(t)
		m := message(t, p, audio(0, 1000*testMS), false) // not ended: more audio was to come
		sleep(300 * time.Millisecond)
		p.discard()
		wantTotal(t, "message", m, playoutDiscarded, 300*time.Millisecond, time.Second)
		if err := m.append(audio(0, testFrame)); !errors.Is(err, errPlayoutDropped) {
			t.Errorf("append after discard = %v, want errPlayoutDropped", err)
		}
		if got := m.result().total; got != time.Second {
			t.Errorf("total changed after the result: %v", got)
		}
	})
}

func TestPlayoutTotalOfEachDiscardedMessage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, _, _ := startPlayout(t)
		heard := message(t, p, audio(0, 20*testMS), true)
		a := message(t, p, audio(0, 40*testMS), true)
		b := message(t, p, audio(0, 200*testMS), true)
		sleep(30 * time.Millisecond)
		p.discard()
		wantTotal(t, "heard", heard, playoutPlayed, 20*time.Millisecond, 20*time.Millisecond)
		wantTotal(t, "a", a, playoutDiscarded, 10*time.Millisecond, 40*time.Millisecond)
		wantTotal(t, "b", b, playoutDiscarded, 0, 200*time.Millisecond)
	})
}

func TestPlayoutTotalOfAFailedMessage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		boom := errors.New("track is closed")
		f := &playoutFake{start: time.Now(), failOn: 3, failErr: boom}
		p := newPlayout(f)
		runPlayout(t, p)
		a := message(t, p, tagged(1, 10*testFrame), false)
		synctest.Wait()
		r := a.result()
		if r.outcome != playoutFailed || r.total != 200*time.Millisecond {
			t.Errorf("failed message: %+v, want outcome failed and total 200 ms", r)
		}
	})
}

func TestPlayoutTotalOfAMessageOverTheCap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, _, _ := startPlayout(t)
		p.pause()
		message(t, p, tagged(1, 60*TTSRate), true)
		b := message(t, p, tagged(2, 60*TTSRate), false)
		if err := b.append(tagged(2, 1)); !errors.Is(err, errPlayoutFull) {
			t.Fatalf("append over the cap = %v, want errPlayoutFull", err)
		}
		wantTotal(t, "b", b, playoutFailed, 0, 60*time.Second)
	})
}

func TestPlayoutTotalWhenTheRunEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, _, stop := startPlayout(t)
		m := message(t, p, audio(0, 1000*testMS), false)
		sleep(300 * time.Millisecond)
		stop()
		wantTotal(t, "message", m, playoutRunEnded, 300*time.Millisecond, time.Second)
	})
}

func TestPlayoutTotalRoundsAPartialFrameUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, _, _ := startPlayout(t)
		p.pause()
		// Exactly one sample over a whole frame still needs a second frame.
		m := message(t, p, audio(0, testFrame+1), true)
		sleep(time.Second)
		p.discard()
		wantTotal(t, "one sample over", m, playoutDiscarded, 0, 40*time.Millisecond)
	})
}
