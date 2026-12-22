// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package offerhttp reads offers from a service that speaks a small contract of ours: POST /v1/offers/search with a research.OfferQuery,
// answered with {"offers": [research.Offer, ...]}. An operator puts it in front of a source whose data they may use (a licensed tariff
// service, a shop's own catalogue); no such service ships with Robotelos.
package offerhttp

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/research"
)

// Client is a research.OfferSource over the contract.
type Client struct{ at *research.Endpoint }

var _ research.OfferSource = (*Client)(nil)

// New builds the client. key and client may be empty.
func New(base string, key research.Secret, client *http.Client) (*Client, error) {
	at, err := research.NewEndpoint(base, "/v1/offers/search", key, client)
	if err != nil {
		return nil, err
	}
	return &Client{at: at}, nil
}

// Offers implements research.OfferSource. An offer that cannot be read is answered as an empty one, so that it is counted as left out and
// does not cost the person the others.
func (c *Client) Offers(ctx context.Context, q research.OfferQuery) ([]research.Offer, error) {
	var got struct {
		Offers []json.RawMessage `json:"offers"`
	}
	if err := c.at.Post(ctx, q, &got); err != nil {
		return nil, err
	}
	out := make([]research.Offer, len(got.Offers))
	for i, raw := range got.Offers {
		var o research.Offer
		if json.Unmarshal(raw, &o) == nil {
			out[i] = o
		}
	}
	return out, nil
}
