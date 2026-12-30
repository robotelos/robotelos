// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package asterisk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/coder/websocket"
)

// eventLimit bounds one event.
const eventLimit = 1 << 20

// Event is what is read of an ARI event.
type Event struct {
	Type    string  `json:"type"`
	Channel Channel `json:"channel"`
	// Playback is set on the events of a playback.
	Playback *Playback `json:"playback"`
}

// Playback is the playback of an event.
type Playback struct {
	ID        string `json:"id"`
	State     string `json:"state"`
	TargetURI string `json:"target_uri"`
}

// Channel is the channel of an event.
type Channel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Events is the event stream of the Stasis application of a client.
type Events struct {
	conn  *websocket.Conn
	close sync.Once
}

// Events listens for the events of the Stasis application. The connection stays open after ctx has ended, until Close or
// until the context of a Next ends.
func (c *Client) Events(ctx context.Context) (*Events, error) {
	uri := c.base.JoinPath("events")
	uri.Scheme = "ws" + strings.TrimPrefix(uri.Scheme, "http")
	uri.RawQuery = url.Values{"app": {c.app}}.Encode()
	header := &http.Request{Header: http.Header{}}
	header.SetBasicAuth(c.user, c.password)
	conn, _, err := websocket.Dial(ctx, uri.String(), &websocket.DialOptions{HTTPClient: c.http, HTTPHeader: header.Header}) //nolint:bodyclose // Dial closes it
	if err != nil {
		return nil, fmt.Errorf("asterisk: listen for ARI events: %w", withoutURL(err))
	}
	conn.SetReadLimit(eventLimit)
	return &Events{conn: conn}, nil
}

// Next returns the next event, or an error when the connection or ctx ends. It is not safe for concurrent use. When its ctx
// ends, the socket is closed and every later Next fails.
func (e *Events) Next(ctx context.Context) (Event, error) {
	for {
		_, body, err := e.conn.Read(ctx)
		if err != nil {
			return Event{}, fmt.Errorf("asterisk: read ARI event: %w", withoutURL(err))
		}
		var event Event
		// A message that is not JSON says nothing about a channel, and ending the stream for it would lose the events after it.
		if json.Unmarshal(body, &event) == nil {
			return event, nil
		}
	}
}

// Close ends the connection, and with it a pending Next. It may be called again, and beside a Next.
func (e *Events) Close() error {
	var err error
	e.close.Do(func() { err = e.conn.CloseNow() })
	// The connection is closed already when the context of a Next has ended.
	if err != nil && !errors.Is(err, net.ErrClosed) {
		return fmt.Errorf("asterisk: close ARI events: %w", err)
	}
	return nil
}
