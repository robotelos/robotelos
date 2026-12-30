// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package worker

import (
	"context"
	"errors"
	"sync"

	"github.com/robotelos/robotelos/runtime/controlplane/usage"
)

// ingestFunc hands events to the meter (usage.Meter.Ingest). The sender needs nothing else of the meter.
type ingestFunc func(ctx context.Context, events []usage.Event) error

// sent is the result of a send, per event: the meter accepted it, refused it as invalid (with the reason), or it was not sent
// or its outcome is unknown (unsent; sent again later). err is the failure that left events unsent.
type sent struct {
	accepted []string
	rejected map[string]string
	unsent   []string
	err      error
}

// sender sends events to the meter. It touches no database.
type sender struct {
	ingest      ingestFunc
	parallelism int
}

// send sends the events as one batch. When the meter refuses the batch as invalid, it sends them one at a time, at most
// parallelism at once, so that one bad event does not hold back the others. Any other failure leaves the events unsent. send
// returns when every call it started has returned; the calls end with ctx.
func (s sender) send(ctx context.Context, events []usage.Event) sent {
	out := sent{rejected: map[string]string{}}
	if len(events) == 0 {
		return out
	}
	err := s.ingest(ctx, events)
	switch {
	case err == nil:
		for _, e := range events {
			out.accepted = append(out.accepted, e.ID)
		}
		return out
	case !errors.Is(err, usage.ErrRejected):
		for _, e := range events {
			out.unsent = append(out.unsent, e.ID)
		}
		out.err = err
		return out
	}
	return s.oneByOne(ctx, events)
}

// oneByOne sends each event alone, at most parallelism at once. The first failure that is not a refusal stops the sends that
// have not started and cancels those in flight: the meter is likely down, and the rest would fail the same way.
func (s sender) oneByOne(ctx context.Context, events []usage.Event) sent {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	results := make([]error, len(events))
	started := make([]bool, len(events))
	slots := make(chan struct{}, s.parallelism)
	var wg sync.WaitGroup
	for i, e := range events {
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
		}
		if ctx.Err() != nil {
			break
		}
		started[i] = true
		wg.Go(func() {
			defer func() { <-slots }()
			err := s.ingest(ctx, []usage.Event{e})
			results[i] = err
			if err != nil && !errors.Is(err, usage.ErrRejected) {
				cancel(err)
			}
		})
	}
	wg.Wait()
	out := sent{rejected: map[string]string{}}
	for i, e := range events {
		switch err := results[i]; {
		case !started[i]:
			out.unsent = append(out.unsent, e.ID)
		case err == nil:
			out.accepted = append(out.accepted, e.ID)
		case errors.Is(err, usage.ErrRejected):
			out.rejected[e.ID] = err.Error()
		default:
			out.unsent = append(out.unsent, e.ID)
		}
	}
	if len(out.unsent) > 0 {
		out.err = context.Cause(ctx)
	}
	return out
}
