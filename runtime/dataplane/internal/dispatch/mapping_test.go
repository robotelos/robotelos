// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dispatch

import (
	"errors"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/robotelos/robotelos/api/robotelos/execution"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/execution/hosts"
)

func TestMapHarnessStatusReturnsTheDomainSentinel(t *testing.T) {
	cases := []struct {
		code     codes.Code
		sentinel error
	}{
		{codes.InvalidArgument, execution.ErrInvalidRequest},
		{codes.AlreadyExists, execution.ErrConflict},
		{codes.FailedPrecondition, execution.ErrStaleAttempt},
		{codes.NotFound, execution.ErrNotFound},
	}
	for _, tc := range cases {
		err := mapHarnessStatus(status.Error(tc.code, "harness said no"))
		if !errors.Is(err, tc.sentinel) {
			t.Errorf("%v: err = %v, want it to match %v", tc.code, err, tc.sentinel)
		}
		if !strings.Contains(err.Error(), "harness said no") {
			t.Errorf("%v: err = %q, want the harness message kept", tc.code, err)
		}
	}
}

func TestMapHarnessStatusKeepsUnknownFailuresOutOfTheSentinels(t *testing.T) {
	err := mapHarnessStatus(status.Error(codes.Unavailable, "connection refused"))
	for _, sentinel := range []error{execution.ErrInvalidRequest, execution.ErrConflict, execution.ErrStaleAttempt, execution.ErrNotFound} {
		if errors.Is(err, sentinel) {
			t.Fatalf("err = %v matched %v; an unclassified failure must not look like a domain error", err, sentinel)
		}
	}
	if err.Error() != "harness call failed: connection refused" {
		t.Fatalf("err = %q", err)
	}
}

func TestMapHarnessStatusPassesNonStatusErrorsThrough(t *testing.T) {
	plain := errors.New("local failure")
	if got := mapHarnessStatus(plain); !errors.Is(got, plain) {
		t.Fatalf("got %v, want the same error back", got)
	}
}

// tunnelKey is only used for endpoints with a tunnel (see GRPCDialer.Conn).
func TestTunnelKeyDistinguishesTunnels(t *testing.T) {
	tunnel := func(authority string, headers map[string]string) hosts.Endpoint {
		return hosts.Endpoint{Address: "proxy.example:443", Tunnel: &hosts.Tunnel{Authority: authority, Headers: headers}}
	}
	base := tunnel("actor-a.example:50051", map[string]string{"x-route": "a", "x-tenant": "t1"})

	if tunnelKey(base) != tunnelKey(tunnel("actor-a.example:50051", map[string]string{"x-tenant": "t1", "x-route": "a"})) {
		t.Fatal("header order must not change the key: the CONNECT bytes are sorted, so the key must be too")
	}
	if tunnelKey(base) == tunnelKey(tunnel("actor-b.example:50051", map[string]string{"x-route": "a", "x-tenant": "t1"})) {
		t.Fatal("different actors must not share a connection")
	}
	if tunnelKey(base) == tunnelKey(tunnel("actor-a.example:50051", map[string]string{"x-route": "b", "x-tenant": "t1"})) {
		t.Fatal("different routing headers must not share a connection")
	}
}
