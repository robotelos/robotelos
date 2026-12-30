// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"errors"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/transport"
)

// DialFunc opens a connection and returns an initialized client. Follow calls
// it again after every connection loss.
type DialFunc func(ctx context.Context) (*Client, error)

// FollowOptions tunes Follow. The zero value is usable.
type FollowOptions struct {
	// BatchSize is the most frames handed to the handler at once. Default 64.
	BatchSize int
	// QueueLimit bounds frames waiting for the handler. Default DefaultQueueLimit.
	QueueLimit int
	// Backoff returns the wait before reconnect attempt n (starting at 0).
	// Default: 100 ms doubling up to 5 s.
	Backoff func(attempt int) time.Duration
	// Prior is a view to resume from, for example one restored from a checkpoint.
	Prior *protocol.View
}

// Follow keeps a conversation delivered to handler for as long as ctx lives,
// across connection loss, server-side connection rotation, slow-consumer drops
// and resnapshot demands. It resumes from the last cursor the handler has
// taken, so nothing is skipped or repeated.
//
// handler is called once after each (re)subscription with no frames, so a UI
// can render the snapshot, and then with each batch of frames. upToDate says
// whether the batch reached the current end of the journal. A handler error
// ends Follow and is returned.
//
// A dial that fails with a transport.RefusedError also ends Follow, and that error is returned: the server does not
// accept the login, so the same dial would be refused again. A server that cannot reach its identity provider may answer
// 401 as well, so a caller may start Follow again later, with Prior set to the last view.
func Follow(ctx context.Context, dial DialFunc, conversationID string, opts FollowOptions,
	handler func(sub *Subscription, batch []protocol.Frame, upToDate bool) error,
) error {
	if opts.BatchSize < 1 {
		opts.BatchSize = 64
	}
	if opts.QueueLimit < 1 {
		opts.QueueLimit = DefaultQueueLimit
	}
	backoff := opts.Backoff
	if backoff == nil {
		backoff = func(n int) time.Duration { return min(100*time.Millisecond<<min(n, 6), 5*time.Second) }
	}
	prior := opts.Prior
	for attempt := 0; ; {
		progressed, err := followOnce(ctx, dial, conversationID, opts, &prior, handler)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if he, ok := errors.AsType[handlerError](err); ok {
			return he.err
		}
		if _, refused := errors.AsType[*transport.RefusedError](err); refused {
			return err
		}
		if progressed {
			attempt = 0
		}
		select {
		case <-time.After(backoff(attempt)):
			attempt++
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

type handlerError struct{ err error }

func (h handlerError) Error() string { return h.err.Error() }

// followOnce runs one connection. It reports whether it delivered anything, and
// leaves the latest view in *prior so the next connection can resume.
func followOnce(ctx context.Context, dial DialFunc, conversationID string, opts FollowOptions, prior **protocol.View,
	handler func(sub *Subscription, batch []protocol.Frame, upToDate bool) error,
) (bool, error) {
	c, err := dial(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = c.Close() }()
	sub, err := c.Subscribe(ctx, conversationID, *prior, WithQueueLimit(opts.QueueLimit))
	if err != nil {
		return false, err
	}
	progressed := false
	save := func() { v := sub.View(); *prior = &v }
	save()
	if err := handler(sub, nil, sub.UpToDate()); err != nil {
		return progressed, handlerError{err}
	}
	for {
		batch, err := sub.NextBatch(ctx, opts.BatchSize)
		if len(batch) > 0 {
			progressed = true
			save()
			if herr := handler(sub, batch, sub.UpToDate()); herr != nil {
				return progressed, handlerError{herr}
			}
		}
		switch {
		case err == nil:
		case errors.Is(err, ErrResnapshot), errors.Is(err, protocol.ErrGap):
			*prior = nil // the position is not trustworthy: start from a fresh snapshot
			return progressed, err
		default:
			return progressed, err
		}
	}
}
