// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpconn

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/mcpclient"
)

// hangingConnections never answers until its context ends, as a database that does not respond.
type hangingConnections struct{}

func (hangingConnections) Connection(ctx context.Context, _ Key) (Connection, error) {
	<-ctx.Done()
	return Connection{}, ctx.Err()
}

// The lookup runs before the call's own limit, so it has a bound of its own: a lookup that hangs ends after
// LookupLimit as not sent, and the whole call stays inside the lease.
func TestALookupThatHangsEndsAfterItsBoundAsNotSent(t *testing.T) {
	r := NewRunner(hangingConnections{}, mcpclient.New(mcpclient.Policy{}, mcpclient.DefaultLimits()))
	start := time.Now()
	_, err := r.CallTool(context.Background(), key, "echo", nil, "")
	if took := time.Since(start); took > LookupLimit+time.Second {
		t.Fatalf("the lookup took %s, want at most about %s", took, LookupLimit)
	}
	if !errors.Is(err, ErrNotSent) {
		t.Fatalf("err = %v, want not sent", err)
	}
	if LookupLimit > 5*time.Second {
		t.Fatalf("LookupLimit = %s: with the 7.5s of the release check, the 60s call and 1s close it must keep the 75s lease", LookupLimit)
	}
}
