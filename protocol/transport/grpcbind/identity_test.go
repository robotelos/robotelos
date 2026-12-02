// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package grpcbind

import (
	"testing"

	"google.golang.org/grpc/metadata"

	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/auth"
)

func TestTheIdentityMetadataAddsClaimsLikeTheHTTPHeaderDoes(t *testing.T) {
	gateway := auth.Static(map[string]server.Principal{"gateway-token": {ID: "par_gw", Account: "acct_1"}})
	identity := auth.Static(map[string]server.Principal{"user-token": {ID: "par_u", Account: "acct_1", Claims: map[string]string{"tier": "beta"}}})
	f := FromAuthWithIdentity(gateway, identity)

	p, ok := f(metadata.Pairs("authorization", "Bearer gateway-token", "x-auth-identity", "Bearer user-token"))
	if !ok || p.ID != "par_gw" || p.Claims["tier"] != "beta" || p.CallerClass != "gateway" {
		t.Fatalf("principal = %+v, ok = %v", p, ok)
	}
	if p, ok := f(metadata.Pairs("authorization", "Bearer gateway-token")); !ok || p.Claims != nil {
		t.Fatalf("without the identity: %+v, %v", p, ok)
	}
	if _, ok := f(metadata.Pairs("authorization", "Bearer gateway-token", "x-auth-identity", "Bearer nobody")); ok {
		t.Fatal("an identity that does not verify was accepted")
	}
	if _, ok := f(metadata.Pairs("x-auth-identity", "Bearer user-token")); ok {
		t.Fatal("the identity alone authenticated")
	}
}
