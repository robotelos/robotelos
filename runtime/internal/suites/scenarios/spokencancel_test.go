// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package scenarios

import (
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

// A cancel by voice is not part of the first release (robotelos/robotelos#300, decision 4 of 2026-12-09): a spoken yes approves no cancel,
// also when the question was heard in full. Written agreement works.
func TestASpokenYesCancelsNothing(t *testing.T) {
	w, stub := supersedeWorld(t, realCancel(t), true)
	w.interp.On("yes", InterpretApprove)
	w.start(w.engine("engine-1", engine.Hooks{}))
	conv, err := telephoneScenarioClient(t, w, alice, "voice").Start(w.ctx, "concierge", "Spoken work")
	if err != nil {
		t.Fatal(err)
	}
	say := func(text string) {
		t.Helper()
		if err := conv.Send(w.ctx, text); err != nil {
			t.Fatal(err)
		}
	}
	say("Book a table for two at 19:00")
	for {
		m, err := conv.Next(w.ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !m.Mine && strings.Contains(m.Text, "Done:") {
			break
		}
	}
	w.appendAnswers(cancelProposal(`{}`))
	say(cancelTable)
	q := nextQuestion(t, w, conv)
	w.eventually("the approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	if err := conv.MarkHeard(w.ctx, q.EventID, heardAs(q, nil)); err != nil {
		t.Fatal(err)
	}
	say("yes")
	w.eventually("the person to be told that the spoken yes approved nothing", func() bool {
		return w.narr.CallsWithKind(narrator.KindSpokenYesGaveUp) == 1
	})
	time.Sleep(1200 * time.Millisecond)
	if n := len(effectsOf(stub, "restaurant.cancel")); n != 0 || w.approveCommands() != 0 {
		t.Fatalf("a spoken yes cancelled: %d cancels, %d approvals recorded", n, w.approveCommands())
	}
	if got := w.approvalStatus(); got != "OPEN/" {
		t.Errorf("the question is %s, want still open for a written yes", got)
	}
	w.yesToTheCancel()
	w.eventually("the written yes to cancel", func() bool { return len(effectsOf(stub, "restaurant.cancel")) == 1 })
}
