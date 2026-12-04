// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package steps

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestKeys(t *testing.T) {
	for got, want := range map[string]string{ModelKey(10): "m10", ToolKey(2, 0): "m2/t0", SayKey(3): "r/say/m3"} {
		if got != want {
			t.Errorf("key = %q, want %q", got, want)
		}
	}
}

func TestParseModelKey(t *testing.T) {
	if k, ok := ParseModelKey("m12"); !ok || k != 12 {
		t.Errorf("ParseModelKey(m12) = %d, %v", k, ok)
	}
	for _, key := range []string{"", "m", "m0", "m-1", "m+1", "m01", "m1/t0", "x1", "r/say/m1"} {
		if k, ok := ParseModelKey(key); ok {
			t.Errorf("ParseModelKey(%q) = %d, true", key, k)
		}
	}
}

func TestDecodeToolInputRefusesOtherFields(t *testing.T) {
	good := `{"tool":{"kind":"mcp","name":"add"},"read_only":true,"timeout_ms":5,"arguments":{"a":1},"call_id":"c"}`
	in, err := DecodeToolInput([]byte(good))
	if err != nil || in.Tool.Kind != ToolKindMCP || in.Tool.Name != "add" || in.TimeoutMS != 5 || string(in.Arguments) != `{"a":1}` {
		t.Fatalf("decode = %+v, %v", in, err)
	}
	for name, raw := range map[string]string{
		"binding": strings.Replace(good, `"tool":`, `"binding":`, 1),
		"type":    strings.Replace(good, `"kind":`, `"type":`, 1),
		"tool":    strings.Replace(good, `"name":`, `"tool":`, 1),
		"extra":   good[:len(good)-1] + `,"deadline":1}`,
		"trailer": good + `{}`,
		"broken":  `{`,
	} {
		if _, err := DecodeToolInput([]byte(raw)); err == nil {
			t.Errorf("%s: input %s was accepted", name, raw)
		}
	}
}

func TestToolOutputKeepsTheShapeOfAToolResult(t *testing.T) {
	for want, out := range map[string]ToolOutput{
		`{"text":"hello"}`:                     {Text: "hello"},
		`{"is_error":true,"text":"it failed"}`: {IsError: true, Text: "it failed"},
	} {
		got, err := json.Marshal(out)
		if err != nil || string(got) != want {
			t.Errorf("marshal %+v = %s, %v; want %s", out, got, err, want)
		}
	}
}

func TestParseToolKey(t *testing.T) {
	if k, i, ok := ParseToolKey(ToolKey(12, 3)); !ok || k != 12 || i != 3 {
		t.Errorf("ParseToolKey(m12/t3) = %d, %d, %v", k, i, ok)
	}
	for _, key := range []string{"", "m1", "m0/t0", "m1/t", "m1/t-1", "m1/t01", "m01/t0", "m1/x0", "r/say/m1", "m1/t0/t1", "x1/t0"} {
		if k, i, ok := ParseToolKey(key); ok {
			t.Errorf("ParseToolKey(%q) = %d, %d, true", key, k, i)
		}
	}
}
