//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package split_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/releasestore"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/split"
)

func newReactRig(t *testing.T, on bool) rig {
	t.Helper()
	r := newRig(t)
	reader, err := releasestore.NewReader(r.db.App)
	if err != nil {
		t.Fatal(err)
	}
	var opts []split.RouterOption
	if on {
		opts = append(opts, split.WithReact(process))
	}
	if r.router, err = split.NewRouter(reader, r.db.App, opts...); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r rig) reactItem(gen int64, artifact string) fleet.Item {
	it := r.item("dev", gen, artifact)
	it.SchemaVersion = fleet.SupportedSchemaVersion
	return it
}

func reactCand(artifact string, percent int) *releasestore.Candidate {
	c := cand(artifact, percent, "")
	c.SchemaVersion = fleet.SupportedSchemaVersion
	return c
}

func TestAReactReleaseIsPinnedOnlyWhenTheOptionIsOn(t *testing.T) {
	for _, on := range []bool{false, true} {
		r := newReactRig(t, on)
		if err := r.writer.Activate(ctx, r.reactItem(1, reactDoc(nil)), nil); err != nil {
			t.Fatal(err)
		}
		c, err := r.router.Route(ctx, r.acct, r.agent, "dev", split.Conversation{ID: "c1"})
		if on && (err != nil || c.Variant != split.Stable || r.pins(t) != 1) {
			t.Errorf("option on: %+v, %v, pins %d, want the stable react release pinned", c, err, r.pins(t))
		}
		if !on && (!errors.Is(err, fleet.ErrUnsupportedStrategy) || r.pins(t) != 0) {
			t.Errorf("option off: %v, pins %d, want not wired and nothing pinned", err, r.pins(t))
		}
	}
}

func TestACleanReactCandidateIsPinnedAndAMismatchedOneNeverIs(t *testing.T) {
	r := newReactRig(t, true)
	stable := reactDoc(nil)
	other := reactDoc(func(d map[string]any) { d["model"].(map[string]any)["model"] = "m2" })
	if err := r.writer.Activate(ctx, r.reactItem(1, stable), reactCand(reactDoc(func(d map[string]any) { d["agent"] = map[string]any{"id": uuid.NewString()} }), 100)); err != nil {
		t.Fatal(err)
	}
	if got := r.route(t, "dev", "c-clean"); got.Variant != split.Candidate {
		t.Fatalf("clean candidate: %+v, want it pinned", got)
	}
	if err := r.writer.Activate(ctx, r.reactItem(2, stable), reactCand(other, 100)); err != nil {
		t.Fatal(err)
	}
	if got := r.route(t, "dev", "c-mismatch"); got.Variant != split.Stable {
		t.Fatalf("mismatched candidate: %+v, want the stable release", got)
	}
	// A stable release of another model is refused for good and nothing is pinned for it.
	if err := r.writer.Activate(ctx, r.reactItem(3, other), nil); err != nil {
		t.Fatal(err)
	}
	before := r.pins(t)
	if _, err := r.router.Route(ctx, r.acct, r.agent, "dev", split.Conversation{ID: "c-stable-bad"}); !errors.Is(err, split.ErrReactModel) || r.pins(t) != before {
		t.Fatalf("err = %v, pins %d -> %d, want ErrReactModel and no pin", err, before, r.pins(t))
	}
}
