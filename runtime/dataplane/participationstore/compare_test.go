// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationstore

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// The store has no database here: a value that is refused never reaches it.
func TestCompareRefusesWhatTheDigestCannotCover(t *testing.T) {
	s := &Store{timing: testTiming, now: time.Now}
	for name, change := range map[string]func(*Request){
		"no ID": func(r *Request) { r.ID = "" }, "long ID": func(r *Request) { r.ID = strings.Repeat("a", 129) },
		"no principal": func(r *Request) { r.Principal = "" }, "no other person": func(r *Request) { r.Other = "" },
		"long other person": func(r *Request) { r.Other = strings.Repeat("a", 601) }, "no agent": func(r *Request) { r.Agent = "" },
		"no audience": func(r *Request) { r.Audience = "" }, "no grant": func(r *Request) { r.Grant = "" },
		"grant with a zero byte": func(r *Request) { r.Grant = "a\x00" },
	} {
		r := testRequest("a")
		change(&r)
		if _, err := s.Compare(t.Context(), testKey, r); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v, want ErrInvalid", name, err)
		}
	}
	bad := testKey
	bad.Generation = 0
	if _, err := s.Compare(t.Context(), bad, testRequest("a")); !errors.Is(err, ErrInvalid) {
		t.Errorf("a bad key: %v, want ErrInvalid", err)
	}
}

func TestInvitedWithKnowsTheOtherPersonOfTheStoredRequest(t *testing.T) {
	r := testRequest("one")
	a := Activation{
		ID: r.ID, Principal: r.Principal, Agent: r.Agent, Audience: r.Audience, Grant: r.Grant, ConsentRevision: r.ConsentRevision,
		digest: r.digest(testKey),
	}
	if !a.InvitedWith(testKey, r.Other) {
		t.Fatal("the other person of the request is not known")
	}
	if a.InvitedWith(testKey, "somebody-else") {
		t.Error("another person is taken for the other one")
	}
	next := testKey
	next.Generation++
	if a.InvitedWith(next, r.Other) {
		t.Error("another generation is taken")
	}
	if (Activation{}).InvitedWith(testKey, r.Other) {
		t.Error("an activation that was never read knows a person")
	}
}
