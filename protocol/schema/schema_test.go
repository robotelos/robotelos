// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package schema

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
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
