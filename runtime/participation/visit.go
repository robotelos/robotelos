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
// says that the database has not stored when to look at the call again.
//
// The Call does the work: its loop removes the leftover and waits for the proof. The visit only waits, and gives the call back.
func (s *Sweeper) visit(ctx context.Context, key participationstore.Key, claimed func()) (holdBack bool) {
	over := time.NewTimer(s.config.Attempt)
	defer over.Stop()
	call, err := own(ctx, Config{
		Key: key, Owner: s.config.Owner, Installation: s.config.Installation, Provider: s.config.Provider, Inventory: s.config.Inventory,
		Renew: s.config.Renew, Dismissed: func(string) {}, Log: s.config.Log, // it brings no assistant in, so nobody has to be told
	}, s.store)
	if err != nil {
		s.notClaimed(ctx, key, err)
		return true
	}
	claimed()
	holdBack = !s.schedule(ctx, call, "count a try", s.store.StartCheck)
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
		s.config.Log.Info("participation: the sweep has cleaned a call up", "call", key.Call)
		return holdBack
	}
	call.stop()
	<-call.stopped
	if call.over.Load() {
		return holdBack // the process that has it goes on
	}
	// The activation can have ended all the same, and then only the lease has to run out.
	s.config.Log.Warn("participation: a try of the sweep ended and the call was not confirmed as given back; what is still open is tried again",
		"call", key.Call, "error", err)
	return !s.schedule(context.WithoutCancel(ctx), call, "postpone the next try", s.store.Postpone)
}

func (s *Sweeper) notClaimed(ctx context.Context, key participationstore.Key, err error) {
	if ctx.Err() != nil || errors.Is(err, participationstore.ErrOwned) { // we stop, or another process was faster
		s.config.Log.Debug("participation: the sweep left a call to another process", "call", key.Call, "error", err)
		return
	}
	s.config.Log.Warn("participation: the sweep has not claimed a call", "call", key.Call, "error", err)
}

// schedule stores when to look at the call again, and reports whether the database took it.
func (s *Sweeper) schedule(
	ctx context.Context, call *Call, what string,
	set func(ctx context.Context, own participationstore.Ownership, first, most time.Duration) error,
) bool {
	ctx, cancel := context.WithTimeout(ctx, requestLimit)
	defer cancel()
	err := call.write(what, func(own participationstore.Ownership) error {
		return set(ctx, own, s.config.RetryFirst, s.config.RetryMost)
	})
	if err != nil {
		s.config.Log.Warn("participation: the sweep has not stored its next try", "call", call.config.Key.Call, "error", err)
	}
	return err == nil
}
