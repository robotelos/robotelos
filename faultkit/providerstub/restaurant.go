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
)

const RestaurantReserve = "restaurant.reserve"

// RestaurantProfile selects a deterministic outcome for the synthetic
// reservation provider.
type RestaurantProfile string

const (
	RestaurantConfirm RestaurantProfile = "confirm"
	RestaurantRefuse  RestaurantProfile = "refuse"
)

// RegisterRestaurant adds the reservation fixture to a generic provider
// server. A successful effect is retained by Server and is available through
// its independent /v1/effects read-back.
func RegisterRestaurant(server *Server, profile RestaurantProfile) error {
	if profile != RestaurantConfirm && profile != RestaurantRefuse {
		return fmt.Errorf("providerstub: unsupported restaurant profile %q", profile)
	}
	return server.Register(RestaurantReserve, ApplyFunc(func(_ context.Context, key string, _ json.RawMessage) (json.RawMessage, error) {
		if profile == RestaurantRefuse {
			return nil, errors.New("restaurant has no availability")
		}
		sum := sha256.Sum256([]byte(key))
		result, err := json.Marshal(map[string]string{
			"status": "confirmed", "reservation_id": "res_" + hex.EncodeToString(sum[:8]),
		})
		if err != nil {
			return nil, fmt.Errorf("providerstub: encode reservation result: %w", err)
		}
		return result, nil
	}))
}
