// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals

import (
	"context"
	"reflect"
	"testing"
)

func TestSimulatedGivesTheStepsOfTheScriptedUser(t *testing.T) {
	spec := Spec{
		Start:    Utterance{Say: "hello", Intent: IntentChat},
		Branches: []Branch{{ID: "more", When: Condition{AfterAgentMessage: 1}, Then: Utterance{Say: "more", Intent: IntentAnswer}}},
	}
	user := Simulated(NewScriptedUser(spec))
	var tr Transcript
	want := []struct {
		say, branch string
		done        bool
	}{{"hello", "", false}, {"more", "more", false}, {"", "", true}}
	for i, w := range want {
		step, branch, done, err := user.Next(context.Background(), View{Transcript: tr})
		if err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
		if done != w.done || branch != w.branch || step.Say != w.say {
			t.Fatalf("step %d: %q, branch %q, done %v, want %+v", i, step.Say, branch, done, w)
		}
		if done && !reflect.DeepEqual(step, Utterance{}) {
			t.Fatalf("step %d: %+v after the end", i, step)
		}
		tr = append(tr, Entry{Role: "agent", Text: "ok"})
	}
}
