// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/transport"
)

// expiryRig serves one connection for a principal whose token ends at exp.
type expiryRig struct {
	c    *client.Client
	done chan struct{}
	res  protocol.InitializeResult
}

func newExpiryRig(t *testing.T, cfg Config, p Principal) *expiryRig {
	t.Helper()
	srv, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	a, b := transport.Pipe()
	r := &expiryRig{done: make(chan struct{})}
	go func() { _ = srv.Serve(context.Background(), b, p); close(r.done) }()
	r.c = client.New(a)
	t.Cleanup(func() { _ = r.c.Close() })
	r.res, err = r.c.Initialize(context.Background(), protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "t"}})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *expiryRig) ended() bool {
	synctest.Wait() // every goroutine of the bubble has run as far as it can
	select {
	case <-r.done:
		return true
	default:
		return false
	}
}

// wantOpenAt advances the virtual clock by d and checks that the connection is still open.
func (r *expiryRig) wantOpenAfter(t *testing.T, d time.Duration) {
	t.Helper()
	time.Sleep(d)
	if r.ended() {
		t.Fatalf("the connection ended within %v", d)
	}
}

// wantEndedAfter advances the virtual clock by d and checks that the connection has ended.
func (r *expiryRig) wantEndedAfter(t *testing.T, d time.Duration) {
	t.Helper()
	time.Sleep(d)
	if !r.ended() {
		t.Fatalf("the connection did not end after a further %v", d)
	}
}

// The tests below run in a synctest bubble: the clock is virtual and moves only when every
// goroutine waits, so each expiry is checked to the millisecond, without real waiting.

func TestConnectionEndsWhenItsTokenExpires(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := testPrincipal
		p.ExpiresAt = time.Now().Add(150 * time.Millisecond)
		r := newExpiryRig(t, Config{AuthGrace: -1}, p)
		if r.res.SessionExpiresAt == "" {
			t.Fatal("initialize must report when the connection ends")
		}
		r.wantOpenAfter(t, 149*time.Millisecond)
		r.wantEndedAfter(t, 2*time.Millisecond)
	})
}

func TestGraceKeepsTheConnectionPastTheExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := testPrincipal
		p.ExpiresAt = time.Now().Add(50 * time.Millisecond)
		r := newExpiryRig(t, Config{AuthGrace: 600 * time.Millisecond}, p)
		r.wantOpenAfter(t, 649*time.Millisecond) // past the expiry, inside the grace
		r.wantEndedAfter(t, 2*time.Millisecond)
	})
}

func TestConnectionWithoutExpiryStaysOpen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newExpiryRig(t, Config{AuthGrace: -1}, testPrincipal)
		if r.res.SessionExpiresAt != "" {
			t.Fatalf("session_expires_at = %q for a token that does not expire", r.res.SessionExpiresAt)
		}
		r.wantOpenAfter(t, time.Hour)
	})
}

func TestRefreshAuthExtendsTheConnection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := testPrincipal
		p.ExpiresAt = time.Now().Add(200 * time.Millisecond)
		next := time.Now().Add(time.Hour)
		var seen string
		cfg := Config{AuthGrace: -1, Reauthenticate: func(_ context.Context, token string) (Principal, error) {
			seen = token
			q := testPrincipal
			q.ExpiresAt = next
			return q, nil
		}}
		r := newExpiryRig(t, cfg, p)
		res, err := r.c.RefreshAuth(context.Background(), "new-token")
		if err != nil {
			t.Fatalf("refresh: %v", err)
		}
		if seen != "new-token" {
			t.Fatalf("the authenticator saw %q", seen)
		}
		if want := next.UTC().Format(time.RFC3339); res.SessionExpiresAt != want {
			t.Fatalf("session_expires_at = %q, want %q", res.SessionExpiresAt, want)
		}
		r.wantOpenAfter(t, time.Hour-time.Second) // far past the first expiry
		r.wantEndedAfter(t, 2*time.Second)        // and gone at the new one
	})
}

func TestRefreshAuthIsRefusedAndTheOldExpiryStands(t *testing.T) {
	for name, reauth := range map[string]func(context.Context, string) (Principal, error){
		"invalid token": func(context.Context, string) (Principal, error) { return Principal{}, errors.New("bad") },
		"other principal": func(context.Context, string) (Principal, error) {
			q := testPrincipal
			q.ID = "par_other"
			q.ExpiresAt = time.Now().Add(time.Hour)
			return q, nil
		},
		"other account": func(context.Context, string) (Principal, error) {
			q := testPrincipal
			q.Account = "acct_other"
			q.ExpiresAt = time.Now().Add(time.Hour)
			return q, nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := testPrincipal
				p.ExpiresAt = time.Now().Add(250 * time.Millisecond)
				r := newExpiryRig(t, Config{AuthGrace: -1, Reauthenticate: reauth}, p)
				_, err := r.c.RefreshAuth(context.Background(), "tok")
				var pe *protocol.Error
				if !errors.As(err, &pe) || pe.Code != protocol.CodeNotAuthenticated {
					t.Fatalf("want not_authenticated, got %v", err)
				}
				r.wantOpenAfter(t, 249*time.Millisecond)
				r.wantEndedAfter(t, 2*time.Millisecond)
			})
		})
	}
}

func TestRefreshAuthWithoutAnAuthenticatorIsRefused(t *testing.T) {
	r := newExpiryRig(t, Config{}, testPrincipal)
	_, err := r.c.RefreshAuth(context.Background(), "tok")
	var pe *protocol.Error
	if !errors.As(err, &pe) || pe.Code != protocol.CodeInvalidCommand {
		t.Fatalf("want invalid_command, got %v", err)
	}
	if _, err := r.c.RefreshAuth(context.Background(), ""); err == nil {
		t.Fatal("an empty token must be refused")
	}
}

func TestRefreshAuthWithAnEmptyTokenIsMalformed(t *testing.T) {
	r := newExpiryRig(t, Config{Reauthenticate: func(context.Context, string) (Principal, error) {
		t.Fatal("the authenticator must not run for an empty token")
		return Principal{}, nil
	}}, testPrincipal)
	_, err := r.c.RefreshAuth(context.Background(), "")
	var pe *protocol.Error
	if !errors.As(err, &pe) || pe.Code != protocol.CodeInvalidCommand {
		t.Fatalf("want invalid_command, got %v", err)
	}
}
