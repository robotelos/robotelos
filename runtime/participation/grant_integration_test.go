//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"crypto/rand"
	"errors"
	"maps"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/robotelos/robotelos/runtime/dataplane/participationstore"
	"github.com/robotelos/robotelos/runtime/internal/domain/participationgrant"
	"github.com/robotelos/robotelos/runtime/internal/domain/participationgrant/participationgranttest"
	"github.com/robotelos/robotelos/voice/participation"
)

// A grant is verified, mapped and reserved in PostgreSQL, and then compared and held against what is stored.
func TestAVerifiedGrantIsReservedComparedAndHeld(t *testing.T) {
	t.Parallel()
	b := newBase(t)
	store := b.open(b.url)
	key := participationstore.Key{Account: uuid.NewString(), Call: "call-" + rand.Text(), Generation: 2}
	p := started(t, store, key, newProvider())
	issuer := participationgranttest.New(t)
	verifier, err := participationgrant.NewVerifier(participationgrant.Config{
		Keys:         func(context.Context) ([]byte, error) { return issuer.JWKS(), nil },
		Installation: "test", Issuer: "robotelos-web", MaxStay: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	invite := participationgranttest.InviteClaims("test", "robotelos-web", time.Now())
	invite["account"], invite["call"], invite["generation"] = key.Account, key.Call, key.Generation
	with := func(claims map[string]any, name string, value any) map[string]any {
		c := maps.Clone(claims)
		c[name] = value
		return c
	}
	verify := func(claims map[string]any) participationgrant.Claims {
		t.Helper()
		c, err := verifier.Verify(t.Context(), issuer.Sign(claims))
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	resource := p.resource("one")
	reserve := func(claims map[string]any) (participation.Stored, error) {
		e, err := EntryOf(verify(claims), key, time.Minute, resource)
		if err != nil {
			return participation.Stored{}, err
		}
		return p.Reserve(t.Context(), e)
	}
	count := func() int {
		t.Helper()
		var n int
		if err := b.admin.QueryRowContext(t.Context(), `SELECT count(*) FROM robotelos_participations`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	for name, claims := range map[string]map[string]any{
		"the generation before": with(invite, "generation", key.Generation-1),
		"the generation after":  with(invite, "generation", key.Generation+1),
		"another call":          with(invite, "call", "call-"+rand.Text()),
		"another account":       with(invite, "account", uuid.NewString()),
	} {
		if _, err := reserve(claims); !errors.Is(err, participationgrant.ErrInvalid) {
			t.Errorf("%s: %v, want ErrInvalid", name, err)
		}
	}
	if n := count(); n != 0 {
		t.Fatalf("a refused grant reserved something: %d rows", n)
	}

	first, err := reserve(invite)
	if err != nil || !first.Fresh {
		t.Fatalf("reserve: %+v, %v", first, err)
	}
	again, err := reserve(invite)
	if err != nil || again.Fresh || again.ResourceID != first.ResourceID {
		t.Fatalf("the same grant again: %+v, %v", again, err)
	}
	for name, claims := range map[string]map[string]any{
		"only another grant ID": with(invite, "jti", uuid.NewString()),
		"another agent":         with(invite, "agent", "agent-two"),
		"another other person":  with(invite, "other", "person-three"),
	} {
		if _, err := reserve(claims); !errors.Is(err, participationstore.ErrConflict) || !errors.Is(err, participation.ErrConflict) {
			t.Errorf("%s: %v, want ErrConflict", name, err)
		}
	}
	if n := count(); n != 1 {
		t.Fatalf("%d rows, want one", n)
	}

	compare := func(claims map[string]any) (participationstore.Activation, error) {
		t.Helper()
		k, r, err := StoreRequest(verify(claims), key, time.Minute, "media", resource)
		if err != nil {
			t.Fatal(err)
		}
		return store.Compare(t.Context(), k, r)
	}
	stored, err := compare(invite)
	if err != nil || stored.ID != invite["activation"] || stored.Resource != first.ResourceID {
		t.Fatalf("compare: %+v, %v", stored, err)
	}
	if _, err := compare(with(invite, "jti", uuid.NewString())); !errors.Is(err, participationstore.ErrConflict) {
		t.Errorf("compare with another grant ID: %v", err)
	}
	if _, err := compare(with(invite, "activation", uuid.NewString())); !errors.Is(err, participationstore.ErrNotFound) {
		t.Errorf("compare an unknown activation: %v", err)
	}

	for _, holder := range []string{"person-one", "person-two"} {
		claims := participationgranttest.DismissClaims(invite, holder)
		if err := Holds(verify(claims), stored, key); err != nil {
			t.Errorf("a dismiss grant of %s: %v", holder, err)
		}
	}
	if err := Holds(verify(invite), stored, key); err != nil {
		t.Errorf("the invite itself: %v", err)
	}
	dismiss := participationgranttest.DismissClaims(invite, "person-one")
	heldByOther := participationgranttest.DismissClaims(invite, "person-two")
	// The verifier refuses some of these as they are, so the claims are changed after it.
	for name, change := range map[string]func(*participationgrant.Claims){
		"account":          func(c *participationgrant.Claims) { c.Account = uuid.NewString() },
		"call":             func(c *participationgrant.Claims) { c.Call = "call-" + rand.Text() },
		"generation":       func(c *participationgrant.Claims) { c.Generation++ },
		"activation":       func(c *participationgrant.Claims) { c.Activation = uuid.NewString() },
		"inviting person":  func(c *participationgrant.Claims) { c.Principal = "person-three" },
		"holder":           func(c *participationgrant.Claims) { c.Holder = "person-three" },
		"the other person": func(c *participationgrant.Claims) { c.Other = "person-three" },
	} {
		c := verify(dismiss)
		change(&c)
		if err := Holds(c, stored, key); !errors.Is(err, participationgrant.ErrInvalid) {
			t.Errorf("another %s: %v, want ErrInvalid", name, err)
		}
	}
	// A dismiss grant for somebody who was not in the invite, signed as such.
	forged := with(with(heldByOther, "other", "person-three"), "sub", "person-three")
	if err := Holds(verify(forged), stored, key); !errors.Is(err, participationgrant.ErrInvalid) {
		t.Errorf("another other person who holds the grant: %v", err)
	}
	elsewhere := key
	elsewhere.Generation++
	if err := Holds(verify(dismiss), stored, elsewhere); !errors.Is(err, participationgrant.ErrInvalid) {
		t.Errorf("an activation that was read under another key: %v", err)
	}
}
