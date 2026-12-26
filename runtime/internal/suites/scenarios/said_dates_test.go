//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// The narrator is given the dates that were sent, so that it can name them: in the done message and in a progress line.
func TestTheFactsOfProgressAndDoneCarryTheDates(t *testing.T) {
	w := trip(t)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.listen(tripTurn, "Done:")
	done := w.str(`SELECT input::text FROM robotelos_engine_operations WHERE op_key LIKE 'r/%/achieved'`)
	step := w.str(`SELECT input::text FROM robotelos_engine_operations WHERE op_key LIKE 'p/%/step1'`)
	for name, got := range map[string]string{"done": done, "progress": step} {
		if flat := strings.ReplaceAll(got, " ", ""); !strings.Contains(flat, `"dates":[{`) || !strings.Contains(flat, `"time":"19:00"`) {
			t.Errorf("%s: %s", name, got)
		}
	}
}
