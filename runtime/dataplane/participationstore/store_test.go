// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationstore

import (
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"
	"unsafe"

	_ "github.com/jackc/pgx/v5/stdlib" // the "pgx" database/sql driver
)

var testTiming = Timing{Lease: 10 * time.Minute, Margin: time.Minute, Command: 5 * time.Minute, Settle: 5 * time.Second, LockTimeout: 30 * time.Second}

var testKey = Key{Account: "account-one", Call: "call-0000000000-one", Generation: 1}

func testRequest(id string) Request {
	return Request{
		ID: id, Principal: "principal-secret", Other: "other-secret", Agent: "agent", Audience: "audience", Grant: "grant-secret",
		ConsentRevision: 3,
		Permission:      2 * time.Minute, Provider: "asterisk", Resource: "rbt-test-" + id,
	}
}

func TestNewRefusesTimesThatTheTablesOrTheOwnerCannotKeep(t *testing.T) {
	db, err := sql.Open("pgx", "postgres://nobody@127.0.0.1:1/none")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := New(db, testTiming); err != nil {
		t.Fatalf("good times were refused: %v", err)
	}
	if _, err := New(nil, testTiming); !errors.Is(err, ErrInvalid) {
		t.Fatalf("no database: %v", err)
	}
	for name, change := range map[string]func(*Timing){
		"no lease":                        func(x *Timing) { x.Lease = 0 },
		"no margin":                       func(x *Timing) { x.Margin = 0 },
		"negative margin":                 func(x *Timing) { x.Margin = -1 },
		"no command":                      func(x *Timing) { x.Command = 0 },
		"no settle time":                  func(x *Timing) { x.Settle = 0 },
		"no lock timeout":                 func(x *Timing) { x.LockTimeout = 0 },
		"margin as long as the lease":     func(x *Timing) { x.Margin = x.Lease },
		"lease of more than one hour":     func(x *Timing) { x.Lease = time.Hour + 1 },
		"command and settle over an hour": func(x *Timing) { x.Command, x.Settle = 40*time.Minute, 21*time.Minute },
		// Half the lease bounds an idle transaction, and zero milliseconds would turn that bound off.
		"half the lease under 1 ms": func(x *Timing) { x.Lease, x.Margin = 2*time.Millisecond-1, time.Microsecond },
	} {
		timing := testTiming
		change(&timing)
		if _, err := New(db, timing); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v, want ErrInvalid", name, err)
		}
	}
	edge := testTiming
	edge.Lease, edge.Command, edge.Settle = time.Hour, 40*time.Minute, 20*time.Minute
	if _, err := New(db, edge); err != nil {
		t.Errorf("exactly one hour was refused: %v", err)
	}
	shortest := testTiming
	shortest.Lease, shortest.Margin = 2*time.Millisecond, time.Microsecond
	if _, err := New(db, shortest); err != nil {
		t.Errorf("a lease of 2 ms, whose half is 1 ms, was refused: %v", err)
	}
}

// The store has no database here: a value that is refused never reaches it.
func TestAValueThatTheTablesWouldRefuseIsInvalid(t *testing.T) {
	s := &Store{timing: testTiming, now: time.Now}
	own := Ownership{Key: testKey, Owner: "me", Epoch: 1}
	ctx := t.Context()
	for name, change := range map[string]func(*Key){
		"no account":            func(k *Key) { k.Account = "" },
		"long account":          func(k *Key) { k.Account = strings.Repeat("a", 256) },
		"phone number":          func(k *Key) { k.Call = "4915112345678901" },
		"short call ID":         func(k *Key) { k.Call = "call" },
		"SIP Call-ID":           func(k *Key) { k.Call = "a84b4c76e66710@pc33.example" },
		"call ID with new line": func(k *Key) { k.Call += "\n" },
		"generation zero":       func(k *Key) { k.Generation = 0 },
	} {
		bad := own
		change(&bad.Key)
		_, _, claimErr := s.Claim(ctx, bad.Key, "me")
		_, _, renewErr := s.Renew(ctx, bad)
		_, _, reserveErr := s.Reserve(ctx, bad, testRequest("a"))
		_, receiptErr := s.Receipt(ctx, bad.Key, "a")
		_, dismissErr := s.Dismiss(ctx, bad.Key, "a")
		_, permissionErr := s.RenewPermission(ctx, bad, "a", 2*time.Minute)
		_, beginErr := s.Begin(ctx, bad, "a", Create)
		_, lookErr := s.StartLook(ctx, bad, "a")
		for op, err := range map[string]error{
			"claim": claimErr, "renew": renewErr, "reserve": reserveErr, "receipt": receiptErr, "dismiss": dismissErr,
			"release": s.Release(ctx, bad), "close": s.Close(ctx, bad, "a"), "end unused": s.EndUnused(ctx, bad, "a"),
			"begin": beginErr, "finish": s.Finish(ctx, bad, "a", Create, Present), "activate": s.Activate(ctx, bad, "a"),
			"renew the permission": permissionErr, "look": lookErr, "end": s.End(ctx, bad, Look{id: "a"}),
		} {
			if !errors.Is(err, ErrInvalid) {
				t.Errorf("%s, %s: %v, want ErrInvalid", name, op, err)
			}
		}
	}
	for _, owner := range []string{"", strings.Repeat("o", 129), "a\x00b", "a\xff"} {
		if _, _, err := s.Claim(ctx, testKey, owner); !errors.Is(err, ErrInvalid) {
			t.Errorf("owner %q: %v, want ErrInvalid", owner, err)
		}
	}
	for _, permission := range []time.Duration{-1, 0, testTiming.Margin, time.Hour + 1} {
		if _, err := s.RenewPermission(ctx, own, "a", permission); !errors.Is(err, ErrInvalid) {
			t.Errorf("renew with a permission of %v: %v, want ErrInvalid", permission, err)
		}
	}
	for name, change := range map[string]func(*Request){
		"no ID":              func(r *Request) { r.ID = "" },
		"no principal":       func(r *Request) { r.Principal = "" },
		"no other person":    func(r *Request) { r.Other = "" },
		"no agent":           func(r *Request) { r.Agent = "" },
		"no audience":        func(r *Request) { r.Audience = "" },
		"no grant":           func(r *Request) { r.Grant = "" },
		"no provider":        func(r *Request) { r.Provider = "" },
		"long provider":      func(r *Request) { r.Provider = strings.Repeat("p", 65) },
		"foreign resource":   func(r *Request) { r.Resource = "person-1" },
		"only the prefix":    func(r *Request) { r.Resource = "rbt-" },
		"no permission":      func(r *Request) { r.Permission = 0 },
		"endless permission": func(r *Request) { r.Permission = time.Hour + 1 },
		// The owner stops a margin earlier, so nothing would be left.
		"permission of one margin": func(r *Request) { r.Permission = testTiming.Margin },
	} {
		r := testRequest("a")
		change(&r)
		if _, _, err := s.Reserve(ctx, own, r); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v, want ErrInvalid", name, err)
		}
	}
}

func TestTheDigestCoversWhatWasPermittedAndWhereEachFieldEnds(t *testing.T) {
	base := testRequest("a")
	want := base.digest(testKey)
	if len(want) != 64 {
		t.Fatalf("digest %q is no sha256 in hexadecimal", want)
	}
	for name, change := range map[string]func(*Request, *Key){
		"account":    func(_ *Request, k *Key) { k.Account += "x" },
		"call":       func(_ *Request, k *Key) { k.Call += "x" },
		"generation": func(_ *Request, k *Key) { k.Generation++ },
		"principal":  func(r *Request, _ *Key) { r.Principal += "x" },
		"other":      func(r *Request, _ *Key) { r.Other += "x" },
		"agent":      func(r *Request, _ *Key) { r.Agent += "x" },
		"audience":   func(r *Request, _ *Key) { r.Audience += "x" },
		"grant":      func(r *Request, _ *Key) { r.Grant += "x" },
		"consent":    func(r *Request, _ *Key) { r.ConsentRevision++ },
	} {
		r, k := base, testKey
		change(&r, &k)
		if r.digest(k) == want {
			t.Errorf("another %s has the same digest", name)
		}
	}
	for name, change := range map[string]func(*Request){
		"ID":         func(r *Request) { r.ID = "b" },
		"permission": func(r *Request) { r.Permission++ },
		"provider":   func(r *Request) { r.Provider = "other" },
		"resource":   func(r *Request) { r.Resource = "rbt-other" },
	} {
		r := base
		change(&r)
		if r.digest(testKey) != want {
			t.Errorf("another %s changes the digest", name)
		}
	}
	// The same characters in the same order; only the end of a field moves.
	for _, pair := range [][2]Request{
		{{Principal: "ab", Other: "c"}, {Principal: "a", Other: "bc"}},
		{{Other: "ab", Agent: "c"}, {Other: "a", Agent: "bc"}},
		{{Agent: "ab", Audience: "c"}, {Agent: "a", Audience: "bc"}},
		{{Audience: "ab", Grant: "c"}, {Audience: "a", Grant: "bc"}},
		{{Grant: "a1", ConsentRevision: 2}, {Grant: "a", ConsentRevision: 12}},
	} {
		if pair[0].digest(testKey) == pair[1].digest(testKey) {
			t.Errorf("%+v and %+v have the same digest", pair[0], pair[1])
		}
	}
}

// shiftSteady moves only the steady clock of a reading of time.Now. The time package has no function for it, so this writes the field
// and checks the result.
func shiftSteady(t *testing.T, at time.Time, by time.Duration) time.Time {
	t.Helper()
	moved := at
	(*struct {
		wall  uint64
		ext   int64
		place *time.Location
	})(unsafe.Pointer(&moved)).ext += int64(by)
	if moved.Sub(at) != by || !moved.Round(0).Equal(at.Round(0)) {
		t.Fatalf("the layout of time.Time has changed: steady %v, wall %v", moved.Sub(at), moved.Round(0).Sub(at.Round(0)))
	}
	return moved
}

func TestAnOwnershipExpiresWithTheFirstOfBothClocks(t *testing.T) {
	now := time.Now()
	own := Ownership{ValidUntil: now.Add(time.Minute)}
	for name, c := range map[string]struct {
		now     time.Time
		expired bool
	}{
		"before both":           {now, false},
		"just before both":      {now.Add(time.Minute - 1), false},
		"at the end of both":    {now.Add(time.Minute), true},
		"only the steady clock": {shiftSteady(t, now, time.Minute), true},
		// The machine was suspended: one minute passed, and the steady clock did not count it.
		"only the wall clock": {shiftSteady(t, now.Add(time.Minute), -time.Minute), true},
	} {
		if got := own.Expired(c.now); got != c.expired {
			t.Errorf("%s: expired = %v, want %v", name, got, c.expired)
		}
		if got := own.AudioAllowed(c.now); got == c.expired {
			t.Errorf("%s: audio allowed = %v", name, got)
		}
	}
	own.CleanupOnly = true
	if own.AudioAllowed(now) {
		t.Error("an ownership for cleanup allows audio")
	}
	if (Ownership{}).AudioAllowed(now) {
		t.Error("an empty ownership allows audio")
	}
}

func TestACommandExpiresWithTheFirstOfBothClocksAndOfBothTimes(t *testing.T) {
	now := time.Now()
	soon, late := now.Add(time.Minute), now.Add(time.Hour)
	steady, wall := shiftSteady(t, now, time.Minute), shiftSteady(t, now.Add(time.Minute), -time.Minute)
	for name, c := range map[string]struct {
		sendBefore, lease, now time.Time
		expired                bool
	}{
		"just before both":                   {soon, late, now.Add(time.Minute - 1), false},
		"the command, only the steady clock": {soon, late, steady, true},
		"the command, only the wall clock":   {soon, late, wall, true},
		"the lease, only the steady clock":   {late, soon, steady, true},
		"the lease, only the wall clock":     {late, soon, wall, true},
		"an empty command":                   {time.Time{}, time.Time{}, now, true},
	} {
		if got := (Command{SendBefore: c.sendBefore, lease: c.lease}).Expired(c.now); got != c.expired {
			t.Errorf("%s: expired = %v, want %v", name, got, c.expired)
		}
	}
}
