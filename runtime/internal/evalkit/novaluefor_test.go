// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evalkit_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/internal/evalkit"
)

type saysValues string

func (s saysValues) Infer(context.Context, interaction.Request) (json.RawMessage, error) {
	return json.RawMessage(`{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"ANSWER_INPUT","values":` + string(s) + `}]}`), nil
}

// A case may name fields the turn says nothing about: any content for one of them, a value, a day or a time, is a wrong value.
func TestAFieldThatMustGetNothing(t *testing.T) {
	date := `{"field":"date","value":"","day":{"weekday":"friday"}}`
	open := []interaction.OpenField{{Field: "date", Format: "date"}, {Field: "time"}}
	for name, tc := range map[string]struct {
		values string
		ok     bool
	}{
		"no entry":       {`[` + date + `]`, true},
		"an empty entry": {`[` + date + `,{"field":"time","value":"","day":{},"time":""}]`, true},
		"a value":        {`[` + date + `,{"field":"time","value":"00:00"}]`, false},
		"a time":         {`[` + date + `,{"field":"time","value":"","time":"00:00"}]`, false},
		"a day":          {`[` + date + `,{"field":"time","value":"","day":{"in_days":0}}]`, false},
	} {
		cases := []evalkit.Case{{ID: "c", Say: "on Friday", Want: evalkit.Answer, OpenFields: open, NoValueFor: []string{"time"}}}
		got := evalkit.RunInterpreter(context.Background(), saysValues(tc.values), cases, evalkit.Options{K: 1}).Cases[0].Runs[0].Got
		if (got == evalkit.Answer) != tc.ok {
			t.Errorf("%s: got %s", name, got)
		}
	}
}

func TestACaseCannotWantSomethingForAFieldThatMustGetNothing(t *testing.T) {
	for name, member := range map[string]string{
		"wantValues": `"wantValues":{"time":"18:30"}`,
		"wantWhen":   `"wantWhen":{"time":{"time":"18:30"}}`,
	} {
		raw := `{"version":1,"cases":[{"id":"a","say":"x","want":"answer","noValueFor":["time"],` + member + `}]}`
		if _, err := evalkit.DecodeCases([]byte(raw)); err == nil || !strings.Contains(err.Error(), "noValueFor") {
			t.Errorf("%s: %v", name, err)
		}
	}
	raw := `{"version":1,"cases":[{"id":"a","say":"x","want":"answer","noValueFor":["time"],"wantValues":{"date":"x"}}]}`
	if _, err := evalkit.DecodeCases([]byte(raw)); err != nil {
		t.Errorf("another field: %v", err)
	}
}
