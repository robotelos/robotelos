//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"fmt"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// A conversation with a real model (Ollama) in which one value is kept and the next is refused: the replies after "at 8 pm" and after
// "on the 31st of February" must not ask for the time again. Every turn waits for the reply that asks something. The texts are logged,
// because the check is a plain text match. The last step of the dialog ("on Friday" and the booking) is left out on purpose: qwen3:8b's
// interpreter reads "on Friday" as another date, which is not what this test is about.
// Skips unless ROBOTELOS_EVAL_OLLAMA_URL is set; see live_edge_test.go for the command.
func TestLiveAKeptValueIsNotAskedAgain(t *testing.T) {
	w, name := liveWorld(t)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	var problems []string
	for i, say := range []string{"Please book a table for four.", "at 8 pm", "on the 31st of February"} {
		replies := c.say(say, "?")
		t.Logf("model %s, turn %d %q -> %q", name, i+1, say, replies)
		if i == 0 {
			continue
		}
		for _, r := range replies {
			for _, p := range []string{"what time", "which time", "at what time"} {
				if strings.Contains(strings.ToLower(r), p) {
					problems = append(problems, fmt.Sprintf("turn %d asks again for the time: %q", i+1, r))
				}
			}
		}
	}
	if len(problems) > 0 {
		t.Errorf("%s\n%s", strings.Join(problems, "; "), w.liveState())
	}
}
