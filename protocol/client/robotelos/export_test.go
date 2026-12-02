// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package robotelos

import (
	"context"

	"github.com/robotelos/robotelos/protocol/client"
)

// SetRedial lets a test with an in-memory connection reconnect.
func SetRedial(c *Client, dial func(context.Context) (*client.Client, error)) {
	c.redial = func(ctx context.Context) (*client.Client, string, string, error) {
		cl, err := dial(ctx)
		return cl, c.principal, "pipe", err
	}
}
