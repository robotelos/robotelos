// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package softphone

import (
	"errors"
	"fmt"
	"net/netip"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	packet "github.com/pion/rtp"
)

// jitterRig is a call whose playout ticks are given by the test: no frame is played until tick is called, and the time of each
// tick is chosen, so the tests need no wall clock.
type jitterRig struct {
	t     *testing.T
	p     *sipPeer
	rec   *recorder
	call  *Call
	to    netip.AddrPort
	base  time.Time
	ticks chan time.Time
	play  *playout
	got   chan *playout
	phone *Phone
	// before is the number of goroutines before the call was dialed.
	before int
}

func newJitterRig(t *testing.T, tune func(*Phone)) *jitterRig {
	t.Helper()
	r := &jitterRig{t: t, base: time.Now(), ticks: make(chan time.Time), got: make(chan *playout, 1)}
	old := playoutTicks
	playoutTicks = func(p *playout) (<-chan time.Time, func()) {
		r.got <- p
		return r.ticks, func() {}
	}
	t.Cleanup(func() { playoutTicks = old }) // runs after the hang-up of dial, which waits for the playout to end
	r.p = newSIPPeer(t)
	r.p.behave(behavior{inviteStatus: "200 OK", events: "101"})
	r.phone, r.rec = testPhone(t, r.p)
	if tune != nil {
		tune(r.phone)
	}
	r.before = runtime.NumGoroutine()
	r.call = dial(t, r.phone)
	r.to = phoneMedia(t, r.p)
	select {
	case r.play = <-r.got:
	case <-time.After(5 * time.Second):
		t.Fatal("the playout did not start")
	}
	return r
}

// payload is the audio of packet seq: different for each sequence number and each sample.
func payload(seq uint16) []byte {
	b := make([]byte, FrameSamples)
	for i := range b {
		b[i] = byte(int(seq)*7 + i)
	}
	return b
}

func (r *jitterRig) packetOf(ssrc uint32, seq uint16) []byte {
	r.t.Helper()
	b, err := (&packet.Packet{Version: 2, SequenceNumber: seq, Timestamp: uint32(seq) * FrameSamples, SSRC: ssrc, Payload: payload(seq)}).Marshal()
	if err != nil {
		r.t.Fatal(err)
	}
	return b
}

func (r *jitterRig) write(data []byte) {
	r.t.Helper()
	if _, err := r.p.media.WriteToUDPAddrPort(data, r.to); err != nil {
		r.t.Fatal(err)
	}
}

// send writes the audio packets of SSRC 7 and waits until the buffer has seen them all.
func (r *jitterRig) send(seqs ...uint16) { r.sendSSRC(7, seqs...) }

func (r *jitterRig) sendSSRC(ssrc uint32, seqs ...uint16) {
	r.t.Helper()
	want := r.play.buf.Stats().Pushed + uint64(len(seqs))
	for _, s := range seqs {
		r.write(r.packetOf(ssrc, s))
	}
	eventually(r.t, fmt.Sprintf("%d packets pushed", want), func() bool { return r.play.buf.Stats().Pushed >= want })
}

// at is the time of a tick: the base plus ms milliseconds.
func (r *jitterRig) at(ms int) time.Time { return r.base.Add(time.Duration(ms) * time.Millisecond) }

// tick gives the playout one tick at the time ms and waits until it has been handled and its frames delivered.
func (r *jitterRig) tick(ms int) {
	r.t.Helper()
	want := r.play.ticks.Load() + 1
	select {
	case r.ticks <- r.at(ms):
	case <-time.After(5 * time.Second):
		r.t.Fatalf("the playout took no tick at %d ms", ms)
	}
	eventually(r.t, fmt.Sprintf("tick %d handled", want), func() bool { return r.play.ticks.Load() >= want })
}

// heard returns the sequence numbers of the frames played so far, found by their payload.
// knownSeqs are the sequence numbers whose payload heard can recognise.
var knownSeqs = append(slices.Collect(func(yield func(uint16) bool) {
	for s := uint16(1); s <= 40; s++ {
		if !yield(s) {
			return
		}
	}
}), 50000, 50001, 50002)

func (r *jitterRig) heard() []uint16 {
	r.t.Helper()
	var out []uint16
	for _, f := range r.rec.heard.all() {
		if len(f) != FrameSamples {
			r.t.Fatalf("a frame of %d samples, want %d", len(f), FrameSamples)
		}
		found := false
		for _, seq := range knownSeqs {
			if slices.Equal(f, pcmu.decodeFrame(payload(seq))) {
				out, found = append(out, seq), true
				break
			}
		}
		if !found {
			r.t.Fatalf("a frame that is no packet of the test: %v", f[:4])
		}
	}
	return out
}

func (r *jitterRig) wantHeard(want ...uint16) {
	r.t.Helper()
	if got := r.heard(); !slices.Equal(got, want) {
		r.t.Fatalf("heard %v, want %v", got, want)
	}
}

func TestPacketsOutOfOrderAreHeardInOrderAtTheTimeOfTheirTick(t *testing.T) {
	r := newJitterRig(t, nil)
	r.send(1, 3, 2, 4)
	r.wantHeard() // nothing plays before a tick
	for i := range 4 {
		r.tick(i * 20)
		r.wantHeard([]uint16{1, 2, 3, 4}[:i+1]...)
	}
	for i, at := range r.rec.heard.at {
		if !at.Equal(r.at(i * 20)) {
			t.Errorf("frame %d has the time %v, want the time of its tick %v", i, at.Sub(r.base), r.at(i*20).Sub(r.base))
		}
	}
	if s := r.play.buf.Stats(); s.LateOrDuplicate != 0 || s.Popped != 4 {
		t.Errorf("stats %+v", s)
	}
}

func TestEachHeldPacketKeepsItsOwnPayloadThoughTheReadBufferIsReused(t *testing.T) {
	r := newJitterRig(t, nil)
	r.send(1, 2, 3, 4, 5, 6) // all held at once, each read overwrote the buffer of the one before
	for i := range 6 {
		r.tick(i * 20)
	}
	r.wantHeard(1, 2, 3, 4, 5, 6)
}

func TestAnInOrderStreamPlaysTheSameFramesAsBefore(t *testing.T) {
	r := newJitterRig(t, nil)
	var want []uint16
	for seq := uint16(10); seq < 30; seq++ {
		r.send(seq) // as it arrives, one packet per tick
		r.tick(int(seq-10) * 20)
		want = append(want, seq)
	}
	for i := range 3 { // the tail comes out when nothing more arrives
		for j := range 3 {
			r.tick(400 + (i*3+j)*20)
		}
	}
	r.wantHeard(want...)
	if n := len(r.rec.heard.all()); n != 20 {
		t.Errorf("%d frames heard, want the 20 that were sent", n)
	}
}

func TestALatePacketIsNotPlayedAndCounted(t *testing.T) {
	r := newJitterRig(t, nil)
	r.send(1, 2, 4, 5)
	for i := range 3 {
		r.tick(i * 20)
	}
	r.wantHeard(1, 2, 4)
	r.send(3) // 4 was played already
	r.tick(60)
	r.tick(80)
	r.wantHeard(1, 2, 4, 5)
	if got := r.play.buf.Stats().LateOrDuplicate; got != 1 {
		t.Errorf("LateOrDuplicate = %d, want 1", got)
	}
}

func TestADuplicatePacketIsPlayedOnceAndCounted(t *testing.T) {
	r := newJitterRig(t, nil)
	r.send(1, 2, 2, 3, 4) // a second copy while held
	for i := range 4 {
		r.tick(i * 20)
	}
	r.send(4) // and after its release
	r.tick(80)
	r.tick(100)
	r.wantHeard(1, 2, 3, 4)
	if got := r.play.buf.Stats().LateOrDuplicate; got != 2 {
		t.Errorf("LateOrDuplicate = %d, want 2", got)
	}
}

func TestTheTailOfATalkSpurtIsReleasedOneFramePerTickAfterThreeQuietTicks(t *testing.T) {
	r := newJitterRig(t, nil)
	r.send(1, 2) // fewer than the depth
	for i := range 4 {
		r.tick(i * 20) // the first tick still counts the push
		r.wantHeard()
	}
	r.tick(80)
	r.wantHeard(1)
	r.tick(100)
	r.wantHeard(1, 2)
	r.tick(120)
	r.wantHeard(1, 2)
}

func TestTheFirstPacketAfterAPauseIsHeldUntilTheBufferIsPrimedAgain(t *testing.T) {
	r := newJitterRig(t, nil)
	r.send(1, 2)
	for i := range 6 {
		r.tick(i * 20)
	}
	r.wantHeard(1, 2)
	for i := 6; i < 16; i++ { // a pause: ticks with nothing held
		r.tick(i * 20)
	}
	r.send(3)
	r.tick(320)
	r.tick(340)
	r.wantHeard(1, 2) // not drained at once
	r.send(4, 5)
	r.tick(360)
	r.wantHeard(1, 2, 3)
	r.tick(380)
	r.wantHeard(1, 2, 3, 4)
}

func TestAfterAnUnderrunTheBufferPrimesAgainAndReleasesOneFramePerTick(t *testing.T) {
	r := newJitterRig(t, nil)
	r.send(1, 2, 3)
	for i := range 3 {
		r.tick(i * 20)
	}
	for i := 3; i < 8; i++ { // underrun: ticks with nothing held
		r.tick(i * 20)
	}
	r.send(4, 5, 6)
	r.tick(160)
	r.wantHeard(1, 2, 3, 4)
	r.tick(180)
	r.wantHeard(1, 2, 3, 4, 5)
	r.tick(200)
	r.wantHeard(1, 2, 3, 4, 5, 6)
}

func TestALateTickCatchesUpInOrderWithAtMostFourFramesAndTheRestFollows(t *testing.T) {
	t.Run("three periods late", func(t *testing.T) {
		r := newJitterRig(t, nil)
		r.send(1, 2, 3, 4, 5, 6, 7, 8)
		r.tick(0)
		r.tick(20)
		r.tick(80) // the slots of 40, 60 and 80 have begun
		r.wantHeard(1, 2, 3, 4, 5)
		r.tick(100)
		r.wantHeard(1, 2, 3, 4, 5, 6)
	})
	t.Run("a stall of ten periods with six frames held", func(t *testing.T) {
		r := newJitterRig(t, nil)
		r.send(1, 2, 3, 4, 5, 6, 7, 8)
		r.tick(0)
		r.tick(20)
		r.tick(220) // ten slots at once: four are released
		r.wantHeard(1, 2, 3, 4, 5, 6)
		r.tick(240) // the other two follow, and nothing more
		r.wantHeard(1, 2, 3, 4, 5, 6, 7, 8)
		r.tick(260)
		r.wantHeard(1, 2, 3, 4, 5, 6, 7, 8)
	})
}

func TestTicksAMillisecondOffTheSlotEachReleaseOneFrame(t *testing.T) {
	r := newJitterRig(t, nil)
	r.send(1, 2, 3, 4, 5, 6)
	for i, ms := range []int{0, 19, 41, 59, 81} {
		r.tick(ms)
		if n := len(r.rec.heard.all()); n != i+1 {
			t.Fatalf("%d frames after the tick at %d ms, want %d", n, ms, i+1)
		}
	}
	r.wantHeard(1, 2, 3, 4, 5)
}

func TestALatePrimingTickReleasesOneFrameNotABurst(t *testing.T) {
	r := newJitterRig(t, nil)
	r.tick(0) // nothing held yet
	r.send(1, 2, 3, 4)
	r.tick(160) // eight slots have begun since
	r.wantHeard(1)
	r.tick(180)
	r.wantHeard(1, 2)
}

func TestANewSSRCStartsTheBufferAgain(t *testing.T) {
	r := newJitterRig(t, nil)
	r.send(1, 2, 3)
	r.tick(0)
	r.sendSSRC(9, 50000, 50001, 50002) // far from the old sequence numbers, which would make them outliers
	for i := 1; i < 5; i++ {
		r.tick(i * 20)
	}
	r.wantHeard(1, 50000, 50001, 50002)
}

func TestAnEndedCallPlaysNothingMoreAndLeavesNoGoroutine(t *testing.T) {
	r := newJitterRig(t, nil)
	r.send(1, 2, 3, 4, 5) // held, more than the depth: a tick would release them
	farEndHangsUp(t, r.p, r.call)
	select {
	case r.ticks <- r.at(0):
		t.Error("the playout took a tick after the end")
	default:
	}
	if err := r.phone.Close(); err != nil {
		t.Fatal(err)
	}
	if n := len(r.rec.heard.all()); n != 0 {
		t.Errorf("%d frames heard, want none", n)
	}
	if ends := r.rec.ends(); len(ends) != 1 {
		t.Errorf("ended %v, want once", ends)
	}
	eventually(t, "the goroutines of the call have ended", func() bool { return runtime.NumGoroutine() <= r.before })
}

func TestACallThatEndsDuringAnAudioCallbackHandsOnNothingMore(t *testing.T) {
	r := newJitterRig(t, nil)
	r.send(1, 2, 3, 4, 5, 6, 7, 8)
	r.tick(0)
	r.tick(20)
	r.rec.onAudio = r.call.End // the Listener may call End; the tick is in its own goroutine, so this write is ordered by the tick
	r.tick(220)                // releases 3, 4, 5 and 6
	<-r.call.Done()
	if got := r.heard(); !slices.Equal(got, []uint16{1, 2, 3}) {
		t.Errorf("heard %v, want 1, 2 and 3: nothing after the end", got)
	}
}

// exclusive is a Listener that fails when Audio and Digit run at the same time.
type exclusive struct {
	*recorder
	busy    atomic.Bool
	audio   atomic.Int64
	digits  atomic.Int64
	overlap atomic.Int64
}

func (e *exclusive) enter() {
	if !e.busy.CompareAndSwap(false, true) {
		e.overlap.Add(1)
	}
	runtime.Gosched()
}
func (e *exclusive) leave() { e.busy.Store(false) }

func (e *exclusive) Audio(_ time.Time, _ []int16) {
	e.enter()
	defer e.leave()
	e.audio.Add(1)
}

func (e *exclusive) Digit(_ time.Time, _ string) {
	e.enter()
	defer e.leave()
	e.digits.Add(1)
}

func TestAudioAndDigitOfTheListenerNeverRunAtTheSameTime(t *testing.T) {
	var ex *exclusive
	r := newJitterRig(t, func(p *Phone) {
		ex = &exclusive{recorder: &recorder{}}
		p.cfg.Listener = ex
	})
	const presses = 40
	var wg sync.WaitGroup
	wg.Go(func() {
		for i := range presses {
			r.write(eventPacket(t, 101, uint16(1000+i), uint32(10000+i*800), 5, true, 480))
		}
	})
	seqs := make([]uint16, 0, 60)
	for s := range uint16(60) {
		seqs = append(seqs, s+1)
	}
	r.send(seqs...)
	for i := range 60 {
		r.tick(i * 20)
	}
	wg.Wait()
	eventually(t, "every press", func() bool { return ex.digits.Load() == presses })
	if ex.audio.Load() == 0 {
		t.Error("no frame was played")
	}
	if n := ex.overlap.Load(); n != 0 {
		t.Errorf("Audio and Digit overlapped %d times", n)
	}
}

func TestAKeyPressIsHeardAtOnceBeforeThreeAudioPacketsWouldBe(t *testing.T) {
	r := newJitterRig(t, nil)
	r.send(1)
	r.write(eventPacket(t, 101, 2, 5000, 9, true, 480))
	eventually(t, "the key", func() bool { return len(r.rec.pressed()) == 1 })
	if got := r.rec.pressed(); !slices.Equal(got, []string{"9"}) || len(r.rec.heard.all()) != 0 {
		t.Errorf("pressed %q, heard %d frames", got, len(r.rec.heard.all()))
	}
}

// watched returns a rig whose call hangs up after 300 ms without a packet that counts. Its packets are written at the pace of audio
// by every.
func watched(t *testing.T) *jitterRig {
	t.Helper()
	return newJitterRig(t, func(p *Phone) { p.cfg.MediaTimeout = 300 * time.Millisecond })
}

// every calls send every 20 ms, n times.
func every(n int, send func(i int)) {
	for i := range n {
		send(i)
		time.Sleep(FrameDuration)
	}
}

func (r *jitterRig) noBye(what string) {
	r.t.Helper()
	if n := len(r.p.received("BYE")); n != 0 {
		r.t.Fatalf("%d BYE while %s", n, what)
	}
}

func (r *jitterRig) byeFollows() {
	r.t.Helper()
	r.p.await("BYE", 1)
	if err := r.call.Hangup(r.t.Context()); !errors.Is(err, ErrMediaInactive) {
		r.t.Errorf("hang-up: %v, want the inactivity", err)
	}
}

func TestLateAndDuplicatePacketsDoNotKeepTheCallAlive(t *testing.T) {
	r := watched(t)
	every(25, func(i int) { r.write(r.packetOf(7, uint16(i+1))) }) // 500 ms of new packets, longer than the limit
	r.noBye("the far end sent new audio")
	repeated := r.packetOf(7, 3) // held or already played: a duplicate or late packet either way
	r.repeatUntilBye(50, func() { r.write(repeated) })
	r.byeFollows()
}

func TestAPacketThatPushesTheOldestOutOfAFullBufferKeepsTheCallAlive(t *testing.T) {
	r := watched(t)
	var seqs []uint16
	for s := uint16(1); s <= playoutCapacity; s++ {
		seqs = append(seqs, s)
	}
	r.send(seqs...) // full, and no tick plays any of it
	every(20, func(i int) { r.write(r.packetOf(7, playoutCapacity+uint16(i)+1)) })
	r.noBye("each packet was accepted over the capacity")
	if r.play.buf.Stats().Overflowed == 0 {
		t.Fatal("the buffer never overflowed")
	}
	r.byeFollows()
}

func TestAnOutlierPairThatRestartsTheStreamKeepsTheCallAlive(t *testing.T) {
	r := watched(t)
	r.send(1)
	every(20, func(i int) { // each pair is 20000 away from the one before: the first is an outlier, the second restarts
		first := uint16((i + 1) * 20000)
		r.write(r.packetOf(7, first))
		r.write(r.packetOf(7, first+1))
	})
	r.noBye("the stream restarted again and again")
	if r.play.buf.Stats().Restarts == 0 {
		t.Fatal("the stream never restarted")
	}
	r.byeFollows()
}

func TestALongKeyPressWithoutAudioKeepsTheCallAlive(t *testing.T) {
	r := watched(t)
	every(20, func(i int) { r.write(eventPacket(t, 101, uint16(i+1), 5000, 5, false, uint16(160*(i+1)))) }) // 400 ms
	r.noBye("a key was held")
	if got := r.rec.pressed(); !slices.Equal(got, []string{"5"}) {
		t.Errorf("pressed %q, want one press", got)
	}
	r.byeFollows()
}

func TestRepeatedKeyPacketsDoNotKeepTheCallAlive(t *testing.T) {
	r := watched(t)
	key := eventPacket(t, 101, 5, 5000, 5, false, 160)
	r.write(key)
	r.repeatUntilBye(50, func() { r.write(key) }) // the same packet again and again
	r.byeFollows()
}

// repeatUntilBye sends at the pace of audio and requires the hang-up while the repeats are still coming: if they counted as
// life signs, the BYE would only follow after the last one (the limit is 300 ms, the repeats run for up to n*20 ms).
func (r *jitterRig) repeatUntilBye(n int, send func()) {
	r.t.Helper()
	for range n {
		send()
		time.Sleep(FrameDuration)
		if len(r.p.received("BYE")) > 0 {
			return
		}
	}
	r.t.Fatalf("no BYE within %v of repeated packets: they kept the call alive", time.Duration(n)*FrameDuration)
}
