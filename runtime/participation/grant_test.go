// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/participationstore"
	"github.com/robotelos/robotelos/runtime/internal/domain/participationgrant"
	"github.com/robotelos/robotelos/voice/participation"
)

const grantAccount = "7b0f0e1c-9a2d-4f0e-8a1b-0c6d5e4f3a2b"

var grantKey = participationstore.Key{Account: grantAccount, Call: "call-0000000000-one", Generation: 3}

func inviteClaims() participationgrant.Claims {
	return participationgrant.Claims{
		ID: "grant-one", Holder: "person-one", Purpose: participationgrant.Invite, Account: grantAccount, Principal: "person-one",
		Other: "person-two", Call: grantKey.Call, Generation: grantKey.Generation, Activation: "activation-one", Agent: "agent-one",
		Audience: "both people", ConsentRevision: 2,
	}
}

func TestStoreRequestOfAnEntryIsTheOneCallReserveStores(t *testing.T) {
	if got := storeRequest(entry("one"), "media"); got != storedForEntry {
		t.Errorf("got  %+v\nwant %+v", got, storedForEntry)
	}
}

func TestAGrantMapsToOneEntryAndOneStoreRequest(t *testing.T) {
	c := inviteClaims()
	e, err := EntryOf(c, grantKey, time.Minute, "rbt-test-x")
	if err != nil {
		t.Fatal(err)
	}
	want := participation.Entry{
		ID: "activation-one", ResourceID: "rbt-test-x", Grant: "grant-one", ConsentRevision: 2, Permission: time.Minute,
		Scope: participation.Scope{
			Call: grantKey.Call, Agent: "agent-one", Audience: "both people",
			Owner: participation.Subject{Tenant: grantAccount, Principal: "person-one"},
			Other: participation.Subject{Tenant: grantAccount, Principal: "person-two"},
		},
	}
	if e != want {
		t.Errorf("entry %+v\nwant  %+v", e, want)
	}
	key, r, err := StoreRequest(c, grantKey, time.Minute, "media", "rbt-test-x")
	if err != nil {
		t.Fatal(err)
	}
	wantRequest := participationstore.Request{
		ID: "activation-one", Principal: "person-one", Other: "36:" + grantAccount + ":person-two", Agent: "agent-one",
		Audience: "both people", Grant: "grant-one", ConsentRevision: 2, Permission: time.Minute, Provider: "media", Resource: "rbt-test-x",
	}
	if key != grantKey || r != wantRequest {
		t.Errorf("key %+v, request %+v\nwant %+v", key, r, wantRequest)
	}
}

func TestOnlyAnInviteForThisCallIsMapped(t *testing.T) {
	for name, change := range map[string]func(*participationgrant.Claims){
		"a dismiss grant":             func(c *participationgrant.Claims) { c.Purpose = participationgrant.Dismiss },
		"no purpose":                  func(c *participationgrant.Claims) { c.Purpose = "" },
		"the generation before":       func(c *participationgrant.Claims) { c.Generation-- },
		"the generation after":        func(c *participationgrant.Claims) { c.Generation++ },
		"another call":                func(c *participationgrant.Claims) { c.Call = "call-0000000000-two" },
		"another account":             func(c *participationgrant.Claims) { c.Account = "another" },
		"a negative consent revision": func(c *participationgrant.Claims) { c.ConsentRevision = -1 },
	} {
		c := inviteClaims()
		change(&c)
		e, err := EntryOf(c, grantKey, time.Minute, "rbt-test-x")
		if !errors.Is(err, participationgrant.ErrInvalid) || e != (participation.Entry{}) {
			t.Errorf("%s: entry %+v, %v", name, e, err)
		}
		key, r, err := StoreRequest(c, grantKey, time.Minute, "media", "rbt-test-x")
		if !errors.Is(err, participationgrant.ErrInvalid) || key != (participationstore.Key{}) || r != (participationstore.Request{}) {
			t.Errorf("%s: request %+v, %v", name, r, err)
		}
	}
}

// participationgrant cannot import voice/participation, so it has its own copy of the rule of an installation ID.
func TestTheGrantAndTheResourcesTakeTheSameInstallationIDs(t *testing.T) {
	keys := func(context.Context) ([]byte, error) { return nil, nil }
	for _, id := range []string{
		"", "a", "lab1", "0", strings.Repeat("a", 32), strings.Repeat("a", 33), "Lab1", "lab-1", "lab_1", "lab 1", "lab1\n", "läb", "lab1.", ":",
	} {
		_, resources := participation.ResourcePrefix(id)
		_, grants := participationgrant.NewVerifier(participationgrant.Config{Keys: keys, Installation: id, Issuer: "i", MaxStay: time.Hour})
		if (resources == nil) != (grants == nil) {
			t.Errorf("%q: resources %v, grants %v", id, resources, grants)
		}
	}
}
