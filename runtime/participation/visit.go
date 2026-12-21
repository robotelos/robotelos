// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"errors"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/participationstore"
)

// visit is one try to clean one call up. It calls claimed when it owns the call, and returns when nothing of the try is left. holdBack
// says that the database has not stored when to look at the call again. It tells the metrics how the visit ended, once, or not at all.
//
// The Call does the work: its loop removes the leftover and waits for the proof. The visit only waits, and gives the call back.
func (s *Sweeper) visit(ctx context.Context, key participationstore.Key, claimed func()) (holdBack bool) {
	var end visitEnd
	defer func() {
		if outcome, ok := end.outcome(); ok {
			s.config.Metrics.Visited(outcome)
		}
	}()
	over := time.NewTimer(s.config.Attempt)
	defer over.Stop()
	// The try is counted before the loop of the Call starts. Its cleanup could end the activation first, and an end is not counted.
	count := func(ctx context.Context, owned participationstore.Ownership) {
		end.claimed = true
		claimed()
		// Half of the lease is left for the cleanup and the first renewal, also when the database does not answer.
		ctx, cancel := context.WithTimeout(ctx, min(requestLimit, time.Until(owned.ValidUntil)/2))
		defer cancel()
		holdBack = !s.stored(key, "count a try", s.store.StartCheck(ctx, owned, s.config.RetryFirst, s.config.RetryMost))
	}
	call, err := ownAfter(ctx, Config{
		Key: key, Owner: s.config.Owner, Installation: s.config.Installation, Provider: s.config.Provider, Inventory: s.config.Inventory,
		Renew: s.config.Renew, Dismissed: func(string) {}, Log: s.config.Log, // it brings no assistant in, so nobody has to be told
	}, s.store, count)
	if err != nil {
		end.claimErr, end.stopping = err, ctx.Err() != nil
		s.notClaimed(ctx, key, err)
		return true
	}
	select {
	case <-call.tidy:
	case <-call.Done(): // another process has the call, so nothing more comes from this one
	case <-over.C:
	case <-ctx.Done():
	}
	// The end of ctx does not stop this: a call that is clean goes back at once, and not when its lease has run out.
	last, cancel := context.WithTimeout(context.WithoutCancel(ctx), requestLimit)
	defer cancel()
	err = call.Release(last)
	if err == nil {
		end.released = true
		s.config.Log.Info("participation: the sweep has cleaned a call up", "call", key.Call)
		return holdBack
	}
	call.stop()
	<-call.stopped
	// Read once, here: the end of ctx while the pause is stored must not hide that the try failed.
	end.stopping, end.over = ctx.Err() != nil, call.over.Load()
	if end.over {
		return holdBack // the process that has it goes on
	}
	// The activation can have ended all the same, and then only the lease has to run out.
	s.config.Log.Warn("participation: a try of the sweep ended and the call was not confirmed as given back; what is still open is tried again",
		"call", key.Call, "error", err)
	again, cancel := context.WithTimeout(context.WithoutCancel(ctx), requestLimit)
	defer cancel()
	const postpone = "postpone the next try"
	return !s.stored(key, postpone, call.write(postpone, func(own participationstore.Ownership) error {
		return s.store.Postpone(again, own, s.config.RetryFirst, s.config.RetryMost)
	}))
}

func (s *Sweeper) notClaimed(ctx context.Context, key participationstore.Key, err error) {
	if ctx.Err() != nil || errors.Is(err, participationstore.ErrOwned) { // we stop, or another process was faster
		s.config.Log.Debug("participation: the sweep left a call to another process", "call", key.Call, "error", err)
		return
	}
	s.config.Log.Warn("participation: the sweep has not claimed a call", "call", key.Call, "error", err)
}

// stored reports whether the database took when to look at the call again, and logs when it did not.
func (s *Sweeper) stored(key participationstore.Key, what string, err error) bool {
	if err != nil {
		s.config.Log.Warn("participation: the sweep has not stored its next try", "call", key.Call, "step", what, "error", err)
	}
	return err == nil
}
