// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/transport"
)

// RetryPolicy bounds how a Reliable client retries. The zero value selects the
// defaults of DefaultRetryPolicy.
type RetryPolicy struct {
	// MaxAttempts is the total number of tries, first included. Default 6.
	MaxAttempts int
	// BaseDelay is the wait before the first retry; it doubles each time. Default 100 ms.
	BaseDelay time.Duration
	// MaxDelay caps the wait. Default 5 s.
	MaxDelay time.Duration
	// AttemptTimeout bounds one try, so a response that never arrives on an open
	// connection also leads to a retry. Default 10 s.
	AttemptTimeout time.Duration
}

// DefaultRetryPolicy returns the defaults.
func DefaultRetryPolicy() RetryPolicy {
	return RetryPolicy{MaxAttempts: 6, BaseDelay: 100 * time.Millisecond, MaxDelay: 5 * time.Second, AttemptTimeout: 10 * time.Second}
}

func (p RetryPolicy) withDefaults() RetryPolicy {
	d := DefaultRetryPolicy()
	if p.MaxAttempts < 1 {
		p.MaxAttempts = d.MaxAttempts
	}
	if p.BaseDelay <= 0 {
		p.BaseDelay = d.BaseDelay
	}
	if p.MaxDelay <= 0 {
		p.MaxDelay = d.MaxDelay
	}
	if p.AttemptTimeout <= 0 {
		p.AttemptTimeout = d.AttemptTimeout
	}
	return p
}

// delay is exponential backoff with full jitter.
func (p RetryPolicy) delay(attempt int) time.Duration {
	d := min(p.BaseDelay<<min(attempt, 20), p.MaxDelay)
	return time.Duration(rand.Int64N(int64(d) + 1))
}

// Reliable sends commands through a connection that it opens on demand and
// reopens after a failure, and retries a command that may not have arrived.
//
// Retrying is safe because every retry carries the same command_id and payload:
// the server returns the original receipt instead of committing twice. A
// REJECTED, CONFLICT or STALE receipt is an answer, not a failure, and is never
// retried.
type Reliable struct {
	dial   DialFunc
	policy RetryPolicy

	mu sync.Mutex
	c  *Client
}

// NewReliable returns a Reliable client. dial must return an initialized client.
func NewReliable(dial DialFunc, policy RetryPolicy) *Reliable {
	return &Reliable{dial: dial, policy: policy.withDefaults()}
}

// Close closes the current connection, if any.
func (r *Reliable) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.c == nil {
		return nil
	}
	err := r.c.Close()
	r.c = nil
	return err
}

func (r *Reliable) conn(ctx context.Context) (*Client, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.c != nil {
		return r.c, nil
	}
	c, err := r.dial(ctx)
	if err != nil {
		return nil, err
	}
	r.c = c
	return c, nil
}

// drop discards a connection that failed, unless a newer one replaced it.
func (r *Reliable) drop(c *Client) {
	r.mu.Lock()
	if r.c == c {
		r.c = nil
	}
	r.mu.Unlock()
	_ = c.Close()
}

// retryable tells whether a failed try may be repeated, and whether the
// connection must be replaced first.
func retryable(err error) (retry, reconnect bool) {
	var pe *protocol.Error
	switch {
	case err == nil:
		return false, false
	case errors.As(err, &pe):
		return pe.Retryable, false
	case errors.Is(err, context.Canceled):
		return false, false
	default:
		// A transport failure, a closed connection or a try that timed out.
		return true, true
	}
}

// Command sends cmd and retries under the policy. The command_id must be set by
// the caller and stay the same across retries, which Command guarantees by
// resending the same value.
// A server that refuses the login (transport.RefusedError) ends the command at once.
func (r *Reliable) Command(ctx context.Context, cmd protocol.Command) (protocol.Receipt, error) {
	if cmd.CommandID == "" {
		return protocol.Receipt{}, errors.New("client: a retried command needs a command_id")
	}
	var last error
	var serverWait time.Duration // a floor for the next wait, from the server's retry_after_ms
	for attempt := range r.policy.MaxAttempts {
		if attempt > 0 {
			select {
			case <-time.After(max(r.policy.delay(attempt-1), serverWait)):
			case <-ctx.Done():
				return protocol.Receipt{}, ctx.Err()
			}
		}
		c, err := r.conn(ctx)
		if err == nil {
			actx, cancel := context.WithTimeout(ctx, r.policy.AttemptTimeout)
			var rcp protocol.Receipt
			rcp, err = c.Command(actx, cmd)
			cancel()
			if err == nil {
				return rcp, nil
			}
			if ctx.Err() != nil {
				return protocol.Receipt{}, ctx.Err()
			}
			if retry, reconnect := retryable(err); retry {
				if reconnect {
					r.drop(c)
				}
				serverWait = 0
				var pe *protocol.Error
				if errors.As(err, &pe) && pe.RetryAfterMs > 0 {
					serverWait = time.Duration(pe.RetryAfterMs) * time.Millisecond
				}
				last = err
				continue
			}
			return protocol.Receipt{}, err
		}
		if ctx.Err() != nil {
			return protocol.Receipt{}, ctx.Err()
		}
		if _, refused := errors.AsType[*transport.RefusedError](err); refused {
			return protocol.Receipt{}, fmt.Errorf("client: command %s: %w", cmd.CommandID, err)
		}
		last = err // could not connect: try again after the backoff
	}
	return protocol.Receipt{}, fmt.Errorf("client: command %s failed after %d attempts: %w", cmd.CommandID, r.policy.MaxAttempts, last)
}

// SendText submits a plain text message with retries.
func (r *Reliable) SendText(ctx context.Context, conversationID, commandID, text string) (protocol.Receipt, error) {
	cmd, err := textCommand(conversationID, commandID, text)
	if err != nil {
		return protocol.Receipt{}, err
	}
	return r.Command(ctx, cmd)
}
