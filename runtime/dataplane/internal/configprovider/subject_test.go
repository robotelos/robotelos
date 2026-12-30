// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package configprovider

import (
	"context"
	"errors"
	"testing"

	"github.com/robotelos/robotelos/releasestore"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/split"
)

// fixedRouter is the router seam of the provider: it answers with the choice it is given, whatever the conversation.
type fixedRouter struct{ choice split.Choice }

func (r fixedRouter) Route(context.Context, string, string, string, split.Conversation) (split.Choice, error) {
	return r.choice, nil
}

func (r fixedRouter) Follow(context.Context, string, string, string, split.Conversation) (split.Choice, error) {
	return r.choice, nil
}

// A release that allows one subject runs only for that subject: another caller, or none, is refused before the release
// is even read, and a conversation already pinned to it is refused the same way.
func TestAReleaseAllowingOneSubjectRefusesAnyOtherCaller(t *testing.T) {
	choice := split.Choice{Release: releasestore.Release{Digest: "sha256:x", AllowedPrincipal: "par_owner"}}
	p, err := New(fixedRouter{choice: choice}, Sizes{})
	if err != nil {
		t.Fatal(err)
	}
	for _, subject := range []string{"", "par_someone_else"} {
		conv := split.Conversation{ID: "conv-" + subject, Attributes: split.Attributes{Principal: subject}}
		if _, err := p.Admit(context.Background(), "acct", "agent", "dev", conv); !errors.Is(err, ErrPrincipalNotAllowed) {
			t.Fatalf("subject %q: Admit = %v, want ErrPrincipalNotAllowed", subject, err)
		}
	}
}

// A team agent allows no subject in particular: a caller without one is admitted as before.
func TestATeamReleaseAdmitsAnyCaller(t *testing.T) {
	choice := split.Choice{Release: releasestore.Release{Digest: "sha256:x"}}
	p, err := New(fixedRouter{choice: choice}, Sizes{})
	if err != nil {
		t.Fatal(err)
	}
	conv := split.Conversation{ID: "conv-team", Attributes: split.Attributes{}}
	if _, err := p.Admit(context.Background(), "acct", "agent", "dev", conv); errors.Is(err, ErrPrincipalNotAllowed) {
		t.Fatalf("a team release refused a caller without a subject: %v", err)
	}
}
