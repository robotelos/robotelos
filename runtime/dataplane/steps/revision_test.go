// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package steps

import (
	"encoding/json"
	"strings"
	"testing"
)

// A persisted tool input may carry the effective revision its call was made under (ADR 0049); the strict decoder reads
// it. An input without one is written without the key, so an engine of before the field still reads it.
func TestToolInputToleratesTheEffectiveRevision(t *testing.T) {
	raw := `{"tool":{"name":"x"},"read_only":true,"timeout_ms":1,"agent_id":"a","release_digest":"d","arguments":{},"call_id":"c","effective_revision":"sha256:ab"}`
	in, err := DecodeToolInput([]byte(raw))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if in.EffectiveRevision != "sha256:ab" {
		t.Fatalf("revision = %q, want it read", in.EffectiveRevision)
	}
	in.EffectiveRevision = ""
	out, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "effective_revision") {
		t.Fatalf("an input without a revision writes the key: %s", out)
	}
	if _, err := DecodeToolInput([]byte(`{"tool":{"name":"x"},"unknown":1}`)); err == nil {
		t.Fatal("another unknown field is accepted")
	}
}
