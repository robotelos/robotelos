// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package narrator

import (
	"strings"
	"testing"
)

// The fixed sentence for a reached goal says that it is done and that the details are missing, and repeats no text it should not.
func TestTheFixedSentenceForAReachedGoal(t *testing.T) {
	const missing = " I could not write down the details; ask me if you need them."
	for name, c := range map[string]struct {
		data map[string]any
		want string
	}{
		"plain":            {map[string]any{"objective": "A table for two.", "outputs": map[string]any{"id": "R-1"}}, "This is done: A table for two."},
		"done again":       {map[string]any{"objective": "A table for two", "again": true}, "What you asked for earlier was undone, and I did it again: A table for two."},
		"a part again":     {map[string]any{"objective": "A table and a taxi", "again": true, "still_stands": []any{map[string]any{"what": "Books a taxi."}}}, "Part of what you asked for earlier was undone, and I did that part again. The rest still stands."},
		"times that clash": {map[string]any{"objective": "Plan the day", "overlaps": []any{"x"}}, "This is done: Plan the day. Some of its times are at the same time as something else."},
		"an internal id":   {map[string]any{"objective": "Look at run_0123456789abcdef01234567"}, "This is done."},
		"endless words":    {map[string]any{"objective": strings.Repeat("word ", 100)}, "This is done."},
		"no words":         {map[string]any{}, "This is done."},
	} {
		if got, ok := ReachedFallback(Fact{ID: "f2", Kind: KindGoalAchieved, Data: c.data}); !ok || got != c.want+missing {
			t.Errorf("%s: %q, %v; want %q", name, got, ok, c.want+missing)
		}
	}
	if text, ok := ReachedFallback(Fact{Kind: KindWorkStopped}); ok {
		t.Errorf("a stopped run is told as done: %q", text)
	}
	if text, ok := Fallback(Fact{Kind: KindGoalAchieved, Data: map[string]any{"objective": "x"}}); ok {
		t.Errorf("a reached goal has a fixed sentence before the last try: %q", text)
	}
}
