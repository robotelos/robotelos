//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The spec file of the command line carries the snake_case names of the proto.
func TestAPersonaWithTraitsAndSpeechFromTheCommandLine(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, owner := tn.Account.ID, tn.Owner.UserID
	file := filepath.Join(t.TempDir(), "persona.json")
	body := `{"name":"caller","language":"German","traits":["curt"],"speech":{"style":"hesitant","fillers":["um"],"self_corrections":["no, wait"],"pause_ms":250,"rate":0.5}}`
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := h.run(owner, "persona create "+acct+" --spec-file "+file)
	if err != nil {
		t.Fatalf("persona create: %v\n%s", err, out)
	}
	id := strings.TrimPrefix(strings.Fields(out)[0], "persona/")
	out, err = h.run(owner, "persona show "+acct+" "+id)
	if err != nil {
		t.Fatalf("persona show: %v\n%s", err, out)
	}
	for _, want := range []string{"traits: curt", "style: hesitant", "self_corrections: no, wait", "pause_ms: 250", "rate: 0.5"} {
		if !strings.Contains(out, want) {
			t.Errorf("show lacks %q:\n%s", want, out)
		}
	}
	if out, err = h.run(owner, "persona update "+acct+" "+id+" --spec-file "+file); err != nil || !strings.Contains(out, "version:1") {
		t.Fatalf("applying the same file again = %v\n%s", err, out)
	}
}

// A persona name is unique in its account, team and personal alike (#675): persona create shows the service's
// conflict text when a personal persona takes the name of a team persona.
func TestPersonaCreateShowsTheNameConflict(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, owner := tn.Account.ID, tn.Owner.UserID
	dir := t.TempDir()
	team, personal := filepath.Join(dir, "team.json"), filepath.Join(dir, "personal.json")
	if err := os.WriteFile(team, []byte(`{"name":"caller"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(personal, []byte(`{"name":"caller","scope":"personal"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := h.run(owner, "persona create "+acct+" --spec-file "+team); err != nil {
		t.Fatalf("persona create: %v\n%s", err, out)
	}
	out, err := h.run(owner, "persona create "+acct+" --spec-file "+personal)
	if err == nil || !strings.Contains(err.Error()+out, "a persona with that name or identity already exists") {
		t.Fatalf("a taken name = %v\n%s; want the conflict text", err, out)
	}
}
