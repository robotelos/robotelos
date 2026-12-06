// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package reportstoretest is the conformance suite every reportstore.Store passes: the memory
// store, the file store and any later one (object storage, the Control API) run the same tests.
package reportstoretest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/reportstore"
)

// New makes an empty store that stamps what it keeps with the given clock.
type New func(t *testing.T, now func() time.Time) reportstore.Store

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) tick()          { c.mu.Lock(); defer c.mu.Unlock(); c.t = c.t.Add(time.Second) }

var key = reportstore.Key{Suite: "smoke", Profile: "verbatim", Channel: "voice"}

// Run runs the suite against the stores that newStore makes.
func Run(t *testing.T, newStore New) {
	t.Helper()
	setup := func(t *testing.T) (reportstore.Store, *clock, context.Context) {
		t.Helper()
		c := &clock{t: time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)}
		return newStore(t, c.now), c, t.Context()
	}

	t.Run("a report that was put comes back byte for byte", func(t *testing.T) {
		s, _, ctx := setup(t)
		body := []byte(`{"format":"x","specs":[]}` + "\n")
		m, err := s.Put(ctx, key, body)
		if err != nil {
			t.Fatal(err)
		}
		if m.Key != key || m.Size != len(body) || m.SHA256 == "" || m.ID == "" || m.At.IsZero() {
			t.Fatalf("meta: %+v", m)
		}
		got, gm, err := s.Get(ctx, m.ID)
		if err != nil || !bytes.Equal(got, body) || gm != m {
			t.Fatalf("get: %q %+v %v (put %+v)", got, gm, err, m)
		}
	})

	t.Run("a report that is not there is not found, however it is asked for", func(t *testing.T) {
		s, _, ctx := setup(t)
		if _, _, err := s.Get(ctx, "smoke/verbatim/voice/20260101T000000.000000000Z-0123456789abcdef.json"); !errors.Is(err, reportstore.ErrNotFound) {
			t.Errorf("get: %v", err)
		}
		if _, _, err := s.Latest(ctx, key); !errors.Is(err, reportstore.ErrNotFound) {
			t.Errorf("latest of an empty store: %v", err)
		}
		if l, err := s.List(ctx, key); err != nil || len(l) != 0 {
			t.Errorf("list of an empty store: %v %v", l, err)
		}
	})

	t.Run("the list is newest first and the latest is the newest", func(t *testing.T) {
		s, c, ctx := setup(t)
		var ids []string
		for i := range 3 {
			m, err := s.Put(ctx, key, fmt.Appendf(nil, "report %d", i))
			if err != nil {
				t.Fatal(err)
			}
			ids = append(ids, m.ID)
			c.tick()
		}
		l, err := s.List(ctx, key)
		if err != nil || len(l) != 3 || l[0].ID != ids[2] || l[2].ID != ids[0] {
			t.Fatalf("list: %+v %v", l, err)
		}
		m, body, err := s.Latest(ctx, key)
		if err != nil || m.ID != ids[2] || string(body) != "report 2" {
			t.Fatalf("latest: %+v %q %v", m, body, err)
		}
	})

	t.Run("a key holds only its own reports", func(t *testing.T) {
		s, _, ctx := setup(t)
		other := reportstore.Key{Suite: "smoke", Profile: "verbatim", Channel: "text"}
		if _, err := s.Put(ctx, key, []byte("voice")); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Put(ctx, other, []byte("text")); err != nil {
			t.Fatal(err)
		}
		_, body, err := s.Latest(ctx, other)
		if err != nil || string(body) != "text" {
			t.Fatalf("latest of the text key: %q %v", body, err)
		}
		if l, _ := s.List(ctx, key); len(l) != 1 {
			t.Errorf("list: %+v", l)
		}
		if _, _, err := s.Latest(ctx, reportstore.Key{Suite: "full", Profile: "verbatim", Channel: "voice"}); !errors.Is(err, reportstore.ErrNotFound) {
			t.Errorf("another suite: %v", err)
		}
	})

	t.Run("a key that could name a path outside the store is refused", func(t *testing.T) {
		s, _, ctx := setup(t)
		for _, k := range []reportstore.Key{
			{Suite: "..", Profile: "p", Channel: "c"},
			{Suite: "a/b", Profile: "p", Channel: "c"},
			{Suite: "", Profile: "p", Channel: "c"},
			{Suite: "a", Profile: "", Channel: "c"},
			{Suite: "a", Profile: "p", Channel: `c\d`},
			{Suite: "A", Profile: "p", Channel: "c"},
		} {
			if _, err := s.Put(ctx, k, []byte("x")); !errors.Is(err, reportstore.ErrBadKey) {
				t.Errorf("put %+v: %v", k, err)
			}
			if _, err := s.List(ctx, k); !errors.Is(err, reportstore.ErrBadKey) {
				t.Errorf("list %+v: %v", k, err)
			}
		}
		for _, id := range []string{"../x", "/etc/passwd", "smoke/verbatim/voice/../../../x.json", ""} {
			if _, _, err := s.Get(ctx, id); !errors.Is(err, reportstore.ErrNotFound) && !errors.Is(err, reportstore.ErrBadKey) {
				t.Errorf("get %q: %v", id, err)
			}
		}
	})

	t.Run("an empty report is refused", func(t *testing.T) {
		s, _, ctx := setup(t)
		if _, err := s.Put(ctx, key, nil); !errors.Is(err, reportstore.ErrEmpty) {
			t.Errorf("put: %v", err)
		}
	})

	t.Run("the same report put twice at one moment is one report", func(t *testing.T) {
		s, _, ctx := setup(t)
		a, err := s.Put(ctx, key, []byte("same"))
		if err != nil {
			t.Fatal(err)
		}
		b, err := s.Put(ctx, key, []byte("same"))
		if err != nil || a.ID != b.ID {
			t.Fatalf("second put: %+v %v (first %+v)", b, err, a)
		}
		if l, _ := s.List(ctx, key); len(l) != 1 {
			t.Errorf("list: %+v", l)
		}
	})

	t.Run("different reports put at one moment are all kept", func(t *testing.T) {
		s, _, ctx := setup(t)
		const n = 20
		var wg sync.WaitGroup
		errs := make(chan error, n)
		for i := range n {
			wg.Go(func() {
				if _, err := s.Put(ctx, key, fmt.Appendf(nil, "report %d", i)); err != nil {
					errs <- err
				}
			})
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Error(err)
		}
		if l, err := s.List(ctx, key); err != nil || len(l) != n {
			t.Fatalf("list: %d %v", len(l), err)
		}
	})

	t.Run("a put does not keep the caller's slice", func(t *testing.T) {
		s, _, ctx := setup(t)
		body := []byte("original")
		m, err := s.Put(ctx, key, body)
		if err != nil {
			t.Fatal(err)
		}
		copy(body, "CHANGED!")
		got, _, err := s.Get(ctx, m.ID)
		if err != nil || string(got) != "original" {
			t.Fatalf("get: %q %v", got, err)
		}
		got[0] = 'X'
		again, _, _ := s.Get(ctx, m.ID)
		if string(again) != "original" {
			t.Fatalf("what Get returned is the store's own: %q", again)
		}
	})

	t.Run("a cancelled context stops the call", func(t *testing.T) {
		s, _, _ := setup(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := s.Put(ctx, key, []byte("x")); !errors.Is(err, context.Canceled) {
			t.Errorf("put: %v", err)
		}
	})
}

// Corrupt is run by stores that can be damaged from outside (a file, an object): it puts a report,
// lets damage change what is stored, and expects Get to refuse the damaged report.
func Corrupt(t *testing.T, newStore New, damage func(t *testing.T, id string)) {
	t.Helper()
	c := &clock{t: time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)}
	s := newStore(t, c.now)
	m, err := s.Put(t.Context(), key, []byte("a report that will be damaged"))
	if err != nil {
		t.Fatal(err)
	}
	damage(t, m.ID)
	if _, _, err := s.Get(t.Context(), m.ID); !errors.Is(err, reportstore.ErrCorrupt) {
		t.Errorf("get after damage: %v", err)
	}
	if _, _, err := s.Latest(t.Context(), key); !errors.Is(err, reportstore.ErrCorrupt) {
		t.Errorf("latest after damage: %v", err)
	}
}
