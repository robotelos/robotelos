// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package memstore_test

import (
	"testing"

	"github.com/robotelos/robotelos/protocol/server/faulttest"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/server/storetest"
)

func TestConformance(t *testing.T) {
	storetest.Run(t, func() store.Store { return memstore.New() })
}

func TestPresenceConformance(t *testing.T) {
	shared := memstore.NewPresence(nil)
	storetest.RunPresence(t, func() store.Presence { return shared })
}

func TestBusConformance(t *testing.T) {
	shared := memstore.NewBus()
	storetest.RunBus(t, func() store.EphemeralBus { return shared })
}

func TestInterestBusConformance(t *testing.T) {
	shared := memstore.NewBus()
	storetest.RunBus(t, func() store.EphemeralBus { return shared.Node() })
	storetest.RunInterest(t, func() store.InterestBus { return shared.Node() })
}

func TestFaultScenarios(t *testing.T) {
	faulttest.Run(t, func() store.Store { return memstore.New() })
}
