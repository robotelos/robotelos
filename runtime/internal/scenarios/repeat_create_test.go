//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// A wish said again arrives as new work in the same conversation. When the planner writes the same booking again, with the same or another
// step key, the engine does not book a second time on its own: it asks the person, in the narrator's words, whether they want it again
// (robotelos#56). A yes books again under a new key, a no ends the work and says that it was done already.

const (
	bookTableAgain = "I would like a table for two at 19:00, please"
	// askedAgain is what the scripted narrator says for a repeat question, and declinedAgain for a no to it.
	askedAgain    = "already done earlier"
	declinedAgain = "so I did not do it again"
)

// reserveTableProposal is ReserveProposal with the step key reserve_table instead of reserve: the same capability and the same input.
func reserveTableProposal(t *testing.T) string {
	t.Helper()
	const from, to = `"key": "reserve",`, `"key": "reserve_table",`
	if strings.Count(ReserveProposal, from) != 1 {
		t.Fatalf("ReserveProposal does not hold the step key %s exactly once", from)
	}
	return strings.Replace(ReserveProposal, from, to, 1)
}

// bookedOnce books a table in a first turn of a conversation, with the planner answering first and then each of later in turn, and returns
// the conversation after the first run completed.
func bookedOnce(t *testing.T, owner, first string, later ...string) (*world, *talk) {
	t.Helper()
	w := newWorld(t, first)
	w.appendAnswers(later...)
	w.interp.On(bookTableAgain, InterpretWork)
	w.start(w.engine(owner, engine.Hooks{}))
	c := w.converse()
	c.say("Book a table for two at 19:00", "Done:")
	w.eventually("the first run to complete", func() bool { return w.runs("COMPLETED") == 1 })
	return w, c
}

func (w *world) runs(status string) int {
	return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = $1`, status)
}

func (w *world) bookingOps() int {
	return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'restaurant.reserve'`)
}

// The same booking with another step key is asked about, and nothing is booked while the person has not answered.
func TestARepeatedWishWithAnotherStepKeyIsAskedAboutAndWaits(t *testing.T) {
	w, c := bookedOnce(t, "engine-repeat-ask", reserveTableProposal(t), ReserveProposal)
	said := c.say(bookTableAgain, askedAgain)
	if last := said[len(said)-1]; !strings.Contains(last, "yes or no") {
		t.Errorf("the person is asked for a yes or a no: %q", said)
	}
	w.eventually("the repeat question to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	time.Sleep(1200 * time.Millisecond) // long enough for a booking that was sent too early
	if n, calls := w.rest.Counts(); n != 1 || calls != 1 {
		t.Errorf("%d reservations (%d calls) while the person was asked, want 1 (1)", n, calls)
	}
	if n := w.bookingOps(); n != 1 {
		t.Errorf("%d booking operations, want 1: the repeat is not written while it waits", n)
	}
	if n := w.runs("RUNNING"); n != 1 {
		t.Errorf("%d runs wait, want 1", n)
	}
}

// A yes books again, also when the planner wrote the same step key, so that the key of the provider is not what makes the second booking:
// the question's id at the end of its key does. Three yeses are three bookings.
func TestAYesToARepeatedWishBooksAgainWhateverTheStepKey(t *testing.T) {
	for name, plan := range map[string]func(*testing.T) string{
		"another step key":  func(*testing.T) string { return ReserveProposal },
		"the same step key": reserveTableProposal,
	} {
		t.Run(name, func(t *testing.T) {
			first := reserveTableProposal(t)
			again := plan(t)
			w, c := bookedOnce(t, "engine-repeat-yes", first, again, again)
			for i := 2; i <= 3; i++ {
				c.say(bookTableAgain, askedAgain)
				w.eventually("the repeat question to be open", func() bool { return w.approvalStatus() == "OPEN/" })
				if err := w.decide("APPROVE", fmt.Sprintf("evt_yes_%d", i)); err != nil {
					t.Fatal(err)
				}
				c.hear("Done:")
				w.eventually("the run to complete", func() bool { return w.runs("COMPLETED") == i })
				if n, _ := w.rest.Counts(); n != i {
					t.Fatalf("%d reservations after %d yes, want %d", n, i-1, i)
				}
			}
			if n := w.count(`SELECT count(DISTINCT idempotency_key) FROM robotelos_engine_operations WHERE capability = 'restaurant.reserve'`); n != 3 {
				t.Errorf("%d distinct keys for three bookings, want 3", n)
			}
		})
	}
}

// A no ends the work: nothing is booked again, the run is cancelled as the person decided, and they are told that it was done already.
func TestANoToARepeatedWishEndsTheWorkAndSaysItWasDoneAlready(t *testing.T) {
	w, c := bookedOnce(t, "engine-repeat-no", reserveTableProposal(t), ReserveProposal)
	c.say(bookTableAgain, askedAgain)
	w.eventually("the repeat question to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	if err := w.decide("REJECT", "evt_no"); err != nil {
		t.Fatal(err)
	}
	c.hear(declinedAgain)
	w.eventually("the second run to end", func() bool { return w.runs("CANCELLED") == 1 })
	if n, calls := w.rest.Counts(); n != 1 || calls != 1 {
		t.Errorf("%d reservations (%d calls), want 1 (1)", n, calls)
	}
	if n := w.bookingOps(); n != 1 {
		t.Errorf("%d booking operations, want 1", n)
	}
	report := w.str(`SELECT input::text FROM robotelos_engine_operations WHERE op_key LIKE 'r/stop/declined%'`)
	if !strings.Contains(report, `"already_done":true`) || !strings.Contains(report, `"reason":"DECLINED"`) {
		t.Errorf("the stop report does not say that it was declined and done already: %s", report)
	}
}

// Another input is another booking: it is not asked about.
func TestARepeatedWishWithAnotherInputIsNotAskedAbout(t *testing.T) {
	other := strings.Replace(ReserveProposal, `"party_size": 2`, `"party_size": 3`, 1)
	if other == ReserveProposal {
		t.Fatal("the control needs another input")
	}
	w, c := bookedOnce(t, "engine-repeat-other-input", ReserveProposal, other)
	c.say(bookTableAgain, "Done:")
	if n, _ := w.rest.Counts(); n != 2 {
		t.Errorf("%d reservations, want 2", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`); n != 0 {
		t.Errorf("%d questions, want none", n)
	}
}

// A crash right after the question was decided does not ask twice: the engine that takes over finds the open question and sends nothing.
func TestARepeatQuestionIsAskedOnceAcrossACrash(t *testing.T) {
	w := newWorld(t, reserveTableProposal(t))
	w.appendAnswers(ReserveProposal)
	w.interp.On(bookTableAgain, InterpretWork)
	first := w.start(w.engine("engine-repeat-crash-a", crashAt("r/approval/", false)))
	c := w.converse()
	c.say("Book a table for two at 19:00", "Done:")
	if err := c.conv.Send(w.ctx, bookTableAgain); err != nil {
		t.Fatal(err)
	}
	w.crashed(first)
	w.start(w.engine("engine-repeat-crash-b", engine.Hooks{}))
	c.hear(askedAgain)
	time.Sleep(800 * time.Millisecond)
	if n := w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`); n != 1 {
		t.Errorf("%d questions, want 1", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'r/approval/%'`); n != 1 {
		t.Errorf("%d question reports, want 1", n)
	}
	if n, _ := w.rest.Counts(); n != 1 {
		t.Errorf("%d reservations, want 1", n)
	}
}

// A no to a repeated branch of a set of alternatives fails the set: the next branch is not tried, because the first was done already.
func TestANoToARepeatedBranchDoesNotTryTheNextBranch(t *testing.T) {
	w, pk, _ := tableWorld(t, func(r *Restaurant) *pickyRestaurant { return &pickyRestaurant{Restaurant: r} })
	w.appendAnswers(TableForTwoOrThree)
	w.start(w.engine("engine-repeat-alt", engine.Hooks{}))
	c := w.converse()
	c.say(askTable, "Done:")
	w.eventually("the first run to complete", func() bool { return w.runs("COMPLETED") == 1 })
	c.say(askTable, askedAgain)
	w.eventually("the repeat question to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	if err := w.decide("REJECT", "evt_no"); err != nil {
		t.Fatal(err)
	}
	c.hear(declinedAgain)
	w.eventually("the second run to end", func() bool { return w.runs("CANCELLED") == 1 })
	if pk.askedFor(2) != 1 || pk.askedFor(3) != 0 {
		t.Errorf("the table for two was asked for %d times and the one for three %d times, want 1 and 0", pk.askedFor(2), pk.askedFor(3))
	}
}
