// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package grpcbind

import (
	"context"
	"testing"

	"google.golang.org/grpc/metadata"

	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/auth"
)

type endUsers map[string]auth.EndUser

func (e endUsers) VerifyEndUser(_ context.Context, token string) (auth.EndUser, error) {
	if u, ok := e[token]; ok {
		return u, nil
	}
	return auth.EndUser{}, auth.ErrUnauthenticated
}

func TestTheMetadataIsAdmittedByTheSameRulesAsTheHTTPHeaders(t *testing.T) {
	a, err := auth.NewAdmission(auth.AdmissionConfig{
		Credentials: auth.Static(map[string]server.Principal{"gateway-token": {ID: "par_gw", Account: "acct_1"}, "direct-token": {ID: "par_una", Account: "acct_1"}}),
		Gateways:    []auth.CredentialID{{Account: "acct_1", ID: "par_gw"}},
		EndUsers:    endUsers{"user-token": {Principal: server.Principal{ID: "par_xu", Account: "acct_1", Claims: map[string]string{"tier": "beta"}}, Gateway: "par_gw"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	f := FromAdmission(a)
	p, ok := f(metadata.Pairs("authorization", "Bearer gateway-token", "x-auth-identity", "Bearer user-token"))
	if !ok || p.Claims["tier"] != "beta" || p.CallerClass != auth.CallerGateway {
		t.Fatalf("principal = %+v, ok = %v", p, ok)
	}
	if p, ok := f(metadata.Pairs("authorization", "Bearer direct-token")); !ok || p.ID != "par_una" {
		t.Fatalf("a direct login: %+v, %v", p, ok)
	}
	for name, md := range map[string]metadata.MD{
		"a gateway without an identity":              metadata.Pairs("authorization", "Bearer gateway-token"),
		"an identity that does not verify":           metadata.Pairs("authorization", "Bearer gateway-token", "x-auth-identity", "Bearer nobody"),
		"an identity beside a credential not marked": metadata.Pairs("authorization", "Bearer direct-token", "x-auth-identity", "Bearer user-token"),
		"the identity alone":                         metadata.Pairs("x-auth-identity", "Bearer user-token"),
	} {
		if _, ok := f(md); ok {
			t.Errorf("%s was accepted", name)
		}
	}
}
