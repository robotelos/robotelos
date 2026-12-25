// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package documenthttp reads the documents an owner shared from a service that speaks a small contract of ours (ADR 0056), and keeps the
// owner's corrections there:
//
//   - POST /v1/documents/dates with a research.DocumentQuery, answered with {"documents": [research.Document, ...], "corrections":
//     [research.Correction, ...]}, the owner's corrections oldest first. The service answers the documents by what they are about, not
//     by the days the model read from them, and answers every correction of the owner: a correction may move an item into the days
//     asked for;
//   - POST /v1/documents/corrections with a research.CorrectionRequest, answered with {"id": "..."}: kept once under its key, and the
//     same id when asked again with that key;
//   - POST /v1/documents/corrections/lookup with {"owner": "...", "key": "..."}, answered with {"id": "...", "found": true|false}.
//
// The service keeps the owner's allow-list of folders and runs the document model that reads the dated items; an operator wires it to a
// store whose documents they may read for the owner. A correction is the owner's note next to a document: the document stays as it is.
// No such service ships with Robotelos.
package documenthttp

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/research"
)

// Client is a research.DocumentSource and a research.DocumentCorrector over the contract.
type Client struct{ dates, correct, lookup *research.Endpoint }

var (
	_ research.DocumentSource    = (*Client)(nil)
	_ research.DocumentCorrector = (*Client)(nil)
)

// New builds the client. key and client may be empty.
func New(base string, key research.Secret, client *http.Client) (*Client, error) {
	var c Client
	for _, e := range []struct {
		path string
		at   **research.Endpoint
	}{{"/v1/documents/dates", &c.dates}, {"/v1/documents/corrections", &c.correct}, {"/v1/documents/corrections/lookup", &c.lookup}} {
		at, err := research.NewEndpoint(base, e.path, key, client)
		if err != nil {
			return nil, err
		}
		*e.at = at
	}
	return &c, nil
}

// Documents implements research.DocumentSource. A document that cannot be read is answered as an empty one, with no items, so that it
// does not cost the person the others.
func (c *Client) Documents(ctx context.Context, q research.DocumentQuery) (research.Shared, error) {
	var got struct {
		Documents   []json.RawMessage `json:"documents"`
		Corrections []json.RawMessage `json:"corrections"`
	}
	if err := c.dates.Post(ctx, q, &got); err != nil {
		return research.Shared{}, err
	}
	out := research.Shared{Documents: make([]research.Document, len(got.Documents))}
	for i, raw := range got.Documents {
		var d research.Document
		if json.Unmarshal(raw, &d) == nil {
			out.Documents[i] = d
		}
	}
	for _, raw := range got.Corrections { // a correction that cannot be read is not used
		var k research.Correction
		if json.Unmarshal(raw, &k) == nil {
			out.Corrections = append(out.Corrections, k)
		}
	}
	return out, nil
}

// Correct implements research.DocumentCorrector.
func (c *Client) Correct(ctx context.Context, r research.CorrectionRequest) (string, error) {
	var got struct {
		ID string `json:"id"`
	}
	if err := c.correct.Post(ctx, r, &got); err != nil {
		return "", err
	}
	return got.ID, nil
}

// Corrected implements research.DocumentCorrector.
func (c *Client) Corrected(ctx context.Context, owner, key string) (string, bool, error) {
	var got struct {
		ID    string `json:"id"`
		Found bool   `json:"found"`
	}
	if err := c.lookup.Post(ctx, map[string]string{"owner": owner, "key": key}, &got); err != nil {
		return "", false, err
	}
	return got.ID, got.Found && got.ID != "", nil
}
