// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"strings"
	"testing"
)

// A schema a release can carry and the planner profile (inputschema) cannot: it has $ref, $defs and oneOf.
const argSchema = `{"type":"object","required":["city"],"properties":{
 "city":{"$ref":"#/$defs/city"},"days":{"oneOf":[{"type":"integer"},{"type":"string"}]}},
 "$defs":{"city":{"type":"string","format":"x-city"}}}`

func TestArgumentRefusalSendsEveryObjectAndTheMCPServerJudgesIt(t *testing.T) {
	const secret = "secret-value-77"
	for name, args := range map[string]string{
		"valid":                    `{"city":"Rome","days":2}`,
		"a missing required field": `{"days":2}`,
		"a wrong type":             `{"city":"` + secret + `","days":[1]}`,
		"an unknown field":         `{"city":"a","zip":1}`,
		"the empty object":         `{}`,
		"null":                     `null`,
		"empty arguments":          ``,
	} {
		got, err := argumentRefusal(json.RawMessage(argSchema), json.RawMessage(args))
		if err != nil || got != "" {
			t.Errorf("%s: text %q, err %v, want the call sent", name, got, err)
		}
	}
}

func TestArgumentRefusalRefusesWhatCheckArgumentsRefusesWithoutAValue(t *testing.T) {
	const secret = "secret-value-77"
	deep := strings.Repeat(`{"a":`, 70) + `"` + secret + `"` + strings.Repeat(`}`, 70)
	for name, c := range map[string]struct{ args, want string }{
		"an array":             {`["` + secret + `"]`, "not a JSON object"},
		"a string":             {`"` + secret + `"`, "not a JSON object"},
		"a number":             {`7`, "not a JSON object"},
		"broken JSON":          {`{"a":"` + secret, "not a JSON object"},
		"more than 64 KiB":     {`{"a":"` + strings.Repeat("x", 64*1024) + secret + `"}`, "larger than 65536 bytes"},
		"nested over 64 level": {deep, "nested deeper than 64 levels"},
	} {
		got, err := argumentRefusal(json.RawMessage(argSchema), json.RawMessage(c.args))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if !strings.HasPrefix(got, "the arguments are not valid: ") || !strings.Contains(got, c.want) {
			t.Errorf("%s: text %q, want the arguments refused as %q", name, got, c.want)
		}
		if strings.Contains(got, secret) || len(got) > 200 {
			t.Errorf("%s: the text holds an argument value or is unbounded: %q", name, got)
		}
	}
}

func TestArgumentRefusalFailsClosedOnASchemaItCannotUse(t *testing.T) {
	for name, schema := range map[string]string{
		"no schema":        ``,
		"not json":         `{"type":`,
		"not an object":    `[1]`,
		"root not object":  `{"type":"string"}`,
		"a recursive $ref": `{"type":"object","properties":{"self":{"$ref":"#"}}}`,
		"a remote $ref":    `{"type":"object","properties":{"a":{"$ref":"https://example.com/s"}}}`,
	} {
		if text, err := argumentRefusal(json.RawMessage(schema), json.RawMessage(`{}`)); err == nil {
			t.Errorf("%s: no error, text %q", name, text)
		}
	}
}
