// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsync

import (
	"errors"
	"fmt"
	"time"

	"github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/auth"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	fleetv1 "github.com/robotelos/robotelos/api/robotelos/fleet/v1"
)

// defaultBookmarkInterval is how long an idle watch stream is silent before it says it is alive.
const defaultBookmarkInterval = 30 * time.Second

// SetBookmarkInterval sets how long an idle Watch stream waits before it sends a bookmark.
func (c *Coordinator) SetBookmarkInterval(d time.Duration) { c.bookmark = d }

type watchService struct {
	fleetv1.UnimplementedFleetWatchServer
	c   *Coordinator
	svc *grpcService
}

// Watch streams the fleet's revision: the current one at once, every change as it happens, and a bookmark when nothing
// changed for a while. The wait is the same notification-driven wait as WaitRevision's, so a
// watching fleet costs the database nothing while nothing changes.
func (s *watchService) Watch(req *fleetv1.WatchRequest, stream grpc.ServerStreamingServer[fleetv1.WatchEvent]) error {
	ctx := stream.Context()
	fleetID := identityOf(ctx).ID
	token, _ := auth.AuthFromMD(ctx, "bearer")
	after := req.GetAfter()
	// The stream says it is open at once: the current revision when it is above after, otherwise a bookmark. A
	// client behind a proxy that holds response headers until the first message (as grpc-gateway does) then
	// knows it is connected, and one that is not does not wait for the bookmark interval.
	current, err := s.c.Revision(ctx, fleetID)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return s.svc.fail(ctx, "Watch", err)
	}
	if err := stream.Send(&fleetv1.WatchEvent{Revision: current, Bookmark: current <= after}); err != nil {
		return fmt.Errorf("send the opening revision event: %w", err)
	}
	after = max(after, current)
	for {
		rev, err := s.c.WaitRevision(ctx, fleetID, after, s.c.bookmark)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return s.svc.fail(ctx, "Watch", err)
		}
		event := &fleetv1.WatchEvent{Revision: rev, Bookmark: rev <= after}
		if rev > after {
			after = rev
		} else if _, err := s.c.Authenticate(ctx, token); err != nil {
			// A bookmark is when a revoked credential is noticed: the stream ends, and a new one is refused.
			if errors.Is(err, ErrUnauthenticated) {
				return status.Error(codes.Unauthenticated, "the credential is unknown or revoked")
			}
			return s.svc.fail(ctx, "Watch", err)
		}
		if err := stream.Send(event); err != nil {
			return fmt.Errorf("send a revision event: %w", err)
		}
	}
}
