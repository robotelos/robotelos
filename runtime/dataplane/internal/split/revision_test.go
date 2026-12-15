// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package split_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/split"
)

// A revision the pointer carries but that does not hold is logged and the release still serves, without a revision.
// The log names no document content.
func TestARevisionThatDoesNotHoldIsLoggedAndTheReleaseServes(t *testing.T) {
	const content = "https://planted.example/mcp"
	a := active(-1, "")
	a.RevisionError = errors.New("the revision document does not hold")
	var logged bytes.Buffer
	r := router(t, &fixedPointer{active: a}, &memPins{}, slog.New(slog.NewTextHandler(&logged, nil)))
	got, err := r.Route(context.Background(), acct, agent, "dev", conv("c1"))
	if err != nil || got.Variant != split.Stable || got.Release.EffectiveRevision != "" {
		t.Fatalf("got %+v, %v, want the stable release without a revision", got, err)
	}
	if !strings.Contains(logged.String(), "without an effective revision") {
		t.Errorf("nothing was logged: %q", logged.String())
	}
	if strings.Contains(logged.String(), content) {
		t.Errorf("the log names document content: %q", logged.String())
	}
}

// A pinned conversation keeps the revision it was pinned with, whatever the pointer carries now.
func TestAPinnedConversationKeepsItsRevision(t *testing.T) {
	a := active(-1, "")
	a.Stable.EffectiveRevision = "sha256:first"
	p := &fixedPointer{active: a}
	r := router(t, p, &memPins{}, nil)
	if got, err := r.Route(context.Background(), acct, agent, "dev", conv("c1")); err != nil || got.Release.EffectiveRevision != "sha256:first" {
		t.Fatalf("first route %+v, %v", got, err)
	}
	p.active.Stable.EffectiveRevision = "sha256:second"
	if got, err := r.Route(context.Background(), acct, agent, "dev", conv("c1")); err != nil || got.Release.EffectiveRevision != "sha256:first" {
		t.Fatalf("pinned route %+v, %v, want the first revision", got, err)
	}
}
