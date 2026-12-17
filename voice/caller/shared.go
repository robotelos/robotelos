// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package caller

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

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
