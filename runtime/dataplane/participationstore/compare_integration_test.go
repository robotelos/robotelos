//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationstore

import (
	"errors"
	"testing"
)

func TestCompareAnswersForTheWholeRequestAndWritesNothing(t *testing.T) {
	w := newWorld(t)
	own, _ := w.claim(testKey, "a")
	w.reserve(own, "one")
	w.endLease(testKey) // nobody has to own the call
	stored, rows := w.receipt("one"), w.rows()

	// What the digest does not cover is not needed.
	r := testRequest("one")
	r.Permission, r.Provider, r.Resource = 0, "", ""
	got, err := w.store.Compare(w.ctx, testKey, r)
	if err != nil || got != stored {
		t.Fatalf("the same request: %+v, %v", got, err)
	}
	if !got.InvitedWith(testKey, r.Other) || got.InvitedWith(testKey, "somebody") {
		t.Error("the stored activation does not tell the other person")
	}
	for name, change := range map[string]func(*Request){
		"principal": func(r *Request) { r.Principal = "principal-secret-two" }, "other": func(r *Request) { r.Other = "other-secret-two" },
		"agent": func(r *Request) { r.Agent = "another" }, "audience": func(r *Request) { r.Audience = "another" },
		"grant alone": func(r *Request) { r.Grant = "grant-secret-two" }, "consent revision": func(r *Request) { r.ConsentRevision++ },
	} {
		other := testRequest("one")
		change(&other)
		a, err := w.store.Compare(w.ctx, testKey, other)
		w.want("another "+name, err, ErrConflict)
		if a != (Activation{}) {
			t.Errorf("another %s: the activation was given out: %+v", name, a)
		}
	}
	_, err = w.store.Compare(w.ctx, testKey, testRequest("two"))
	w.want("an unknown activation", err, ErrNotFound)
	next := testKey
	next.Generation++
	_, err = w.store.Compare(w.ctx, next, r)
	w.want("another generation", err, ErrNotFound)
	if w.rows() != rows {
		t.Fatal("Compare wrote something")
	}

	// A second account has a call with the same call ID and generation. Its key does not reach the activation of the first:
	// the account filter and row-level security together keep accounts apart.
	elsewhere := testKey
	elsewhere.Account = "account-two"
	w.claim(elsewhere, "b")
	rows = w.rows()
	a, err := w.store.Compare(w.ctx, elsewhere, r)
	w.want("under another account", err, ErrNotFound)
	if a != (Activation{}) {
		t.Errorf("under another account: the activation was given out: %+v", a)
	}
	if w.rows() != rows {
		t.Fatal("Compare under another account changed something")
	}
}

func TestTwoReservesOfOneActivationAtOnce(t *testing.T) {
	for name, grant := range map[string]string{"the same grant": "grant-secret", "another grant": "grant-secret-two"} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			own, _ := w.claim(testKey, "a")
			var fresh [2]bool
			reserve := func(i int, r Request) func() error {
				return func() error {
					var err error
					_, fresh[i], err = w.store.Reserve(w.ctx, own, r)
					return err
				}
			}
			second := testRequest("one")
			second.Grant, second.Resource = grant, "rbt-test-again"
			firstErr, secondErr := w.beside(reserve(0, testRequest("one")), reserve(1, second))
			if firstErr != nil || !fresh[0] || fresh[1] {
				t.Fatalf("first: %v, fresh %v", firstErr, fresh)
			}
			if grant == "grant-secret" && secondErr != nil {
				t.Errorf("the repeat: %v", secondErr)
			}
			if grant != "grant-secret" && !errors.Is(secondErr, ErrConflict) {
				t.Errorf("another grant: %v, want ErrConflict", secondErr)
			}
			var count int
			if err := w.admin.QueryRowContext(w.ctx, `SELECT count(*) FROM robotelos_participations`).Scan(&count); err != nil || count != 1 {
				t.Errorf("%d rows, %v, want one", count, err)
			}
		})
	}
}
