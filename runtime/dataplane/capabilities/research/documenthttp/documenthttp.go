// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package documenthttp reads the documents an owner shared from a service that speaks a small contract of ours (ADR 0056): POST
// /v1/documents/dates with a research.DocumentQuery, answered with {"documents": [research.Document, ...]}. The service keeps the owner's
// allow-list of folders and runs the document model that reads the dated items; an operator wires it to a store whose documents they may
// read for the owner. No such service ships with Robotelos.
package documenthttp

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/research"
)

// Client is a research.DocumentSource over the contract.
type Client struct{ at *research.Endpoint }

var _ research.DocumentSource = (*Client)(nil)

// New builds the client. key and client may be empty.
func New(base string, key research.Secret, client *http.Client) (*Client, error) {
	at, err := research.NewEndpoint(base, "/v1/documents/dates", key, client)
	if err != nil {
		return nil, err
	}
	return &Client{at: at}, nil
}

// Documents implements research.DocumentSource. A document that cannot be read is answered as an empty one, with no items, so that it
// does not cost the person the others.
func (c *Client) Documents(ctx context.Context, q research.DocumentQuery) ([]research.Document, error) {
	var got struct {
		Documents []json.RawMessage `json:"documents"`
	}
	if err := c.at.Post(ctx, q, &got); err != nil {
		return nil, err
	}
	out := make([]research.Document, len(got.Documents))
	for i, raw := range got.Documents {
		var d research.Document
		if json.Unmarshal(raw, &d) == nil {
			out[i] = d
		}
	}
	return out, nil
}
