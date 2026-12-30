// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package sandbox is the world a local stack books into: a restaurant that confirms every table it is asked for and a taxi service that
// confirms every ride, each recording what it did. It is for development and tests (the dev stack starts it); it has no connection to a
// real provider. Every booking is an effect that can be read back at GET /v1/effects, independently of the system that asked for it,
// so a scenario can say "exactly one table for four at 19:00" and be judged on what the provider holds, not on what the agent said.
//
// What it accepts is what the catalog says the capability takes (capabilities.Registry): input outside the schema is refused with 422,
// the provider's way to say no before creating anything.
package sandbox

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/robotelos/robotelos/faultkit/providerstub"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/inputschema"
)

// Capabilities are the capabilities the sandbox serves.
var Capabilities = []string{capabilities.RestaurantReserve, capabilities.TaxiBook}

// NewServer returns the sandbox provider server: the operations of the remote provider contract for each capability it serves, and the
// read-back of every effect.
func NewServer() *providerstub.Server { return newServer(nil) }

// newServer is NewServer with refused, which says whether a call that fits the schema is refused all the same; nil refuses none. Only
// the devtools build sets it (refuse_devtools.go).
func newServer(refused func(capability string, input json.RawMessage) error) *providerstub.Server {
	srv := providerstub.NewServer()
	issued := map[string]*providerstub.Bookings{capabilities.RestaurantReserve: providerstub.NewBookings(), capabilities.TaxiBook: providerstub.NewBookings()}
	reg := capabilities.Registry()
	for _, id := range Capabilities {
		def, ok := reg.Lookup(id)
		if !ok {
			panic("sandbox: " + id + " is not in the catalog") // a build-time defect, covered by a test
		}
		schema := def.InputSchema
		err := srv.Register(id, providerstub.ApplyFunc(func(_ context.Context, key string, input json.RawMessage) (json.RawMessage, error) {
			if issues := inputschema.Validate(schema, input); len(issues) > 0 {
				return nil, fmt.Errorf("sandbox: %s refused: %s %s", id, issues[0].Path, issues[0].Code)
			}
			if refused != nil {
				if err := refused(id, input); err != nil {
					return nil, err // the provider says no: 422, and no effect is recorded
				}
			}
			sum := sha256.Sum256([]byte(id + "\x00" + key))
			reservationID := "res_" + hex.EncodeToString(sum[:8])
			issued[id].Issue(reservationID)
			return json.Marshal(map[string]string{"status": "confirmed", "reservation_id": reservationID})
		}))
		if err != nil {
			panic(err) // the ids are fixed above
		}
	}
	// A table that was booked can be cancelled by its id (restaurant.cancel exists for tests only: the engine offers it on request).
	// A taxi can be cancelled by its id too, and neither service knows the bookings of the other.
	for id, bookings := range map[string]*providerstub.Bookings{providerstub.RestaurantCancel: issued[capabilities.RestaurantReserve], capabilities.TaxiCancel: issued[capabilities.TaxiBook]} {
		if err := srv.Register(id, bookings.CancelHandler()); err != nil {
			panic(err) // fixed names, registered once
		}
	}
	return srv
}
