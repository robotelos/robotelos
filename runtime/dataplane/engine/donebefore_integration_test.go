//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"database/sql"
	"encoding/json"
	"testing"
)

// What of an earlier run counts as done before, for the person who asks now (mine, which they are told) and for the key of the provider
// (any, which nobody is told).
func TestWhatWasDoneBeforeIsToldToItsPersonOnly(t *testing.T) {
	const input = `{"day":"mon","ref":"q1"}`
	for name, tc := range map[string]struct {
		account, conversation, person string // of the earlier run
		state, result, now            string
		cancelled                     bool
		want                          before
	}{
		"the same":                       {now: input, want: before{mine: true, any: true}},
		"fields in another order":        {now: `{"ref":"q1","day":"mon"}`, want: before{mine: true, any: true}},
		"a hidden id differs":            {now: `{"day":"mon","ref":"q2"}`, want: before{mine: true, any: true}},
		"no input":                       {now: `null`},
		"another value":                  {now: `{"day":"tue","ref":"q1"}`},
		"another person in the chat":     {person: "bob", now: input, want: before{any: true}},
		"another conversation":           {conversation: "conv_2", now: input},
		"another account":                {account: "acct_2", now: input},
		"an outcome that is not known":   {state: "UNKNOWN", now: input},
		"a refusal":                      {state: "FAILED", now: input},
		"cancelled by a later step":      {cancelled: true, now: input},
		"a promise that it did not keep": {result: `{"status":"requested","reservation_id":"R1"}`, now: input},
	} {
		t.Run(name, func(t *testing.T) {
			w := newSupersedeWorld(t, true)
			or := func(v, otherwise string) string {
				if v == "" {
					return otherwise
				}
				return v
			}
			first := w.runOf(or(tc.account, "acct_1"), or(tc.conversation, supersedeConv), or(tc.person, "alice"))
			if err := w.step(first, bookKey, "table.book", input, or(tc.state, "SUCCEEDED"), or(tc.result, `{"status":"confirmed","reservation_id":"R1"}`)); err != nil {
				t.Fatal(err)
			}
			if tc.cancelled {
				w.cancel("acct_1", "R1", "SUCCEEDED")
			}
			st := w.run("acct_1")
			var got before
			if err := w.e.decide(w.ctx, st, func(tx *sql.Tx) (err error) {
				got, err = w.e.doneBefore(w.ctx, tx, st, "table.book", json.RawMessage(tc.now), []string{"ref"})
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("done before: %+v, want %+v", got, tc.want)
			}
		})
	}
}

// That a yes is a new request says that somebody has the same: it stays in the engine.
func TestWhatAnotherPersonHasIsNotInTheQuestion(t *testing.T) {
	if got := string(withoutPin(`{"what":"x","new_request":true}`)); got != `{"what":"x"}` {
		t.Errorf("the question carries %s", got)
	}
}
