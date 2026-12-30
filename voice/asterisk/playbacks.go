// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package asterisk

import (
	"errors"
	"sync"
)

// Playbacks hands the end of a playback from the one reader of the event stream to whoever waits for it, because Events.Next
// is not safe for concurrent use. The reader calls Deliver for every event and End when Next fails. The zero value is ready.
type Playbacks struct {
	mu      sync.Mutex
	waiting map[string]chan string // by playback ID
	ended   error                  // why the stream ended; nil while it runs
}

// Expect returns a channel that receives the state of the playback when it has finished, and a function that takes the waiter
// out again. Call it before the play request. The channel is closed without a state when the stream ends, or has ended.
func (p *Playbacks) Expect(id string) (finished <-chan string, done func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	ch := make(chan string, 1)
	if p.ended != nil {
		close(ch)
		return ch, func() {}
	}
	if p.waiting == nil {
		p.waiting = map[string]chan string{}
	}
	p.waiting[id] = ch
	return ch, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.waiting[id] == ch {
			delete(p.waiting, id)
		}
	}
}

// Deliver takes an event of the stream. It never blocks.
func (p *Playbacks) Deliver(e Event) {
	if e.Type != "PlaybackFinished" || e.Playback == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if ch, ok := p.waiting[e.Playback.ID]; ok {
		select {
		case ch <- e.Playback.State:
		default: // the state is there already
		}
	}
}

// End says that the stream has ended. It closes every waiter, once.
func (p *Playbacks) End(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ended != nil {
		return
	}
	if err == nil {
		err = errors.New("asterisk: the event stream was closed")
	}
	p.ended = err
	for _, ch := range p.waiting {
		close(ch)
	}
	p.waiting = nil
}

// cause returns why the stream ended.
func (p *Playbacks) cause() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ended
}
