//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"database/sql"
	"testing"
)

// The run of an answer carries the words of the request and of the answer, so it says a path only when both came by the same one: what
// was asked through a gateway does not become direct by an answer, in the column and in the origin that later work copies.
func TestAnAnswerKeepsAPathOnlyWhenTheQuestionCameByTheSame(t *testing.T) {
	r := newResponderRig(t)
	const gateway = "gateway:portal"
	for i, tc := range []struct{ asked, answered, want string }{
		{"direct", "direct", "direct"},
		{gateway, gateway, gateway},
		{gateway, "direct", ""},
		{"", "direct", ""},
		{"direct", gateway, ""},
		{"direct", "", ""},
	} {
		trigger := string(rune('a' + i))
		w := r.ask("evt_"+trigger, "par_alice")
		if _, err := r.admin.ExecContext(r.ctx, `UPDATE robotelos_engine_runs SET owner_agent = 'concierge', owner_principal = 'par_alice', owner_via = NULLIF($2, '') WHERE run_id = $1`, w.RunID, tc.asked); err != nil {
			t.Fatal(err)
		}
		id, _, err := SubmitAnswer(r.ctx, r.app, w, Request{
			AccountID: "acct_1", ConversationID: responderConv, TriggerEventID: "evt_answer_" + trigger, AgentID: "concierge", Text: "at 19:00",
			Origin: Origin{Principal: "par_alice", Via: tc.answered},
		})
		if err != nil {
			t.Fatal(err)
		}
		var column, origin sql.NullString
		if err := r.admin.QueryRowContext(r.ctx, `SELECT owner_via, request->'origin'->>'Via' FROM robotelos_engine_runs WHERE run_id = $1`, id).Scan(&column, &origin); err != nil {
			t.Fatal(err)
		}
		if column.String != tc.want || origin.String != tc.want {
			t.Errorf("asked by %q, answered by %q: the run says %q and its origin %q, want %q", tc.asked, tc.answered, column.String, origin.String, tc.want)
		}
	}
}
