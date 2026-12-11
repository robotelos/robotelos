// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package pgfixtures

import (
	"errors"
	"strings"
	"testing"
)

func TestPoolConfigScopesEveryConnectionToTheAccount(t *testing.T) {
	cfg, err := PoolConfig("postgres://mock:secret@db.example:5432/control", testAccount)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.ConnConfig.RuntimeParams["robotelos.account_id"]; got != testAccount {
		t.Fatalf("robotelos.account_id = %q, want %q", got, testAccount)
	}
}

func TestPoolConfigRefusesABadAccountOrURLWithoutNamingThePassword(t *testing.T) {
	if _, err := PoolConfig("postgres://mock:secret@db.example/control", "not-a-uuid"); err == nil || !strings.Contains(err.Error(), "UUID") {
		t.Fatalf("err = %v, want a refused account", err)
	}
	_, err := PoolConfig("postgres://mock:secret@db.example:notaport/control", testAccount)
	if err == nil {
		t.Fatal("a bad URL was accepted")
	}
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("the error names the password: %v", err)
	}
}

func TestCheckRoleAcceptsAMemberAndRefusesASuperuserABypassAndANonMember(t *testing.T) {
	for name, c := range map[string]struct {
		attrs  fakeRow
		member fakeRow
		want   string
	}{
		"a member":           {fakeRow{vals: []any{false, false}}, fakeRow{vals: []any{true, true}}, ""},
		"a superuser":        {fakeRow{vals: []any{true, false}}, fakeRow{vals: []any{true, true}}, "superuser"},
		"a bypass":           {fakeRow{vals: []any{false, true}}, fakeRow{vals: []any{true, true}}, "bypasses row-level security"},
		"not a member":       {fakeRow{vals: []any{false, false}}, fakeRow{vals: []any{true, false}}, "not a member of robotelos_mcpmock"},
		"unreadable role":    {fakeRow{err: errors.New("user=mock password=secret")}, fakeRow{}, "cannot read the role"},
		"unreadable members": {fakeRow{vals: []any{false, false}}, fakeRow{err: errors.New("user=mock password=secret")}, "cannot read the membership"},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeDB{}
			f.onRow("rolsuper", always(c.attrs))
			f.onRow("pg_has_role", always(c.member))
			err := CheckRole(t.Context(), f)
			if c.want == "" {
				if err != nil {
					t.Fatalf("a member was refused: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
			if strings.Contains(err.Error(), "secret") {
				t.Fatalf("the error carries the driver error: %v", err)
			}
		})
	}
}
