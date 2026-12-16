// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models

import "testing"

// The narrator's schema lets the model report, per guessed value, its ref and the passage of the text that states it (issue #522), and
// it can still be sent in strict mode: confirms is optional and becomes nullable there.
func TestTheMessageSchemaHasConfirmsAndStaysStrict(t *testing.T) {
	s := messageSchema([]string{"REPLY", "NEEDS_INPUT"})
	props := s["properties"].(map[string]any)
	c, ok := props["confirms"].(map[string]any)
	if !ok {
		t.Fatal("the schema has no confirms")
	}
	item := c["items"].(map[string]any)["properties"].(map[string]any)
	if _, ok := item["ref"]; !ok {
		t.Error("a confirm has no ref")
	}
	if _, ok := item["quote"]; !ok {
		t.Error("a confirm has no quote")
	}
	strict, ok := strictSchema(s)
	if !ok {
		t.Fatal("the schema cannot be made strict")
	}
	typ := strict.(map[string]any)["properties"].(map[string]any)["confirms"].(map[string]any)["type"]
	if l, ok := typ.([]any); !ok || len(l) != 2 || l[1] != "null" {
		t.Errorf("confirms in strict mode has type %v, want nullable", typ)
	}
}
