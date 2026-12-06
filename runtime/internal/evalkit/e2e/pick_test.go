// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e

import (
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

func TestAnOptionIsPickedByIdLabelOrPositionAsTheCustomerReadsIt(t *testing.T) {
	opts := []protocol.Option{{ID: "o1", Label: "Table by the window"}, {ID: "o2", Label: "Table at the bar"}, {ID: "o3", Label: "19:30"}}
	for name, tc := range map[string]struct {
		tap  evals.Tap
		want string
	}{
		"id":                           {evals.Tap{Option: "o2"}, "o2"},
		"id in other case":             {evals.Tap{Option: "O2"}, "o2"},
		"label":                        {evals.Tap{Option: "Table at the bar"}, "o2"},
		"label in lowercase":           {evals.Tap{Option: "table at the bar"}, "o2"},
		"a label that looks like data": {evals.Tap{Option: "19:30"}, "o3"},
		"first position":               {evals.Tap{Position: 1}, "o1"},
		"last position":                {evals.Tap{Position: 3}, "o3"},
	} {
		if got, ok := pickOption(opts, tc.tap); !ok || got != tc.want {
			t.Errorf("%s: picked %q, %v, want %q", name, got, ok, tc.want)
		}
	}
	for name, tap := range map[string]evals.Tap{
		"unknown":          {Option: "o9"},
		"a part of label":  {Option: "window"},
		"position zero":    {},
		"position too far": {Position: 4},
	} {
		if got, ok := pickOption(opts, tap); ok {
			t.Errorf("%s: picked %q", name, got)
		}
	}
	if _, ok := pickOption(nil, evals.Tap{Position: 1}); ok {
		t.Error("an option was picked from no options")
	}
}
