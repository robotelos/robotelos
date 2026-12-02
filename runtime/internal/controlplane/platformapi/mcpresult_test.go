// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi

import (
	"encoding/json"
	"testing"
)

// structOf leaves out the whole result of a tool call when one value in it cannot be converted, text included. These
// are the values the MCP client puts into the result of an attempt.
func TestTheResultOfAToolCallIsNotLostInTheAnswer(t *testing.T) {
	for name, structured := range map[string]any{
		"no structured value": nil,
		"numbers":             map[string]any{"sum": json.Number("5"), "list": []any{json.Number("1.5")}},
	} {
		got := structOf(map[string]any{"text": "kept", "structured": structured})
		if got == nil {
			t.Fatalf("%s: the result was lost", name)
		}
		if text := got.GetFields()["text"].GetStringValue(); text != "kept" {
			t.Errorf("%s: text = %q", name, text)
		}
		if name == "numbers" {
			fields := got.GetFields()["structured"].GetStructValue().GetFields()
			if sum, list := fields["sum"].GetNumberValue(), fields["list"].GetListValue().GetValues(); sum != 5 || len(list) != 1 || list[0].GetNumberValue() != 1.5 {
				t.Errorf("%s: structured = %v", name, fields)
			}
		}
	}
}
