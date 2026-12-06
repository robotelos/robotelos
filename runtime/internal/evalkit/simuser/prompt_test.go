// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package simuser_test

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/simuser"
)

func systemOf(t *testing.T, rules string) string {
	t.Helper()
	f := &fake{answers: []answer{done()}}
	u, err := simuser.New(simuser.Config{Model: f, Rules: rules, Block: evals.UserBlock{
		Mode: evals.UserModel, Goal: "Book a table.", Facts: []evals.UserFact{{ID: "party", About: "how many", Value: "4"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := next(t, u, evals.View{}); err != nil {
		t.Fatal(err)
	}
	return f.systems[0]
}

func TestOwnRulesReplaceTheBuiltInOnesAndNotTheContract(t *testing.T) {
	builtin, own := systemOf(t, ""), systemOf(t, "Mumble a lot.\n\n\n")
	if !strings.HasPrefix(builtin, simuser.BuiltinRules+"\nAnswer with the step only") {
		t.Errorf("built-in:\n%s", builtin)
	}
	if !strings.HasPrefix(own, "Mumble a lot.\n\nAnswer with the step only") || strings.Contains(own, "Be short, as a person is.") {
		t.Errorf("own:\n%s", own)
	}
	for _, want := range []string{`action "say"`, `action "tap"`, `action "done"`, "facts_used", "Leave the strings you do not need empty", "Your goal: Book a table.", `value "4"`} {
		if !strings.Contains(own, want) {
			t.Errorf("own rules lost %q:\n%s", want, own)
		}
	}
	if strings.Contains(simuser.BuiltinRules, "facts_used") || strings.Contains(simuser.BuiltinRules, "Answer with the step only") {
		t.Errorf("the contract is not part of the rules:\n%s", simuser.BuiltinRules)
	}
}

func TestTheRulesDigestIsOfTheNormalizedText(t *testing.T) {
	sum := sha256.Sum256([]byte("a\nb\n"))
	want := hex.EncodeToString(sum[:])
	for _, text := range []string{"a\nb\n", "a\r\nb\r\n", "\ufeffa\r\nb\n"} {
		if got := simuser.RulesDigest(text); got != want {
			t.Errorf("%q: %s", text, got)
		}
		if got := simuser.NormalizeRules(text); got != "a\nb\n" {
			t.Errorf("%q normalized to %q", text, got)
		}
	}
	if simuser.RulesDigest("a\nb") == want {
		t.Error("another text has the same digest")
	}
}
