// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package caller

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/robotelos/robotelos/voice/gateway"
)

// SharedCall makes the call one of two people who talk with each other before the assistant joins and after it was sent away.
type SharedCall struct {
	Other OtherPerson `json:"other"`
	// Before is said without the assistant, at most 10 lines. Then both people hear Notice, and the assistant joins.
	Before []Line `json:"before,omitempty"`
	Notice string `json:"notice"`
	// After is said when the assistant has been sent away, at most 4 lines.
	After []Line `json:"after,omitempty"`
}

// OtherPerson is who the user is on the phone with. An empty voice is the gateway's choice.
type OtherPerson struct {
	Name  string `json:"name"`
	Voice string `json:"voice,omitempty"`
}

// Line is one thing that one of the two people says.
type Line struct {
	By   string `json:"by"` // ByUser or ByOther
	Text string `json:"text"`
}

// The two people of a shared call.
const (
	ByUser  = "user"
	ByOther = "other"
)

const (
	maxBefore = 10
	maxAfter  = 4
)

// SharedCallGateway is a Gateway whose line can have a second person.
type SharedCallGateway interface {
	Gateway
	// StartShared returns when the lines before and the notice have been said and the assistant is in the call. r.Call is set.
	StartShared(ctx context.Context, r StartRequest) (gateway.StartResponse, error)
	// Dismiss takes the assistant out and returns when the lines after have been said.
	Dismiss(ctx context.Context, id string) error
}

// OtherSpeaker is a SharedCallGateway on which the other person also speaks while the assistant is in the call (RoomCall; the phone lab
// has no such line).
type OtherSpeaker interface {
	// SpeakOther plays 24 kHz mono PCM as the other person of the session id, paced in real time, and returns when it has been played.
	SpeakOther(ctx context.Context, id string, pcm []int16) error
}

// OtherHearer is a Person that counts the loud frames it received from the other people in the room, not from the agent. A line of the
// other person is proven to have reached the call when the user's end heard it.
type OtherHearer interface {
	OthersLoudFrames() int
}

// ErrNotHeard is returned by Say for a line of the other person that did not reach the user's end of the call: the line was not
// delivered, which is a technical error of the run and no outcome of the agent.
var ErrNotHeard = errors.New("caller: the line of the other person was not heard on the call")

// DefaultOtherHeardTimeout is Caller.OtherHeardTimeout when it is zero.
const DefaultOtherHeardTimeout = 2 * time.Second

// minOtherFrames is how many loud frames of a line of the other person the user's end must receive.
const minOtherFrames = 5

// As makes the line one of the given person of a call of two: ByOther is said by the other person, with its voice, and must be heard by
// the user's end (else ErrNotHeard); ByUser or "" is the user's line as without the option. A line of the other person needs the call
// block and an OtherSpeaker, and cannot be a noise or talk over the agent (ErrInvalidCall). It is not part of the person's sounds of the
// timeline and not of the recording.
func As(by string) SayOption {
	return func(o *sayOptions) { o.by = by }
}

// speakOther plays a line of the other person and waits until the user's end heard it.
func (k *Call) speakOther(ctx context.Context, pcm []int16) error {
	g, gok := k.c.Gateway.(OtherSpeaker)
	h, hok := k.person.(OtherHearer)
	if !gok || !hok {
		return errors.New("caller: the other person of this line cannot speak while the assistant is in the call")
	}
	before := h.OthersLoudFrames()
	if err := g.SpeakOther(ctx, k.session, pcm); err != nil {
		return fmt.Errorf("caller: speak as the other person: %w", err)
	}
	wait := k.c.OtherHeardTimeout
	if wait <= 0 {
		wait = DefaultOtherHeardTimeout
	}
	deadline := time.Now().Add(wait)
	for {
		n := h.OthersLoudFrames() - before
		if n >= minOtherFrames {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%w: %d loud frames reached the user", ErrNotHeard, n)
		}
		select {
		case <-time.After(20 * time.Millisecond):
		case <-ctx.Done():
			return fmt.Errorf("caller: wait for the line of the other person: %w", ctx.Err())
		}
	}
}

// checkSpeaker refuses a line that the call cannot carry out, before anything is synthesized.
func (k *Call) checkSpeaker(o sayOptions) error {
	switch o.by {
	case "", ByUser:
		return nil
	case ByOther:
	default:
		return fmt.Errorf("%w: a line is said by %s or %s", ErrInvalidCall, ByUser, ByOther)
	}
	if k.req.Call == nil {
		return fmt.Errorf("%w: only a call of two people has another person", ErrInvalidCall)
	}
	if o.talkOver || o.noise > 0 {
		return fmt.Errorf("%w: the other person says words and does not talk over the agent", ErrInvalidCall)
	}
	if _, ok := k.c.Gateway.(OtherSpeaker); !ok {
		return errors.New("caller: the other person of this line cannot speak while the assistant is in the call")
	}
	return nil
}

// unheardForgetter is a synthesizer that can tell a fake recognizer to drop the lines it has not heard (see ScriptedTTS).
type unheardForgetter interface {
	ForgetUnheard(ctx context.Context) error
}

// forgetUnheard drops, on a call of two people with a fake recognizer, what it was told of and did not hear.
func (k *Call) forgetUnheard(ctx context.Context) error {
	f, ok := k.c.TTS.(unheardForgetter)
	if !ok || k.req.Call == nil {
		return nil
	}
	if err := f.ForgetUnheard(ctx); err != nil {
		return fmt.Errorf("caller: forget the unheard lines: %w", err)
	}
	return nil
}

// ErrInvalidCall is returned by Start for a call block that cannot be carried out.
var ErrInvalidCall = errors.New("caller: invalid call")

// ErrNotDismissible is returned by Dismiss for a call without a second person, and when the assistant was already sent away.
var ErrNotDismissible = errors.New("caller: no assistant can be sent away from this call")

func (s *SharedCall) validate() error {
	if strings.TrimSpace(s.Other.Name) == "" || strings.TrimSpace(s.Notice) == "" {
		return fmt.Errorf("%w: the name of the other person and the notice are required", ErrInvalidCall)
	}
	if len(s.Before) > maxBefore || len(s.After) > maxAfter {
		return fmt.Errorf("%w: at most %d lines before and %d after", ErrInvalidCall, maxBefore, maxAfter)
	}
	for _, lines := range [][]Line{s.Before, s.After} {
		for _, l := range lines {
			if (l.By != ByUser && l.By != ByOther) || strings.TrimSpace(l.Text) == "" {
				return fmt.Errorf("%w: a line needs a text and is said by %s or %s", ErrInvalidCall, ByUser, ByOther)
			}
		}
	}
	return nil
}

// startSession asks the gateway for the session, with a second person when the request has one.
func (c *Caller) startSession(ctx context.Context, r StartRequest) (gateway.StartResponse, error) {
	if r.Call == nil {
		return c.Gateway.Start(ctx, gateway.StartRequest{
			ConversationID: r.ConversationID, RobotelosToken: r.RobotelosToken, Language: r.Language,
			RobotelosURL: r.RobotelosURL, RobotelosTransport: r.RobotelosTransport,
		})
	}
	g, ok := c.Gateway.(SharedCallGateway)
	if !ok {
		return gateway.StartResponse{}, errors.New("this line has no second person, so it cannot run the call block")
	}
	return g.StartShared(ctx, r)
}

// Dismiss sends the assistant away from a call of two people. It can be asked once.
func (k *Call) Dismiss(ctx context.Context) error {
	k.say.Lock()
	defer k.say.Unlock()
	k.mu.Lock()
	gone := k.hungUp
	k.mu.Unlock()
	if gone {
		return ErrHungUp
	}
	g, ok := k.c.Gateway.(SharedCallGateway)
	if !ok || k.req.Call == nil || k.dismissed {
		return ErrNotDismissible
	}
	k.dismissed = true
	if err := g.Dismiss(ctx, k.session); err != nil {
		return fmt.Errorf("caller: send the assistant away: %w", err)
	}
	return nil
}

func (c *Caller) handleDismiss(w http.ResponseWriter, r *http.Request) {
	call, ok := c.Call(r.PathValue("id"))
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such call"})
		return
	}
	switch err := call.Dismiss(r.Context()); {
	case errors.Is(err, ErrHungUp):
		writeJSON(w, http.StatusNotFound, errorJSON(err))
	case errors.Is(err, ErrNotDismissible):
		writeJSON(w, http.StatusConflict, errorJSON(err))
	case err != nil:
		writeJSON(w, http.StatusBadGateway, errorJSON(err))
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
