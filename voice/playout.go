// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voice

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"
)

// The playout (docs/architecture/design-voice-barge-in.md, 3.1) holds the agent's speech and
// feeds it to the call in short frames, only a little ahead of real time, so that it can be
// paused, resumed and discarded.
const (
	playoutFrameTime = 20 * time.Millisecond
	playoutFrame     = TTSRate / int(time.Second/playoutFrameTime) // samples
	playoutLead      = 100 * time.Millisecond
	playoutMaxBuffer = 120 * TTSRate // samples not yet written, over all messages
)

var (
	errPlayoutDropped = errors.New("voice: playout message was dropped")
	errPlayoutEnded   = errors.New("voice: playout message input is closed")
	errPlayoutStopped = errors.New("voice: playout has stopped")
	errPlayoutFull    = errors.New("voice: playout buffer is full")
)

type playoutOutcome int

const (
	playoutPending playoutOutcome = iota
	playoutPlayed
	playoutDiscarded
	playoutFailed
	playoutRunEnded
)

type playoutResult struct {
	outcome playoutOutcome
	err     error         // why, for playoutFailed
	played  time.Duration // estimate of what was heard, padding included
	total   time.Duration // all audio of the message, heard or not; same unit as played
	// left is set when the last person left the call while the message was playing (see playout.left): played is what was
	// played until that moment, and the message was not heard to its end.
	left bool
	// start is when the first audio of the message began to play, end when its last written audio has played; zero when none was
	// written. An approval question's marker watches the person from start to end plus spokeMargin.
	start, end time.Time
}

// playoutTarget is the part of Transport the playout writes to. Play must not change the
// samples it is given.
type playoutTarget interface {
	Play(pcm []int16) error
	Interrupt()
}

type playout struct {
	target playoutTarget
	wake   chan struct{}
	// waitForRoom makes append wait for room when more than playoutMaxBuffer would be waiting, instead of failing the message. Set it
	// before the playout is used. A session without barge-in sets it: nothing can discard its speech, so a long message must not fail.
	waitForRoom bool

	// out serializes Play and Interrupt. It is taken before mu, never while mu is held, so
	// that the callers which need only mu (append above all) do not wait for the transport.
	out sync.Mutex

	mu sync.Mutex
	// gen counts discards. It is written with both locks held and may be read with either.
	gen      uint64
	queue    []*playoutMessage // not yet fully written, in order; only the first is written
	draining []*playoutMessage // fully written, not yet played out
	playEnd  time.Time         // when what was written has been played
	buffered int               // samples not yet written
	total    time.Duration     // audio written to the call and not dropped from it unheard
	paused   bool
	stopped  bool
	busy     bool // idleCh is still to be closed
	idleCh   chan struct{}
	room     chan struct{} // closed and replaced when buffered audio is written or dropped, or the playout stops
	away     bool          // nobody is in the call (see left)
}

// playoutMessage is the handle of one message. done is closed when its result is known.
type playoutMessage struct {
	p    *playout
	done chan struct{}

	// guarded by p.mu
	buf      []int16 // not yet written; written samples are only sliced off, never overwritten
	ended    bool
	finished bool
	turn     int // see setTurn
	// protect keeps the message from being paused or interrupted during its own playout (an approval question, ADR 0038 M14); see
	// setProtected.
	protect bool
	startAt time.Time // when its first written frame began to play
	written time.Duration
	endAt   time.Time // when its last written frame has been played
	res     playoutResult
	// capped is set when the last person left while the message played, or it started while nobody was in the call; heardCap is what
	// of it was played then.
	capped   bool
	heardCap time.Duration
}

func newPlayout(target playoutTarget) *playout {
	return &playout{target: target, wake: make(chan struct{}, 1), idleCh: make(chan struct{}), room: make(chan struct{})}
}

// run writes the queued messages to the target until ctx ends. It is called once. Messages
// that are not played out by then get playoutRunEnded.
func (p *playout) run(ctx context.Context) {
	defer p.stop()
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	for ctx.Err() == nil {
		again, wait := p.step()
		if again {
			continue
		}
		var due <-chan time.Time
		if wait > 0 {
			timer.Reset(wait)
			due = timer.C
		} else {
			timer.Stop()
		}
		select {
		case <-ctx.Done():
		case <-p.wake:
		case <-due:
		}
	}
}

// step writes at most one frame. again reports that there may be more to do at once;
// otherwise wait is the time until something is due, or zero for none.
func (p *playout) step() (again bool, wait time.Duration) {
	p.mu.Lock()
	m, frame, n, wait := p.nextLocked(time.Now())
	gen := p.gen
	p.mu.Unlock()
	if m == nil {
		return false, wait
	}
	p.out.Lock()
	defer p.out.Unlock()
	if gen != p.gen { // discarded since the frame was chosen
		return true, 0
	}
	at := time.Now()
	err := p.target.Play(frame)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.wroteLocked(m, n, at, err)
	return true, 0
}

// nextLocked chooses the frame to write now. n is how many buffered samples it holds.
func (p *playout) nextLocked(now time.Time) (m *playoutMessage, frame []int16, n int, wait time.Duration) {
	p.settleLocked(now)
	if !p.paused && len(p.queue) > 0 {
		head := p.queue[0]
		if len(head.buf) >= playoutFrame || (head.ended && len(head.buf) > 0) {
			ahead := p.playEnd.Sub(now)
			if ahead < playoutLead {
				if len(head.buf) >= playoutFrame {
					return head, head.buf[:playoutFrame:playoutFrame], playoutFrame, 0
				}
				frame = make([]int16, playoutFrame) // the end of a message, padded with silence
				return head, frame, copy(frame, head.buf), 0
			}
			wait = ahead - playoutLead + time.Nanosecond
		}
	}
	var end time.Duration // until the next message is played out, or all audio is
	if len(p.draining) > 0 {
		end = p.draining[0].endAt.Sub(now)
	} else if len(p.queue) == 0 {
		end = p.playEnd.Sub(now)
	}
	if end > 0 && (wait == 0 || end < wait) {
		wait = end
	}
	return nil, nil, 0, wait
}

// wroteLocked accounts for one call of Play, made at the time at.
func (p *playout) wroteLocked(m *playoutMessage, n int, at time.Time, err error) {
	if err != nil {
		if !m.finished {
			p.failLocked(m, fmt.Errorf("voice: play agent speech: %w", err), time.Now())
		}
		return
	}
	if p.playEnd.Before(at) {
		p.playEnd = at
	}
	frameStart := p.playEnd
	p.playEnd = p.playEnd.Add(playoutFrameTime)
	p.total += playoutFrameTime
	if m.finished { // it failed while Play ran
		return
	}
	m.buf = m.buf[n:]
	p.buffered -= n
	p.roomLocked()
	if m.written == 0 {
		m.startAt = frameStart
	}
	if m.written == 0 && p.away && !m.capped { // it starts while nobody is in the call
		m.capped, m.heardCap = true, 0
	}
	m.written += playoutFrameTime
	m.endAt = p.playEnd
}

// settleLocked moves fully written messages on, finishes those that are played out and
// notifies idle.
func (p *playout) settleLocked(now time.Time) {
	for len(p.queue) > 0 && p.queue[0].ended && len(p.queue[0].buf) == 0 {
		p.draining = append(p.draining, p.queue[0])
		p.queue = slices.Delete(p.queue, 0, 1)
	}
	for len(p.draining) > 0 && !p.draining[0].endAt.After(now) {
		p.finishLocked(p.draining[0], playoutPlayed, nil, now)
		p.draining = slices.Delete(p.draining, 0, 1)
	}
	if p.busy && len(p.queue) == 0 && !now.Before(p.playEnd) {
		p.busy = false
		close(p.idleCh)
		p.idleCh = make(chan struct{})
	}
}

// finishLocked sets the result of a message, once, and drops what was not written. The
// caller removes the message from its list.
func (p *playout) finishLocked(m *playoutMessage, outcome playoutOutcome, err error, now time.Time) {
	m.res = playoutResult{outcome: outcome, err: err, played: m.heardLocked(now), total: m.totalLocked(), left: m.capped, start: m.startAt, end: m.endAt}
	m.finished = true
	p.buffered -= len(m.buf)
	m.buf = nil
	p.roomLocked()
	close(m.done)
}

// roomLocked wakes the appends that wait for room.
func (p *playout) roomLocked() {
	close(p.room)
	p.room = make(chan struct{})
}

// left says that the last person left the call. A message that has started playing (some of it was written to the call) counts as
// played only up to this moment, and not as heard to its end, also when the person comes back while it plays. A message that starts
// while nobody is back counts nothing as played (see wroteLocked). A queued message that has not started is not touched: if somebody is
// back before it starts, it is played and counted as usual. The audio is still written and paced, because the person may come back
// within the session's grace.
func (p *playout) left(now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.away {
		return
	}
	p.away = true
	for _, list := range [][]*playoutMessage{p.draining, p.queue} {
		for _, m := range list {
			if !m.capped && m.written > 0 {
				m.capped, m.heardCap = true, m.playedLocked(now)
			}
		}
	}
}

func (p *playout) back() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.away = false
}

func (p *playout) failLocked(m *playoutMessage, err error, now time.Time) {
	if i := slices.Index(p.queue, m); i >= 0 {
		p.queue = slices.Delete(p.queue, i, i+1)
	}
	p.finishLocked(m, playoutFailed, err, now)
	p.settleLocked(now)
}

func (p *playout) finishAllLocked(outcome playoutOutcome, now time.Time) {
	for _, list := range [][]*playoutMessage{p.draining, p.queue} {
		for _, m := range list {
			p.finishLocked(m, outcome, nil, now)
		}
	}
	p.draining, p.queue = nil, nil
}

func (p *playout) stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	p.stopped = true
	p.settleLocked(now)
	p.finishAllLocked(playoutRunEnded, now)
	p.playEnd = time.Time{} // nobody follows the audio any more
	p.settleLocked(now)
	p.roomLocked()
}

func (p *playout) signal() {
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

// begin queues a new message behind the others. Its audio follows with append.
func (p *playout) begin() (*playoutMessage, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopped {
		return nil, errPlayoutStopped
	}
	m := &playoutMessage{p: p, done: make(chan struct{})}
	p.queue = append(p.queue, m)
	p.busy = true
	p.signal()
	return m, nil
}

// discard drops all messages and what the call has not yet played, and ends a pause.
func (p *playout) discard() {
	p.out.Lock()
	defer p.out.Unlock()
	defer p.signal()
	if p.dropAll() {
		p.target.Interrupt()
	}
}

// dropAll is the part of discard under mu; it reports whether there was anything to drop.
// The caller holds out.
func (p *playout) dropAll() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	p.paused = false
	p.settleLocked(now)
	if len(p.queue) == 0 && !now.Before(p.playEnd) {
		return false
	}
	p.gen++
	p.finishAllLocked(playoutDiscarded, now)
	p.total -= p.unheardLocked(now)
	p.playEnd = now
	p.settleLocked(now)
	return true
}

// pause stops feeding the call; what it already has plays out. It holds later messages too,
// until resume or discard. A frame being written at the moment of the call may still follow.
func (p *playout) pause() { p.setPaused(true) }

func (p *playout) resume() { p.setPaused(false) }

func (p *playout) setPaused(paused bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.paused = paused
	p.signal()
}

// speaking reports whether a message is queued or open, or audio is still being played.
func (p *playout) speaking() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.queue) > 0 || time.Now().Before(p.playEnd)
}

// audible reports whether speech has started and is not over: written audio is still being played, or a message that is partly written
// goes on.
func (p *playout) audible() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return (len(p.queue) > 0 && p.queue[0].written > 0) || time.Now().Before(p.playEnd)
}

// idle returns a channel that is closed the next time the playout stops speaking. Take the
// channel first and then ask speaking, so that the change is not missed.
func (p *playout) idle() <-chan struct{} {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.idleCh
}

// append adds a copy of pcm to the message. An error means that no more audio is wanted. When more than playoutMaxBuffer would be
// waiting, it fails the message, or with waitForRoom waits until the call has taken enough; it does not wait while nothing is waiting,
// so a single chunk is always taken. Otherwise it does not wait for the call.
func (m *playoutMessage) append(pcm []int16) error {
	p := m.p
	p.mu.Lock()
	defer p.mu.Unlock()
	for {
		switch {
		case p.stopped:
			return errPlayoutStopped
		case m.finished && m.res.outcome != playoutPlayed:
			return errPlayoutDropped
		case m.ended:
			return errPlayoutEnded
		}
		if len(pcm) <= playoutMaxBuffer-p.buffered {
			break
		}
		if !p.waitForRoom {
			defer p.signal()
			err := fmt.Errorf("voice: more than %d s of speech waiting: %w", playoutMaxBuffer/TTSRate, errPlayoutFull)
			p.failLocked(m, err, time.Now())
			return err
		}
		if p.buffered == 0 {
			break
		}
		room := p.room
		p.mu.Unlock()
		<-room
		p.mu.Lock()
	}
	defer p.signal()
	m.buf = append(m.buf, pcm...)
	p.buffered += len(pcm)
	return nil
}

// end closes the input of the message.
func (m *playoutMessage) end() {
	p := m.p
	p.mu.Lock()
	defer p.mu.Unlock()
	if !m.finished {
		m.ended = true
		p.signal()
	}
}

// setTurn says which turn of the Timeline the message answers.
func (m *playoutMessage) setTurn(turn int) {
	m.p.mu.Lock()
	defer m.p.mu.Unlock()
	m.turn = turn
}

// currentTurn is the turn of the message that is being played or is next, or 0.
func (p *playout) currentTurn() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.draining) > 0 {
		return p.draining[0].turn
	}
	if len(p.queue) > 0 {
		return p.queue[0].turn
	}
	return 0
}

// heard estimates how much agent audio has been played in all.
func (p *playout) heard() time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.total - p.unheardLocked(time.Now())
}

// unheardLocked is what was written to the call and is still to be played.
func (p *playout) unheardLocked(now time.Time) time.Duration {
	return min(max(p.playEnd.Sub(now), 0), p.total)
}

// result is the outcome of the message; it is playoutPending until done is closed.
func (m *playoutMessage) result() playoutResult {
	m.p.mu.Lock()
	defer m.p.mu.Unlock()
	return m.res
}

// played estimates how much of the message has been heard.
func (m *playoutMessage) played() time.Duration {
	m.p.mu.Lock()
	defer m.p.mu.Unlock()
	if m.finished {
		return m.res.played
	}
	return m.heardLocked(time.Now())
}

// heardLocked is playedLocked, but no more than was played when the last person left (see playout.left).
func (m *playoutMessage) heardLocked(now time.Time) time.Duration {
	played := m.playedLocked(now)
	if m.capped {
		played = min(played, m.heardCap)
	}
	return played
}

// playedLocked is what was written of the message less what of it is still to be played.
func (m *playoutMessage) playedLocked(now time.Time) time.Duration {
	return m.written - min(max(m.endAt.Sub(now), 0), m.written)
}

// totalLocked is the audio the message holds: what was written and what is still to be
// written, the latter rounded up to whole frames as the writer pads it. Call it before the
// buffer is dropped.
func (m *playoutMessage) totalLocked() time.Duration {
	frames := (len(m.buf) + playoutFrame - 1) / playoutFrame
	return m.written + time.Duration(frames)*playoutFrameTime
}

// setProtected says that the message is not to be paused or interrupted while it plays (see protectedPlaying).
func (m *playoutMessage) setProtected(protect bool) {
	m.p.mu.Lock()
	defer m.p.mu.Unlock()
	m.protect = protect
}

// protectedPlaying reports whether a protected message is playing at now: its first frame has begun to play and its last written one
// has not ended, or it is still being written. Before and after that the message is like any other.
func (p *playout) protectedPlaying(now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	playing := func(m *playoutMessage, writing bool) bool {
		return m.protect && m.written > 0 && !now.Before(m.startAt) && (writing || now.Before(m.endAt))
	}
	for _, m := range p.draining {
		if playing(m, false) {
			return true
		}
	}
	return len(p.queue) > 0 && playing(p.queue[0], !p.queue[0].finished)
}
