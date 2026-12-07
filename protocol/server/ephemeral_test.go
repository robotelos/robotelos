// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/server/storetest"
)

type unavailableInterestBus struct{ store.EphemeralBus }

func (unavailableInterestBus) Watch(context.Context, string) (func(), error) {
	return nil, errors.New("listener unavailable")
}

func TestPresenceIsNotAdvertisedWhenBusWatchFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		st := memstore.New()
		storetest.Seed(t, st, "conv_watch")
		presence := memstore.NewPresence(nil)
		s := &Server{
			store: st, presence: presence, presenceLease: time.Minute,
			log: slog.Default(), bus: unavailableInterestBus{},
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go s.holdListener(ctx, &session{connID: "test"}, "conv_watch")
		synctest.Wait()
		listeners, err := presence.Listeners(ctx, "acct", "conv_watch")
		if err != nil {
			t.Fatal(err)
		}
		if len(listeners) != 0 {
			t.Fatalf("advertised %d listeners despite failed Watch", len(listeners))
		}
	})
}
