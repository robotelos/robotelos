// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package phonelab

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/robotelos/robotelos/voice/caller"
)

// person is the user of the current call, as the caller speaks for them. The phone stays the lab's: leaving does not hang up, because
// the assistant has to be out before that.
type person struct {
	lab  *Lab
	mu   sync.Mutex
	call *sharedCall
}

var (
	_ caller.Person         = (*person)(nil)
	_ caller.AgentAudioSink = (*person)(nil)
)

var errNotInCall = errors.New("phonelab: the person is not in a call")

// NewPerson returns the user of the next call that it joins.
func (l *Lab) NewPerson() caller.Person { return &person{lab: l} }

// Join implements caller.Person. The token is the id of the call; there is no address to go to.
func (p *person) Join(_ context.Context, _, token string) error {
	c := p.lab.find(token)
	if c == nil {
		return errNoCall
	}
	p.mu.Lock()
	p.call = c
	p.mu.Unlock()
	return nil
}

func (p *person) current() *sharedCall {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.call
}

// Speak implements caller.Person.
func (p *person) Speak(ctx context.Context, pcm []int16) error {
	c := p.current()
	if c == nil {
		return errNotInCall
	}
	if err := c.phones[caller.ByUser].Speak(ctx, pcm); err != nil {
		return fmt.Errorf("phonelab: the user was speaking: %w", err)
	}
	return nil
}

// AwaitAgentSpeaking implements caller.Person.
func (p *person) AwaitAgentSpeaking(ctx context.Context, within time.Duration) (time.Time, bool, error) {
	c := p.current()
	if c == nil {
		return time.Time{}, false, errNotInCall
	}
	since, ok, err := c.heard.AwaitSpeaking(ctx, within)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("phonelab: wait for the assistant: %w", err)
	}
	return since, ok, nil
}

// ListenForAgent implements caller.Person.
func (p *person) ListenForAgent(ctx context.Context, after time.Time, within time.Duration) (caller.AgentSpeech, bool, error) {
	c := p.current()
	if c == nil {
		return caller.AgentSpeech{}, false, errNotInCall
	}
	speech, ok, err := c.heard.Wait(ctx, after, within)
	if err != nil {
		return caller.AgentSpeech{}, false, fmt.Errorf("phonelab: listen to the assistant: %w", err)
	}
	return speech, ok, nil
}

// AgentStretches implements caller.Person.
func (p *person) AgentStretches() []caller.AgentSpeech {
	if c := p.current(); c != nil {
		return c.heard.Stretches()
	}
	return nil
}

// SetAgentAudioSink implements caller.AgentAudioSink.
func (p *person) SetAgentAudioSink(sink func(at time.Time, pcm []int16)) {
	if c := p.current(); c != nil {
		c.mu.Lock()
		c.sink = sink
		c.mu.Unlock()
	}
}

// Leave implements caller.Person.
func (p *person) Leave() error {
	p.SetAgentAudioSink(nil)
	p.mu.Lock()
	p.call = nil
	p.mu.Unlock()
	return nil
}
