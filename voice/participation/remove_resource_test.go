// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestOnlyAValidInstallationHasAPrefix(t *testing.T) {
	if prefix, err := ResourcePrefix("lab2"); err != nil || prefix != "rbt-lab2-" {
		t.Fatalf("prefix %q, %v", prefix, err)
	}
	if a := newRecorded(t).reserve(); !strings.HasPrefix(a.ResourceID(), "rbt-lab-") {
		t.Fatalf("the session names its resource %q", a.ResourceID())
	}
	for _, bad := range []string{"", "Lab", "lab-2", "lab ", "lab\n", strings.Repeat("a", 33)} {
		if prefix, err := ResourcePrefix(bad); !errors.Is(err, ErrDenied) || prefix != "" {
			t.Errorf("installation %q: prefix %q, %v", bad, prefix, err)
		}
	}
}

// A create is on its way and its session is gone. Another one takes the assistant out with the record alone.
func TestRemoveResourceNeedsNoSession(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRecorded(t)
		entry := Entry{ID: "left", ResourceID: "rbt-lab-left", Scope: r.req.Scope, Grant: "grant", Permission: time.Minute}
		if _, err := r.record.Reserve(t.Context(), entry); err != nil {
			t.Fatal(err)
		}
		if _, err := r.record.Begin(t.Context(), "left", Create); err != nil {
			t.Fatal(err)
		}
		r.provider.set("rbt-lab-left", true)
		refusals := 0
		r.provider.onRemove = func(context.Context) error {
			refusals++
			if refusals < 3 {
				return errors.New("no answer")
			}
			return nil
		}
		started := time.Now()
		if err := RemoveResource(t.Context(), r.record, "left", "rbt-lab-left", r.provider); err != nil {
			t.Fatal(err)
		}
		if r.provider.has("rbt-lab-left") || refusals != 3 || time.Since(started) < settled {
			t.Fatalf("present=%t after %d removals and %v", r.provider.has("rbt-lab-left"), refusals, time.Since(started))
		}
		if i := slices.Index(r.all(), "> remove"); i < 0 || slices.Contains(r.all()[:i], "close") {
			t.Fatalf("the removal waited for the record: %q", r.all())
		}
		if stored, err := r.record.Reserve(t.Context(), entry); err != nil || stored.State != Ended {
			t.Fatalf("%+v, %v", stored, err)
		}
		if err := RemoveResource(t.Context(), r.record, "left", "rbt-lab-left", r.provider); err != nil {
			t.Fatalf("again: %v", err)
		}
		if err := RemoveResource(t.Context(), r.record, "unknown", "rbt-lab-unknown", r.provider); !errors.Is(err, ErrCleanupUnconfirmed) {
			t.Fatalf("unknown to the record: %v", err)
		}
	})
}
