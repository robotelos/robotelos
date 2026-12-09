// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package providerstub

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
)

const (
	RestaurantReserve = "restaurant.reserve"
	// RestaurantCancel cancels a reservation by its id.
	RestaurantCancel = "restaurant.cancel"
)

// Bookings remembers the reservation ids a provider issued, so that a cancel can tell an id it issued from one it never did.
type Bookings struct {
	mu  sync.Mutex
	ids map[string]bool
}

// NewBookings returns an empty set of issued reservation ids.
func NewBookings() *Bookings { return &Bookings{ids: map[string]bool{}} }

// Issue records an id the provider handed out.
func (b *Bookings) Issue(id string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ids[id] = true
}

// CancelHandler applies a cancel by reservation id. A reservation id that was never issued is refused, so the server stores no effect.
// A repeat cancel of an id that is already cancelled is accepted: the reservation is not there, which is what the caller wanted.
func (b *Bookings) CancelHandler() ApplyHandler {
	return ApplyFunc(func(_ context.Context, _ string, input json.RawMessage) (json.RawMessage, error) {
		var in struct {
			ReservationID string `json:"reservation_id"`
		}
		if err := json.Unmarshal(input, &in); err != nil || in.ReservationID == "" {
			return nil, errors.New("providerstub: a cancel needs a reservation id")
		}
		b.mu.Lock()
		known := b.ids[in.ReservationID]
		b.mu.Unlock()
		if !known {
			return nil, fmt.Errorf("providerstub: reservation %q is unknown", in.ReservationID)
		}
		result, err := json.Marshal(map[string]string{"status": "cancelled", "reservation_id": in.ReservationID})
		if err != nil {
			return nil, fmt.Errorf("providerstub: encode cancel result: %w", err)
		}
		return result, nil
	})
}

// RestaurantProfile selects a deterministic outcome for the synthetic
// reservation provider.
type RestaurantProfile string

const (
	RestaurantConfirm RestaurantProfile = "confirm"
	RestaurantRefuse  RestaurantProfile = "refuse"
)

// RegisterRestaurant adds the reservation fixture to a generic provider
// server. A successful effect is retained by Server and is available through
// its independent /v1/effects read-back. It also serves restaurant.cancel for
// the reservations it issued.
func RegisterRestaurant(server *Server, profile RestaurantProfile) error {
	if profile != RestaurantConfirm && profile != RestaurantRefuse {
		return fmt.Errorf("providerstub: unsupported restaurant profile %q", profile)
	}
	bookings := NewBookings()
	if err := server.Register(RestaurantCancel, bookings.CancelHandler()); err != nil {
		return err
	}
	return server.Register(RestaurantReserve, ApplyFunc(func(_ context.Context, key string, _ json.RawMessage) (json.RawMessage, error) {
		if profile == RestaurantRefuse {
			return nil, errors.New("restaurant has no availability")
		}
		sum := sha256.Sum256([]byte(key))
		id := "res_" + hex.EncodeToString(sum[:8])
		result, err := json.Marshal(map[string]string{"status": "confirmed", "reservation_id": id})
		if err != nil {
			return nil, fmt.Errorf("providerstub: encode reservation result: %w", err)
		}
		bookings.Issue(id)
		return result, nil
	}))
}
