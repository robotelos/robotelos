// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package photohttp reads facts from a photo through a service that speaks a small contract of ours (ADR 0057 decision 2):
//
//   - POST /v1/photos/read with a research.PhotoQuery (the image base64 encoded, as JSON writes bytes), answered with {"facts":
//     [research.PhotoFact, ...]}: each fact with how it was obtained, "label" with the text it was read from or "seen".
//
// The service runs the vision model an operator chose; it is sent the photo and the names of the facts, nothing about the account or the
// person. No such service ships with Robotelos.
package photohttp

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/research"
)

// Client is a research.PhotoReader over the contract.
type Client struct{ read *research.Endpoint }

var _ research.PhotoReader = (*Client)(nil)

// New builds the client. key and client may be empty.
func New(base string, key research.Secret, client *http.Client) (*Client, error) {
	e, err := research.NewEndpoint(base, "/v1/photos/read", key, client)
	if err != nil {
		return nil, err
	}
	return &Client{read: e}, nil
}

// Read implements research.PhotoReader. A fact that cannot be read is left out.
func (c *Client) Read(ctx context.Context, q research.PhotoQuery) ([]research.PhotoFact, error) {
	var got struct {
		Facts []json.RawMessage `json:"facts"`
	}
	if err := c.read.Post(ctx, q, &got); err != nil {
		return nil, err
	}
	var out []research.PhotoFact
	for _, raw := range got.Facts {
		var f research.PhotoFact
		if json.Unmarshal(raw, &f) == nil {
			out = append(out, f)
		}
	}
	return out, nil
}
