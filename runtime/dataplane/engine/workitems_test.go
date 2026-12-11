// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"database/sql"
	"errors"
	"testing"
)

// Work that stopped by itself (a run PAUSED after a refusal or an outcome that is not known) can only be dropped: a stop is about it, a
// change, a wait or a go-on never is. Each wish is checked with the filter its own request uses.
func TestPausedWorkIsACandidateForAStopOnly(t *testing.T) {
	active := WorkItem{RunID: "run_a", Ref: "g1", Status: "ACTIVE", Planned: true}
	paused := WorkItem{RunID: "run_p", Ref: "g2", Status: "PAUSED", Planned: true}
	suspended := WorkItem{RunID: "run_s", Ref: "g3", Status: "SUSPENDED", Planned: true}
	finishing := WorkItem{RunID: "run_f", Ref: "g4", Status: "FINISHING", Planned: true}
	cases := []struct {
		name    string
		items   []WorkItem
		named   string
		allowed func(WorkItem) bool
		want    string
		err     error
	}{
		{"a stop takes the only paused work", []WorkItem{paused}, "", abandonable, "run_p", nil},
		{"a stop that names paused work takes it", []WorkItem{active, paused}, "run_p", abandonable, "run_p", nil},
		{"a stop with running and paused work open is ambiguous", []WorkItem{active, paused}, "", abandonable, "", ErrAmbiguous},
		{"a stop that names running work keeps to it", []WorkItem{active, paused}, "run_a", abandonable, "run_a", nil},
		{"a stop that names a run that is not open finds nothing", []WorkItem{paused}, "run_x", abandonable, "", ErrNoSuchWork},
		{"a change is never about paused work", []WorkItem{paused}, "", replannable, "", sql.ErrNoRows},
		{"a change that names paused work finds nothing", []WorkItem{active, paused}, "run_p", replannable, "", ErrNoSuchWork},
		{"a change beside paused work takes the running one", []WorkItem{active, paused}, "", replannable, "run_a", nil},
		{"a wait is never about paused work", []WorkItem{paused}, "", withStatus("ACTIVE"), "", sql.ErrNoRows},
		{"a go-on is never about paused work", []WorkItem{paused, suspended}, "", withStatus("SUSPENDED"), "run_s", nil},
		{"a go-on that names paused work finds nothing", []WorkItem{paused}, "run_p", withStatus("SUSPENDED"), "", ErrNoSuchWork},
		{"work that is finishing is what a stop is about when nothing else is open", []WorkItem{finishing}, "", abandonable, "run_f", nil},
		{"paused work comes before work that is finishing", []WorkItem{paused, finishing}, "", abandonable, "run_p", nil},
	}
	for _, c := range cases {
		got, err := pickWork(c.items, c.named, c.allowed)
		if !errors.Is(err, c.err) || got.RunID != c.want {
			t.Errorf("%s: got %q, %v; want %q, %v", c.name, got.RunID, err, c.want, c.err)
		}
	}
}

// A run that paused after its goal was achieved (its report could not be posted) is not open work: there is nothing left to stop, and the
// person is never offered it.
func TestAPausedRunWhoseGoalIsAchievedIsNoWork(t *testing.T) {
	cases := []struct {
		run    RunStatus
		goal   string
		status string
		open   bool
	}{
		{runPaused, "ACTIVE", "PAUSED", true},
		{runPaused, "", "PAUSED", true},
		{runPaused, "SUSPENDED", "PAUSED", true},
		{runPaused, "ACHIEVED", "", false},
		{runRunning, "ACHIEVED", "FINISHING", true},
		{runRunning, "", "PLANNING", true},
		{runRunning, "SUSPENDED", "SUSPENDED", true},
		{runRunning, "ACTIVE", "ACTIVE", true},
	}
	for _, c := range cases {
		status, open := itemStatus(c.run, c.goal)
		if status != c.status || open != c.open {
			t.Errorf("run %s, goal %q: got %q %v, want %q %v", c.run, c.goal, status, open, c.status, c.open)
		}
	}
}

// A change of the plan the person asks for is about work that goes on, or that stopped revisable (robotelos/robotelos#293); a change of
// values and every other paused run are not.
func TestOnlyARevisablePausedRunCanHaveItsPlanChanged(t *testing.T) {
	for _, c := range []struct {
		name            string
		item            WorkItem
		amend, valueSet bool
	}{
		{"active with a plan", WorkItem{Status: "ACTIVE", Planned: true}, true, true},
		{"active without a plan", WorkItem{Status: "ACTIVE"}, false, false},
		{"paused revisable with a plan", WorkItem{Status: "PAUSED", Planned: true, Revisable: true}, true, false},
		{"paused for an operator", WorkItem{Status: "PAUSED", Planned: true}, false, false},
		{"paused revisable without a plan", WorkItem{Status: "PAUSED", Revisable: true}, false, false},
		{"suspended", WorkItem{Status: "SUSPENDED", Planned: true}, false, false},
		{"finishing", WorkItem{Status: "FINISHING", Planned: true}, false, false},
	} {
		if got := c.item.Amendable(); got != c.amend {
			t.Errorf("%s: Amendable = %v, want %v", c.name, got, c.amend)
		}
		if got := replannable(c.item); got != c.valueSet {
			t.Errorf("%s: replannable = %v, want %v", c.name, got, c.valueSet)
		}
	}
}
