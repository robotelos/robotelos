// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcptools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// A persisted call without an effective revision is refused by the provider with a clear error that names no
// URL, and nothing is sent.
func TestACallWithoutARevisionIsRefusedClearly(t *testing.T) {
	w := newWorld(t)
	var in steps.ToolInput
	if err := json.Unmarshal(input(t, "echo", `{"message":"hi"}`), &in); err != nil {
		t.Fatal(err)
	}
	in.EffectiveRevision = ""
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	_, err = w.provider.Invoke(context.Background(), call(raw))
	if err == nil || !strings.Contains(err.Error(), "effective revision") {
		t.Fatalf("err = %v, want a refusal that names the missing effective revision", err)
	}
	if strings.Contains(err.Error(), "/mcp") || strings.Contains(err.Error(), "127.0.0.1") {
		t.Errorf("the refusal names the server: %v", err)
	}
	if n := w.count("echo"); n != 0 {
		t.Fatalf("echo was called %d times, want never", n)
	}
}
