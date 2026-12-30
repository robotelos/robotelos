// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/faultkit/proxy"
	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/transport/websocket"
)

// The network goes silent without closing anything, and events are written meanwhile. The client notices by itself, dials
// again, and its handler has seen every event once.
func TestFollowRecoversFromAConnectionThatWentSilent(t *testing.T) {
	const before, during = 3, 5
	srv := newMockServer(t)
	writer := pipeWriter(t, srv)
	conv := newConversation(t, writer, "mock")
	url, requests := gatedServer(t, srv, func(int32) int { return 0 })
	path := proxy.New(t, strings.TrimPrefix(url, "ws://"))

	fctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	subscribed, caughtUp := make(chan struct{}), make(chan struct{})
	write := func(from, n int) error {
		for i := from; i < from+n; i++ {
			if _, err := writer.SendText(fctx, conv, fmt.Sprintf("s-%d", i), fmt.Sprintf("m%d", i)); err != nil {
				return fmt.Errorf("message %d: %w", i, err)
			}
		}
		return nil
	}
	var dialsBeforeStall int32
	written := make(chan error, 1)
	go func() {
		written <- func() error {
			for _, step := range []struct {
				ready   chan struct{}
				from, n int
			}{{subscribed, 0, before}, {caughtUp, before, during}} {
				select {
				case <-step.ready:
				case <-fctx.Done():
					return fctx.Err()
				}
				if step.ready == caughtUp {
					dialsBeforeStall = requests.Load()
					path.Stall()
				}
				if err := write(step.from, step.n); err != nil {
					return err
				}
			}
			return nil
		}()
	}()

	done := errors.New("done")
	var last uint64
	first, replies := true, 0
	dial := webSocketDialer("ws://"+path.Addr(), websocket.WithClientKeepAlive(50*time.Millisecond, 300*time.Millisecond))
	err := client.Follow(fctx, dial, conv, client.FollowOptions{Backoff: shortBackoff},
		func(sub *client.Subscription, batch []protocol.Frame, _ bool) error {
			if len(batch) == 0 {
				at := sub.View().Cursor.Sequence
				if first {
					first, last = false, at
					close(subscribed)
				} else if at != last {
					t.Errorf("resumed at %d, the handler had seen %d", at, last)
				}
			}
			for _, f := range batch {
				if f.Cursor.Sequence != last+1 {
					t.Errorf("a missing or repeated event: %d after %d", f.Cursor.Sequence, last)
				}
				last = f.Cursor.Sequence
			}
			had := replies
			replies = countAgentMessages(sub.View())
			if had < before && replies >= before {
				close(caughtUp)
			}
			if replies == before+during {
				return done
			}
			return nil
		})
	cancel()
	if werr := <-written; werr != nil {
		t.Errorf("writer: %v", werr)
	}
	if !errors.Is(err, done) {
		t.Fatalf("Follow ended with %v after %d replies", err, replies)
	}
	if after := requests.Load(); after <= dialsBeforeStall {
		t.Errorf("%d dials before the stall and %d in the end: Follow did not dial again", dialsBeforeStall, after)
	}
}
