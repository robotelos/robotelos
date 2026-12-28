// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package venuehttp reads places that can be booked from a service that speaks a small contract of ours: POST /v1/venues/search with a
// research.VenueQuery, answered with {"venues": [research.Venue, ...]}. An operator puts it in front of a source whose data they may use
// (a booking platform they have an agreement with, a city guide of their own); no such service ships with Robotelos.
package venuehttp

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/research"
)

// Client is a research.VenueSource over the contract.
type Client struct{ at *research.Endpoint }

var _ research.VenueSource = (*Client)(nil)

// New builds the client. key and client may be empty.
func New(base string, key research.Secret, client *http.Client) (*Client, error) {
	at, err := research.NewEndpoint(base, "/v1/venues/search", key, client)
	if err != nil {
		return nil, err
	}
	return &Client{at: at}, nil
}

// Venues implements research.VenueSource. A place that cannot be read is answered as an empty one, so that it is counted as left out and
// does not cost the person the others.
func (c *Client) Venues(ctx context.Context, q research.VenueQuery) ([]research.Venue, error) {
	var got struct {
		Venues []json.RawMessage `json:"venues"`
	}
	if err := c.at.Post(ctx, q, &got); err != nil {
		return nil, err
	}
	out := make([]research.Venue, len(got.Venues))
	for i, raw := range got.Venues {
		var v research.Venue
		if json.Unmarshal(raw, &v) == nil {
			out[i] = v
		}
	}
	return out, nil
}
