//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package releasestore_test

import (
	"testing"

	"github.com/google/uuid"
)

// The subject a release allows is stored with it and handed to admission: a personal agent's release answers for its
// owner only.
func TestTheAllowedSubjectOfAReleaseIsStoredAndAdmitted(t *testing.T) {
	r := newRig(t)
	acct, agent := uuid.NewString(), uuid.NewString()
	it := item(acct, agent, "dev", 1, `{"agent":"mine","v":1}`)
	it.AllowedPrincipal = "par_owner"
	if err := r.writer.Load(ctx, it); err != nil {
		t.Fatalf("Load: %v", err)
	}
	if err := r.writer.Probe(ctx, it.Key()); err != nil {
		t.Fatalf("Probe: %v", err)
	}
	got, err := r.reader.Admit(ctx, acct, agent, "dev")
	if err != nil {
		t.Fatalf("Admit: %v", err)
	}
	if got.AllowedPrincipal != "par_owner" {
		t.Fatalf("admitted release allows %q, want the owner's subject", got.AllowedPrincipal)
	}
}
