// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gatewaycmd

import (
	"context"
	"errors"
	"net/http"
	"time"
)

// server is what serve needs of *http.Server.
type server interface {
	ListenAndServe() error
	Shutdown(ctx context.Context) error
}

// serve runs srv until ctx ends. Then it closes the sessions first (the gateway refuses new ones and reports not ready from then on,
// while the server still answers), shuts the server down within timeout, and returns only after both finished: http.Server's
// ListenAndServe returns ErrServerClosed as soon as Shutdown begins, so returning then would let the process exit during the cleanup.
// A listen error is returned at once; nothing is closed or waited for then.
func serve(ctx context.Context, srv server, closeSessions func(), timeout time.Duration) error {
	done := make(chan struct{})
	failed := make(chan struct{})
	go func() {
		defer close(done)
		select {
		case <-ctx.Done():
		case <-failed:
			return
		}
		closeSessions()
		shutdown, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		close(failed)
		return err
	}
	<-done
	return nil
}
