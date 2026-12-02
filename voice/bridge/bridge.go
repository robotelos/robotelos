// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package bridge carries the conversation protocol between a customer whose only connection is a
// LiveKit room (the protocol runs over the room's data lane) and the Robotelos server. The voice
// gateway holds one bridge per customer in a call: the lane side is the customer's data packets, the
// other side is a protocol connection to the server opened as that customer.
//
// The bridge looks at no message. It cannot give the customer more than their own connection
// could, and it adds no authority: who the customer is, is decided by whom the upstream connection
// was opened for, never by anything inside a packet. A connection that ends on either side ends
// the other: a customer that leaves the room cancels nothing (a disconnect releases only the
// subscription, INV-08), and a server that closes is a disconnect for the customer, who resumes
// from the checkpoint on a new connection.
package bridge

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/robotelos/robotelos/protocol/transport"
)

// Run relays messages in both directions until one side ends or ctx does, and closes both. It
// returns nil when a side closed normally and the error of a side that failed otherwise.
func Run(ctx context.Context, customer, upstream transport.Conn) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		fail error
	)
	pump := func(from, to transport.Conn, what string) {
		defer wg.Done()
		defer cancel()
		for {
			m, err := from.Recv(ctx)
			if err != nil {
				if ctx.Err() == nil && !errors.Is(err, transport.ErrClosed) {
					mu.Lock()
					fail = errors.Join(fail, fmt.Errorf("bridge: receive from the %s: %w", what, err))
					mu.Unlock()
				}
				return
			}
			if err := to.Send(ctx, m); err != nil {
				if ctx.Err() == nil && !errors.Is(err, transport.ErrClosed) {
					mu.Lock()
					fail = errors.Join(fail, fmt.Errorf("bridge: send to the other side of the %s: %w", what, err))
					mu.Unlock()
				}
				return
			}
		}
	}
	wg.Add(2)
	go pump(customer, upstream, "customer")
	go pump(upstream, customer, "server")
	<-ctx.Done()
	_ = customer.Close()
	_ = upstream.Close()
	wg.Wait()
	mu.Lock()
	defer mu.Unlock()
	return fail
}

// RunLazy is Run for a customer whose connection to the server is not opened until the customer
// speaks: a customer that joins a room and never says anything costs no connection, and one that comes
// back after a drop gets a new one. The first message is not lost. A server that cannot be reached ends
// the customer's connection and is returned as the reason.
func RunLazy(ctx context.Context, customer transport.Conn, dial func(ctx context.Context) (transport.Conn, error)) error {
	first, err := customer.Recv(ctx)
	if err != nil {
		_ = customer.Close()
		if ctx.Err() != nil || errors.Is(err, transport.ErrClosed) {
			return nil
		}
		return fmt.Errorf("bridge: receive from the customer: %w", err)
	}
	upstream, err := dial(ctx)
	if err != nil {
		_ = customer.Close()
		return fmt.Errorf("bridge: reach the server: %w", err)
	}
	if err := upstream.Send(ctx, first); err != nil {
		_ = customer.Close()
		_ = upstream.Close()
		if ctx.Err() != nil || errors.Is(err, transport.ErrClosed) {
			return nil
		}
		return fmt.Errorf("bridge: send the first message to the server: %w", err)
	}
	return Run(ctx, customer, upstream)
}
