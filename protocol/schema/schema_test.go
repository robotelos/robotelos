// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package schema

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// committed is the schema file that clients use. It must match Generate.
const committed = "robotelos-protocol-v1.schema.json"

// TestCommittedSchemaIsCurrent fails when the Go wire types changed without
// regenerating the schema. Run: go run ./protocol/cmd/protocol-schema
func TestCommittedSchemaIsCurrent(t *testing.T) {
	want, err := Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(".", committed))
	if err != nil {
		t.Fatalf("read committed schema: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s is out of date with protocol/wire.go and protocol/obligation.go; run: go run ./protocol/cmd/protocol-schema", committed)
	}
}

// TestSchemaIsValidJSON checks the document parses and names the schema draft.
func TestSchemaIsValidJSON(t *testing.T) {
	b, err := Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatalf("schema is not JSON: %v", err)
	}
	if doc["$schema"] != "https://json-schema.org/draft/2020-12/schema" {
		t.Fatalf("unexpected $schema: %v", doc["$schema"])
	}
}

// TestEventAndCommandMappings checks that every event and command type that the
// protocol defines is mapped to a content schema.
func TestEventAndCommandMappings(t *testing.T) {
	b, err := Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	var doc struct {
		Defs map[string]map[string]any `json:"$defs"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ def, key string }{
		{"Event", "x-robotelos-content-by-type"},
		{"Command", "x-robotelos-content-by-type"},
		{"Command", "x-robotelos-target-by-type"},
	} {
		if _, ok := doc.Defs[c.def][c.key]; !ok {
			t.Errorf("$defs.%s lacks %s", c.def, c.key)
		}
	}
}

// TestRequestTraceIsOptionalAndMayCarryBaggage checks the trace member of a request: a
// baggage-only trace is valid, so traceparent is not required.
func TestRequestTraceIsOptionalAndMayCarryBaggage(t *testing.T) {
	b, err := Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	var doc struct {
		Defs map[string]struct {
			Properties map[string]struct {
				Properties map[string]any `json:"properties"`
				Required   []string       `json:"required"`
			} `json:"properties"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	tr := doc.Defs["Request"].Properties["trace"]
	for _, k := range []string{"traceparent", "tracestate", "baggage"} {
		if _, ok := tr.Properties[k]; !ok {
			t.Errorf("trace lacks %q", k)
		}
	}
	if len(tr.Required) != 0 {
		t.Errorf("trace requires %v, want nothing", tr.Required)
	}
}

// The fields of approvals by voice (ADR 0038 M14) are in the schema: the flag on an agent message, and
// spoke_before_end on the heard marker. A person's submit_message has no such flag.
func TestSchemaHasTheApprovalFlagAndSpokeBeforeEnd(t *testing.T) {
	b, err := Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	var doc struct {
		Defs map[string]struct {
			Properties map[string]any `json:"properties"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	if _, ok := doc.Defs["MessageContent"].Properties["asks_approval"]; !ok {
		t.Error("MessageContent has no asks_approval")
	}
	if _, ok := doc.Defs["SubmitMessageContent"].Properties["asks_approval"]; ok {
		t.Error("SubmitMessageContent must not have asks_approval")
	}
	if _, ok := doc.Defs["HeardContent"].Properties["spoke_before_end"]; !ok {
		t.Error("HeardContent has no spoke_before_end")
	}
}

// spoke_before_end is a closed enum in the schema, as the server checks it.
func TestSpokeBeforeEndIsAClosedEnum(t *testing.T) {
	b, err := Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	var doc struct {
		Defs map[string]struct {
			Properties map[string]struct {
				Enum []string `json:"enum"`
			} `json:"properties"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	got := doc.Defs["HeardContent"].Properties["spoke_before_end"].Enum
	if want := []string{"yes", "no", "unknown"}; !slices.Equal(got, want) {
		t.Errorf("spoke_before_end enum %q, want %q", got, want)
	}
}

// setEnum refuses a definition or property that is not there instead of writing an enum nobody reads.
func TestSetEnumNeedsTheProperty(t *testing.T) {
	defs := map[string]any{"Known": map[string]any{"properties": map[string]any{"field": map[string]any{"type": "string"}}}}
	for _, c := range []struct{ name, field string }{{"Known", "other"}, {"Unknown", "field"}} {
		if err := setEnum(defs, c.name, c.field, "a"); err == nil {
			t.Errorf("setEnum(%s, %s) = nil, want an error", c.name, c.field)
		}
	}
	if err := setEnum(defs, "Known", "field", "a", "b"); err != nil {
		t.Fatalf("setEnum: %v", err)
	}
	if got := defs["Known"].(map[string]any)["properties"].(map[string]any)["field"].(map[string]any)["enum"]; !slices.Equal(got.([]any), []any{"a", "b"}) {
		t.Errorf("enum %v", got)
	}
}

// The keys of guessed values an agent message asks to confirm (issue #522, part 3a) are in the schema as a list of strings on an
// agent message. A person's submit_message has no such field.
func TestSchemaHasTheConfirmationKeys(t *testing.T) {
	b, err := Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	var doc struct {
		Defs map[string]struct {
			Properties map[string]struct {
				Type  any `json:"type"`
				Items struct {
					Type any `json:"type"`
				} `json:"items"`
			} `json:"properties"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	p, ok := doc.Defs["MessageContent"].Properties["asks_confirmation"]
	if !ok {
		t.Fatal("MessageContent has no asks_confirmation")
	}
	if p.Items.Type != "string" {
		t.Errorf("asks_confirmation items are %v, want string", p.Items.Type)
	}
	if _, ok := doc.Defs["SubmitMessageContent"].Properties["asks_confirmation"]; ok {
		t.Error("SubmitMessageContent must not have asks_confirmation")
	}
}
