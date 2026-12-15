// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package robotelos

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
)

// ErrNotCaughtUp means the wait of CatchUp ran out before the conversation had caught up.
var ErrNotCaughtUp = errors.New("robotelos: not caught up within the wait")

// CatchUp takes incoming frames until the conversation has caught up with what the server had
// to send (Subscription().UpToDate), so that Projection and OpenChoices include, for example,
// the obligation that follows a question. Nothing is lost: Next returns the messages taken here,
// in order, and follows a successor taken here.
//
// wait bounds only the waiting for frames; zero takes what is already queued. When it runs out
// the error is ErrNotCaughtUp. A lost connection or a demanded snapshot is recovered from under
// ctx, as in Next, so the call can take longer than wait. Call it only from the goroutine that
// calls Next.
func (v *Conversation) CatchUp(ctx context.Context, wait time.Duration) error {
	// Not for recovery: a subscribe that is cut off leaves a subscription that receives nothing.
	waiting, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	for {
		sub, cl, closed := v.following()
		if closed {
			return fmt.Errorf("robotelos: catch up: %w", client.ErrClosed)
		}
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("robotelos: catch up: %w", err)
		}
		if v.missed != nil {
			if err := v.readMissed(ctx); err != nil {
				return fmt.Errorf("robotelos: catch up: %w", err)
			}
			continue
		}
		if sub.UpToDate() {
			return nil
		}
		// Next takes what is queued even when waiting has ended.
		f, err := sub.Next(waiting)
		switch {
		case err == nil:
			v.pending = append(v.pending, f)
		case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
			if cerr := ctx.Err(); cerr != nil {
				return fmt.Errorf("robotelos: catch up: %w", cerr)
			}
			if sub.UpToDate() { // the mark can come without a frame
				return nil
			}
			return ErrNotCaughtUp
		default:
			if rerr := v.recoverAll(ctx, sub, cl, err); rerr != nil {
				return fmt.Errorf("robotelos: catch up: %w", rerr)
			}
		}
	}
}

// OpenChoice is a question this participant may still answer.
type OpenChoice struct {
	// TriggerEventID is the event that caused the question. The question message replies to it
	// (client.Message.ReplyTo).
	TriggerEventID string
	// QuestionEventID is the agent's question message the choice belongs to; empty for a choice raised before the server recorded it.
	QuestionEventID string
	// ExpiresAt is when it can no longer be answered; zero when it does not expire.
	ExpiresAt time.Time
}

// OpenChoices lists the open, unexpired choices this participant is a responder of, as far as the
// frames taken so far say (see CatchUp). Expiry is judged by this machine's clock.
func (v *Conversation) OpenChoices() []OpenChoice {
	var open []OpenChoice
	for _, e := range v.currentSub().State(protocol.TypeObligation) {
		oc, expires, ok := answerable(e, v.c.principal, time.Now())
		if !ok || oc.Kind != protocol.ObligationKindChoice {
			continue
		}
		c := OpenChoice{ExpiresAt: expires, QuestionEventID: oc.QuestionEventID}
		for _, r := range e.Relations {
			if r.RelType == protocol.RelCause {
				c.TriggerEventID = r.EventID
			}
		}
		open = append(open, c)
	}
	slices.SortFunc(open, func(a, b OpenChoice) int { return strings.Compare(a.TriggerEventID, b.TriggerEventID) })
	return open
}

// answerable reads an obligation event and reports whether who can still answer it at now.
func answerable(e protocol.Event, who string, now time.Time) (protocol.ObligationContent, time.Time, bool) {
	var oc protocol.ObligationContent
	if json.Unmarshal(e.Content, &oc) != nil || oc.Status != protocol.ObligationOpen || !slices.Contains(oc.Responders, who) {
		return oc, time.Time{}, false
	}
	// As on the server, a time that cannot be read does not expire.
	expires, err := time.Parse(time.RFC3339, oc.ExpiresAt)
	if err != nil {
		return oc, time.Time{}, true
	}
	return oc, expires, now.Before(expires)
}
