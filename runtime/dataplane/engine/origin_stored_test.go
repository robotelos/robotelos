// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"testing"
)

// The request of a run is stored, and queries, an index and requests from before read the principal under this name.
func TestAStoredOriginKeepsTheNameOfItsPrincipal(t *testing.T) {
	const stored = `{"Channel":"websocket","CallerClass":"","Labels":null,"Subject":"par_ada","Via":"direct"}`
	raw, err := json.Marshal(Origin{Channel: "websocket", Principal: "par_ada", Via: "direct"})
	if err != nil || string(raw) != stored {
		t.Fatalf("an origin is stored as %s, %v; want %s", raw, err, stored)
	}
	var back Origin
	if err := json.Unmarshal([]byte(stored), &back); err != nil || back.Principal != "par_ada" {
		t.Fatalf("read back %+v, %v", back, err)
	}
}
