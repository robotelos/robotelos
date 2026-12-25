// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package drafthttp writes the draft of a message through a service that speaks a small contract of ours (ADR 0057 decision 5):
//
//   - POST /v1/drafts/write with a research.DraftQuery, answered with {"draft": "..."}: the text of the message, in the language asked for,
//     written from the purpose, the recipient in general words, the facts and the person's words, and from nothing else.
//
// The service runs the language model an operator chose; it is sent nothing about the account or the person but what the query holds.
// What it writes is checked before anybody sees it (research.CheckDraft). No such service ships with Robotelos.
package drafthttp

import (
	"context"
	"net/http"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/research"
)

// Client is a research.DraftWriter over the contract.
type Client struct{ write *research.Endpoint }

var _ research.DraftWriter = (*Client)(nil)

// New builds the client. key and client may be empty.
func New(base string, key research.Secret, client *http.Client) (*Client, error) {
	e, err := research.NewEndpoint(base, "/v1/drafts/write", key, client)
	if err != nil {
		return nil, err
	}
	return &Client{write: e}, nil
}

// Write implements research.DraftWriter.
func (c *Client) Write(ctx context.Context, q research.DraftQuery) (string, error) {
	var got struct {
		Draft string `json:"draft"`
	}
	if err := c.write.Post(ctx, q, &got); err != nil {
		return "", err
	}
	return got.Draft, nil
}
