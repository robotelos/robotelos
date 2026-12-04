// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package intakegrants_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/accounts"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/apiaccess"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/apiidentity"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/signingkeys"
	"github.com/robotelos/robotelos/runtime/internal/intakegrant"
)

type selector struct{}

func (selector) SelectableAccount(_ context.Context, _, accountID string) (accounts.Account, error) {
	return accounts.Account{ID: accountID, AccountRole: "owner"}, nil
}

func newRing(t *testing.T) *signingkeys.Ring {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ring, err := signingkeys.New(key)
	if err != nil {
		t.Fatal(err)
	}
	return ring
}

// authenticate runs a bearer token through the Control API's verifier. It returns nil only when the token authenticated as a
// principal of the control plane; every other outcome is a refusal.
func authenticate(t *testing.T, ring *signingkeys.Ring, token string) error {
	t.Helper()
	v := apiaccess.NewVerifier(ring.JWKS)
	ctx := metadata.NewIncomingContext(t.Context(), metadata.Pairs("authorization", "Bearer "+token))
	out, err := v.AuthFunc(nil)(ctx)
	if err != nil {
		return err //nolint:wrapcheck // the status error is what the test inspects
	}
	if _, ok := apiidentity.FromContext(out); !ok {
		return status.Error(codes.Unauthenticated, "no principal")
	}
	return nil
}

// One key, one issuer, two audiences (ADR 0029, decision 9): an intake grant must not act as an API token, and an API
// token must not act as an intake grant.
func TestAnIntakeGrantIsRefusedByTheAPIVerifierAndAnAPITokenByTheGrantVerifier(t *testing.T) {
	ring := newRing(t)
	fleet, account, actor := uuid.NewString(), uuid.NewString(), uuid.NewString()

	issuer, err := intakegrant.NewIssuer(ring)
	if err != nil {
		t.Fatal(err)
	}
	grant, err := issuer.Sign(intakegrant.Grant{Fleet: fleet, Account: account, Environment: "prod", SecretRef: "secret://models/" + uuid.NewString(), VersionID: uuid.NewString(), Actor: actor})
	if err != nil {
		t.Fatal(err)
	}
	api, err := apiaccess.NewIssuer(selector{}, ring)
	if err != nil {
		t.Fatal(err)
	}
	apiToken, err := api.Issue(t.Context(), apiidentity.Principal{UserID: actor}, account, []string{"agents:read"})
	if err != nil {
		t.Fatalf("build the control API token: %v", err)
	}

	// Controls: each token is good at its own verifier, so the refusals below come from the audience and nothing else.
	if err := authenticate(t, ring, apiToken.AccessToken); err != nil {
		t.Fatalf("the control: the API token is refused by the API verifier: %v", err)
	}
	grants, err := intakegrant.NewVerifier(func(context.Context) ([]byte, error) { return ring.JWKS(), nil }, fleet)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := grants.Verify(t.Context(), grant.Value); err != nil {
		t.Fatalf("the control: the grant is refused by the grant verifier: %v", err)
	}

	if err := authenticate(t, ring, grant.Value); status.Code(err) != codes.Unauthenticated {
		t.Errorf("the API verifier took an intake grant: %v", err)
	}
	if _, err := grants.Verify(t.Context(), apiToken.AccessToken); !errors.Is(err, intakegrant.ErrInvalid) {
		t.Errorf("the grant verifier took an API token: %v", err)
	}
	// A conversation token of the same ring and issuer is no grant either.
	conversation, err := ring.Sign(map[string]any{
		"iss": apiaccess.DefaultIssuer, "aud": "robotelos-gateway", "sub": actor, "jti": uuid.NewString(), "account": account,
		"iat": time.Now().Unix(), "exp": time.Now().Add(5 * time.Minute).Unix(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := grants.Verify(t.Context(), conversation); !errors.Is(err, intakegrant.ErrInvalid) {
		t.Errorf("the grant verifier took a conversation token: %v", err)
	}
}

func TestAGrantForAnotherFleetIsRefused(t *testing.T) {
	ring := newRing(t)
	issuer, _ := intakegrant.NewIssuer(ring)
	grant, err := issuer.Sign(intakegrant.Grant{Fleet: uuid.NewString(), Account: uuid.NewString(), Environment: "dev", SecretRef: "secret://models/x", VersionID: uuid.NewString(), Actor: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	v, _ := intakegrant.NewVerifier(func(context.Context) ([]byte, error) { return ring.JWKS(), nil }, uuid.NewString())
	if _, err := v.Verify(t.Context(), grant.Value); !errors.Is(err, intakegrant.ErrInvalid) {
		t.Errorf("err = %v, want ErrInvalid", err)
	}
}
