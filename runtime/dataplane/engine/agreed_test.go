// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"reflect"
	"testing"
)

func TestWhatWasAgreedIsReadFromTheCommandsOfTheRun(t *testing.T) {
	for _, c := range []struct {
		name, kind, reason, payload string
		want                        []string
	}{
		{"a change in words", "REPLAN", "Make it 20:00", `{}`, []string{"Make it 20:00"}},
		{"an answer in words", "ANSWER", "", `{"words":" four of us ","values":{"t.party_size":4}}`, []string{"four of us"}},
		{"values without words", "ANSWER", "", `{"values":{"t.time":"20:00","t.party_size":4}}`, []string{"party_size: 4", "time: 20:00"}},
		{"a direct change", "CHANGE", "", `{"changes":{"t.time":"21:00"}}`, []string{"time: 21:00"}},
		{"unreadable", "CHANGE", "", `x`, nil},
	} {
		if got := agreedLines(c.kind, c.reason, []byte(c.payload)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
