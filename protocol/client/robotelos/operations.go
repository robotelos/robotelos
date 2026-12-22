// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package robotelos

import (
	"context"

	"github.com/robotelos/robotelos/protocol/client"
)

// Call sends a request for an operation that the server registered beside the protocol's own, such as
// one about the person rather than a conversation, and decodes its result into out (nil discards it).
// HasServerFeature tells whether the server offers it. Like a command, the request is repeated after a
// lost connection or a retryable answer; the server's operations are idempotent for that reason, and
// one that changes something takes a request id in its body, which the repeat reuses.
func (c *Client) Call(ctx context.Context, op string, body, out any) error {
	return c.call(ctx, op, func(ctx context.Context, cl *client.Client) error {
		return cl.Call(ctx, op, body, out)
	})
}
