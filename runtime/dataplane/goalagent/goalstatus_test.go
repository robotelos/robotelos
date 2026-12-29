// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// An answer about everything names every open goal and the last few that are over, in their order, and is bounded.
func TestTheOverviewIsBounded(t *testing.T) {
	var views []engine.GoalView
	for i := range 6 {
		views = append(views, engine.GoalView{Ref: fmt.Sprintf("e%d", i), State: engine.GoalAchieved})
	}
	views = append(views, engine.GoalView{Ref: "o1", State: engine.GoalWatching}, engine.GoalView{Ref: "o2", State: engine.GoalStopped})
	refs := func(in []engine.GoalView) (out []string) {
		for _, v := range in {
			out = append(out, v.Ref)
		}
		return out
	}
	// What was over last is told, wherever it stands in the list, and beyond the bound what waits for the person is told first.
	at := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	views[0].Updated = at
	for i := 1; i < len(views); i++ {
		views[i].Updated = at.Add(-time.Duration(i) * time.Hour)
	}
	if got := refs(overview(views)); !slices.Equal(got, []string{"e0", "e1", "e2", "o1", "o2"}) {
		t.Errorf("%v", got)
	}
	for i := range 2 * maxToldGoals {
		views = append(views, engine.GoalView{Ref: fmt.Sprintf("n%d", i), State: engine.GoalRepeats, Updated: at.Add(time.Duration(i) * time.Hour)})
	}
	if got := refs(overview(views)); len(got) != maxToldGoals || got[0] != "o2" || got[1] != fmt.Sprintf("n%d", maxToldGoals+1) || got[len(got)-1] != fmt.Sprintf("n%d", 2*maxToldGoals-1) {
		t.Errorf("%v told", got)
	}
	if got := overview(nil); len(got) != 0 {
		t.Errorf("%v of nothing", got)
	}
}

// A goal is told by what its state has, in the zone of its schedule, and by no ref, run or event.
func TestAGoalIsToldWithoutItsIDs(t *testing.T) {
	at := time.Date(2030, 1, 2, 6, 30, 0, 0, time.UTC)
	round := engine.GoalView{Ref: "g9", RunID: "run_9", Objective: "Tell me the tide", State: engine.GoalStopped, Reason: "REFUSED", Reports: []string{"evt_9"}}
	for name, tc := range map[string]struct {
		view engine.GoalView
		want string
	}{
		"a watch": {
			engine.GoalView{Ref: "g1", RunID: "run_1", Objective: "Find the parcel", State: engine.GoalWatching, Left: []string{"look"}, Until: at.Add(time.Hour), Next: at},
			`{"goal":"Find the parcel","left":["look"],"next":"2030-01-02 06:30","state":"WATCHING","until":"2030-01-02 07:30","zone":"UTC"}`,
		},
		"over": {
			engine.GoalView{Ref: "g2", RunID: "run_2", Objective: "Sell the bike", State: engine.GoalAchieved, Done: []string{"sell"}, Reports: []string{"evt_2", "evt_gone"}},
			`{"done":["sell"],"goal":"Sell the bike","state":"ACHIEVED","told":"The bike is sold."}`,
		},
		"of somebody else": {
			engine.GoalView{Ref: "g3", Objective: "Fix the boiler", State: engine.GoalNeedsApproval, Others: true, Asks: []string{"Orders the part."}},
			`{"goal":"Fix the boiler","others":true,"state":"NEEDS_OTHER"}`,
		},
		"on a calendar": {
			engine.GoalView{
				Ref: "s1", Objective: "Tell me the tide", State: engine.GoalRepeats, Next: at, Round: &round,
				Schedule: &engine.StandingView{At: "07:30", Days: []string{"monday"}, Zone: "Europe/Berlin", Until: "2030-03-01 07:30", Done: 3, Rounds: 9},
			},
			`{"goal":"Tell me the tide","made":3,"next":"2030-01-02 07:30","round":{"reason":"REFUSED","state":"STOPPED","told":"It was refused."},"rounds":9,"state":"REPEATS",` +
				`"until":"2030-03-01 07:30","when":{"at":"07:30","days":["monday"],"zone":"Europe/Berlin"},"zone":"Europe/Berlin"}`,
		},
		"on events": {
			engine.GoalView{
				Ref: "s2", Objective: "Water the plants", State: engine.GoalRepeatsPaused, Reason: "PERSON",
				Schedule: &engine.StandingView{On: []string{"soil"}, Limit: map[string]any{"runs": 4}, Until: "2030-03-01 07:30"},
			},
			`{"goal":"Water the plants","made":0,"reason":"PERSON","state":"REPEATS_PAUSED","until":"2030-03-01 07:30","when":{"limit":{"runs":4},"on":["soil"]},"zone":"UTC"}`,
		},
	} {
		texts := map[string]string{"evt_2": "The bike is sold.", "evt_9": "It was refused."}
		got, err := json.Marshal(goalEntry(tc.view, texts, 100))
		if err != nil || string(got) != tc.want {
			t.Errorf("%s:\n%s\nwant\n%s", name, got, tc.want)
		}
	}
	if got := clip(strings.Repeat("ä", 5), 3); got != "äää…" {
		t.Errorf("clipped to %q", got)
	}
}

// The person may change every goal that has a plan, but not by a change of the plan the one that waits for values.
func TestTheWorkThatCanBeChangedLeavesOutWhatWaitsForValues(t *testing.T) {
	items := []engine.WorkItem{
		{RunID: "1", Objective: "waits for a value", Status: "ACTIVE", Planned: true},
		{RunID: "2", Objective: "goes on", Status: "ACTIVE", Planned: true},
		{RunID: "3", Objective: "stopped, can be revised", Status: "PAUSED", Planned: true, Revisable: true},
		{RunID: "4", Objective: "stopped", Status: "PAUSED", Planned: true},
		{RunID: "5", Objective: "on hold", Status: "SUSPENDED", Planned: true},
		{RunID: "6", Objective: "no plan", Status: "PLANNING"},
	}
	if got := changeableWork(items, []engine.Obligation{{RunID: "1"}}); !slices.Equal(got, []string{"goes on", "stopped, can be revised"}) {
		t.Errorf("%v", got)
	}
	if got := pausedOf(items); !slices.Equal(got, []string{"on hold"}) {
		t.Errorf("%v", got)
	}
}
