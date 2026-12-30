//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// A request for a schedule sets up one that will run, or the person is told why not (robotelos/robotelos#918).

// setupWorld is a world whose scripted planner gives the answers, one for each request that the person sends.
func setupWorld(t *testing.T, requests []string, answers ...string) *world {
	t.Helper()
	w := newWorld(t, answers...)
	w.catalog, w.providers, w.zone = watchCatalog(t), map[string]engine.Provider{}, "Europe/Berlin"
	for _, r := range requests {
		w.interp.On(r, InterpretWork)
	}
	return w
}

func (w *world) standings() int {
	return w.count(`SELECT count(*) FROM robotelos_standing_goals WHERE status <> 'ENDED'`)
}

// SS1: the end comes before the first round, on a calendar and by a period: nothing is stored and nothing is confirmed. The control ends
// just after its first round.
func TestSS1_AScheduleThatWouldNeverRunIsNotSetUp(t *testing.T) {
	now := time.Now().UTC()
	in := func(d time.Duration) string { return now.Add(d).Format(time.RFC3339) }
	weekday := int(now.AddDate(0, 0, 3).Weekday())
	for name, c := range map[string]struct {
		spec string
		runs bool
	}{
		"a weekday after the end":                        {fmt.Sprintf(`{"task":"Tell me the camera price","calendar":{"at":"12:00","days":[%d],"zone":"UTC"},"until":%q}`, weekday, in(24*time.Hour)), false},
		"a period after the end":                         {fmt.Sprintf(`{"task":"Tell me the status of the permit","everySeconds":7200,"until":%q}`, in(time.Hour)), false},
		"a new letter before the end, a period after it": {fmt.Sprintf(`{"task":"Tell me the dates","everySeconds":172800,"on":["folder/school"],"until":%q}`, in(24*time.Hour)), true},
		"a weekday before the end":                       {fmt.Sprintf(`{"task":"Tell me the camera price","calendar":{"at":"12:00","days":[%d],"zone":"UTC"},"until":%q}`, weekday, in(5*24*time.Hour)), true},
		"a period before the end":                        {fmt.Sprintf(`{"task":"Tell me the status of the permit","everySeconds":7200,"until":%q}`, in(3*time.Hour)), true},
	} {
		t.Run(name, func(t *testing.T) {
			const says = "Tell me again and again"
			w := setupWorld(t, []string{says}, standingAnswerOf(c.spec))
			w.start(w.engine("engine-1", engine.Hooks{}))
			want, stored := "I cannot do that: the schedule would end before its first round", 0
			if c.runs {
				want, stored = "Set up:", 1
			}
			w.ask(says, want)
			if n := w.standings(); n != stored {
				t.Errorf("%d schedules, want %d", n, stored)
			}
		})
	}
}

// SS2: the person asks for the same schedule twice. One stands, and the second request is told until when it does. The same task at
// another time is a schedule of its own.
func TestSS2_TheSameScheduleAskedForTwiceStandsOnce(t *testing.T) {
	for name, c := range map[string]struct{ first, again, other string }{
		"calendar": {
			`{"task":"Tell me the camera price","calendar":{"at":"07:00","days":[1,2,3,4,5]}}`,
			`{"task":"tell me the camera price ","calendar":{"at":"07:00","days":[5,4,3,2,1],"zone":"Europe/Berlin"}}`,
			`{"task":"Tell me the camera price","calendar":{"at":"18:00","days":[1,2,3,4,5]}}`,
		},
		"period": {
			`{"task":"Tell me the status of the permit","everySeconds":3600}`,
			`{"task":"Tell me the status of the permit","everySeconds":3600,"maxSlots":10}`,
			`{"task":"Tell me the status of the permit","everySeconds":7200}`,
		},
		"events": {
			`{"task":"Tell me the dates","on":["folder/school","folder/club"]}`,
			`{"task":"Tell me the dates","on":["folder/club","folder/school"],"maxPerDay":2}`,
			`{"task":"Tell me the dates","on":["folder/club"]}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			says := []string{"Set it up", "Set it up again", "And one more"}
			w := setupWorld(t, says, standingAnswerOf(c.first), standingAnswerOf(c.again), standingAnswerOf(c.other))
			w.start(w.engine("engine-1", engine.Hooks{}))
			conv := w.converse()
			conv.say(says[0], "Set up:")
			if got := strings.Join(conv.say(says[1], "I cannot do that:"), "\n"); !strings.Contains(got, "the same schedule is already set up, until 20") {
				t.Errorf("told %q", got)
			}
			if n := w.standings(); n != 1 {
				t.Errorf("%d schedules after the second request, want 1", n)
			}
			conv.say(says[2], "Set up:")
			if n := w.standings(); n != 2 {
				t.Errorf("%d schedules, want 2: another time is another schedule", n)
			}
		})
	}
}

// SS3: what is equal is equal for one person in one conversation: another person's and another conversation's stand beside it, an ended
// one does not count, a paused one does, and one whose end passed while it was paused does not.
func TestSS3_OnlyAScheduleThatStillStandsForThePersonIsTheSame(t *testing.T) {
	w, conv := standingRig(t, briefPlan(), map[string]engine.Provider{})
	other, err := w.client.Start(w.ctx, "concierge", "Other")
	if err != nil {
		t.Fatal(err)
	}
	stand := func(id, conversation, subject string) error {
		_, err := engine.Stand(w.ctx, w.appDB(), engine.Standing{
			ID: id, AccountID: alice.Account, ConversationID: conversation, AgentID: "concierge", Text: "Brief me",
			Origin: engine.Origin{Principal: subject}, Every: time.Hour, Until: time.Now().Add(48 * time.Hour),
		})
		return err
	}
	same := func(err error) bool { return errors.As(err, new(*engine.StandingExistsError)) }
	for _, s := range []struct{ id, conv, subject string }{{"std_a", conv, "par_ann"}, {"std_b", conv, "par_bob"}, {"std_c", other.ID(), "par_ann"}} {
		if err := stand(s.id, s.conv, s.subject); err != nil {
			t.Fatalf("%s: %v", s.id, err)
		}
	}
	if err := stand("std_a", conv, "par_ann"); err != nil {
		t.Errorf("a run that is decided again after a crash stored it already: %v", err)
	}
	if err := stand("std_a2", conv, "par_ann"); !same(err) {
		t.Errorf("the same again: %v", err)
	}
	if err := stand("std_d", other.ID(), ""); !errors.Is(err, engine.ErrNoOwner) {
		t.Errorf("a schedule that no person asked for: %v, want ErrNoOwner", err)
	}
	w.exec(`UPDATE robotelos_standing_goals SET status = 'PAUSED', end_reason = 'person' WHERE standing_id = 'std_a'`)
	if err := stand("std_a3", conv, "par_ann"); !same(err) {
		t.Errorf("the paused one is still theirs: %v", err)
	}
	w.exec(`UPDATE robotelos_standing_goals SET until_at = now() + interval '20 minutes' WHERE standing_id = 'std_a'`)
	if err := stand("std_a4", conv, "par_ann"); err != nil {
		t.Errorf("the paused one has no round left: %v", err)
	}
	// The one that has no round left does not stand in the way of the new one, whose words are the same.
	if got, err := engine.ChangeStanding(w.ctx, pgtest.OpenDB(t, w.sch.Engine, 2), engine.StandingChange{
		Account: alice.Account, Conversation: conv, Principal: "par_ann", Words: "brief", Action: engine.StandingPause, Key: "k1",
	}); err != nil || got != "PAUSED" {
		t.Errorf("pause the new one by its words: %q %v", got, err)
	}
	w.exec(`UPDATE robotelos_standing_goals SET status = 'ENDED', end_reason = 'person' WHERE standing_id = 'std_a4'`)
	if err := stand("std_a5", conv, "par_ann"); err != nil {
		t.Errorf("the ended one is over: %v", err)
	}
}

// SS4: requests that race set up one schedule when they are the same, and never more than the limit when they are not. One that ends
// makes room.
func TestSS4_RequestsThatRaceNeitherDoubleAScheduleNorPassTheLimit(t *testing.T) {
	w, conv := standingRig(t, briefPlan(), map[string]engine.Provider{})
	db := w.appDB()
	race := func(n int, text func(int) string) (made, full, same int) {
		var a, b, c atomic.Int32
		var wg sync.WaitGroup
		for i := range n {
			wg.Go(func() {
				task := text(i)
				created, err := engine.Stand(w.ctx, db, engine.Standing{
					ID: fmt.Sprintf("std_%s_%d", strings.ReplaceAll(task, " ", "_"), i), AccountID: alice.Account, ConversationID: conv, AgentID: "concierge", Text: task,
					Origin: engine.Origin{Principal: "par_ann"}, Every: time.Hour, Until: time.Now().Add(48 * time.Hour),
				})
				switch {
				case err == nil && created:
					a.Add(1)
				case errors.Is(err, engine.ErrStandingFull):
					b.Add(1)
				case errors.As(err, new(*engine.StandingExistsError)):
					c.Add(1)
				default:
					t.Errorf("%s: %v %v", task, created, err)
				}
			})
		}
		wg.Wait()
		return int(a.Load()), int(b.Load()), int(c.Load())
	}
	if made, full, same := race(8, func(int) string { return "Brief me" }); made != 1 || full != 0 || same != 7 {
		t.Errorf("the same eight times: %d made, %d over the limit, %d the same", made, full, same)
	}
	if made, full, _ := race(engine.MaxStandings+4, func(i int) string { return fmt.Sprintf("Task %d", i) }); made != engine.MaxStandings-1 || full != 5 {
		t.Errorf("%d made and %d over the limit, want %d and 5", made, full, engine.MaxStandings-1)
	}
	w.exec(`UPDATE robotelos_standing_goals SET status = 'ENDED', end_reason = 'person' WHERE request->>'text' = 'Brief me'`)
	if made, full, _ := race(2, func(i int) string { return fmt.Sprintf("Later %d", i) }); made != 1 || full != 1 {
		t.Errorf("after one ended: %d made, %d over the limit", made, full)
	}
}

// SS6: the person is told the limit, and that a schedule they ask for again is paused.
func TestSS6_ThePersonIsToldTheLimitAndThatTheSameIsPaused(t *testing.T) {
	const says, again = "One more schedule", "Set it up again"
	w := setupWorld(t, []string{says, again}, standingAnswerOf(`{"task":"Brief me","everySeconds":3600}`), standingAnswerOf(`{"task":"Task 0","everySeconds":3600}`))
	conv := w.converse()
	for i := range engine.MaxStandings {
		w.stand(fmt.Sprintf("std_%d", i), conv.conv.ID(), time.Hour, 48*time.Hour, func(s *engine.Standing) {
			s.Text, s.Origin.Principal = fmt.Sprintf("Task %d", i), alice.ID
		})
	}
	w.exec(`UPDATE robotelos_standing_goals SET status = 'PAUSED', end_reason = 'person' WHERE standing_id = 'std_0'`)
	w.start(w.engine("engine-1", engine.Hooks{}))
	conv.say(says, "as many schedules as one person may have: end one first")
	conv.say(again, "it is paused and can be resumed")
	if n := w.standings(); n != engine.MaxStandings {
		t.Errorf("%d schedules, want %d", n, engine.MaxStandings)
	}
}

// SS5: a paused schedule that has no round left before its end is not resumed: the person would be told that it goes on, and it would
// never run. One with a round left is.
func TestSS5_AScheduleWithNoRoundLeftIsNotResumed(t *testing.T) {
	w, conv := standingRig(t, briefPlan(), map[string]engine.Provider{})
	for _, id := range []string{"over", "short", "left", "events"} {
		w.stand("std_"+id, conv, time.Hour, 48*time.Hour, func(s *engine.Standing) {
			if s.Text = "Brief me " + id; id == "events" {
				s.On = []string{"folder/school"}
			}
		})
	}
	w.exec(`UPDATE robotelos_standing_goals SET status = 'PAUSED', end_reason = 'person', next_slot_at = now() - interval '10 minutes',
		until_at = now() + CASE standing_id WHEN 'std_over' THEN interval '-1 minute' WHEN 'std_left' THEN interval '3 hours' ELSE interval '20 minutes' END`)
	s := w.schedules()
	for _, id := range []string{"over", "short"} {
		if _, err := w.change(s, conv, capabilities.ScheduleResume, `{"task":"`+id+`"}`, "k-"+id); !isRefused(err, engine.ErrStandingEnded) {
			t.Errorf("%s: %v, want that it is over", id, err)
		}
		if got := w.standingState("std_" + id); got != "PAUSED/person" {
			t.Errorf("%s is %s after a refused change", id, got)
		}
	}
	for _, id := range []string{"left", "events"} { // an event may still bring a round
		if got, err := w.change(s, conv, capabilities.ScheduleResume, `{"task":"`+id+`"}`, "k-"+id); err != nil || got != "active" {
			t.Errorf("%s has a round left: %q %v", id, got, err)
		}
	}
}
