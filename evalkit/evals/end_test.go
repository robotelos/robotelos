// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals

import (
	"strings"
	"testing"
)

const (
	userBlock = `"user":{"mode":"model"}`
	effect    = `"expected_effects":[{"capability":"restaurant.reserve","count":1}]`
)

func TestASpecMayEndOnItsGoal(t *testing.T) {
	for name, rest := range map[string]string{
		"effect with a count": `"end":"on_goal",` + effect + `,` + userBlock + `,` + shortStop,
		"effect with a min":   `"end":"on_goal","expected_effects":[{"capability":"c","min":2}],` + userBlock + `,` + shortStop,
		"state check only":    `"end":"on_goal","success_criteria":[{"kind":"state_equals","key":"goals","value":"1"}],` + userBlock + `,` + shortStop,
		"end absent":          effect + `,` + userBlock + `,` + shortStop,
		"end empty":           `"end":"",` + userBlock + `,` + shortStop,
	} {
		raw := userSpec(rest)
		if name == "state check only" {
			raw = strings.Replace(userSpecHead, `"success_criteria":[{"kind":"agent_messages_at_least","n":1}]`, `"success_criteria":[{"kind":"state_equals","key":"goals","value":"1"}]`, 1) + "," +
				`"end":"on_goal",` + userBlock + `,` + shortStop + "}"
		}
		if _, err := Decode([]byte(raw)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAnEndThatCannotBeMetIsRefusedWithAReason(t *testing.T) {
	optional := `{"kind":"state_equals","key":"goals","value":"1","required":false}`
	for name, c := range map[string]struct{ rest, want string }{
		"unknown value":          {`"end":"always",` + effect + `,` + userBlock + `,` + shortStop, `"end"`},
		"no user block":          {`"end":"on_goal",` + effect + `,` + shortStop, "user block"},
		"no goal at all":         {`"end":"on_goal",` + userBlock + `,` + shortStop, "expected effect"},
		"only a zero effect":     {`"end":"on_goal","expected_effects":[{"capability":"c"}],` + userBlock + `,` + shortStop, "expected effect"},
		"only a max effect":      {`"end":"on_goal","expected_effects":[{"capability":"c","max":1}],` + userBlock + `,` + shortStop, "expected effect"},
		"only a draft":           {`"end":"on_goal","expected_agent_drafts":[{"account_id":"a","name":"n","count":1}],` + userBlock + `,` + shortStop, "expected effect"},
		"only an optional state": {`"end":"on_goal","success_criteria":[` + optional + `],` + userBlock + `,` + shortStop, "expected effect"},
	} {
		raw := userSpec(c.rest)
		if strings.Contains(c.rest, "success_criteria") {
			raw = strings.Replace(userSpecHead, `"success_criteria":[{"kind":"agent_messages_at_least","n":1}]`, `"success_criteria":[`+optional+`]`, 1) + "," +
				`"end":"on_goal",` + userBlock + `,` + shortStop + "}"
		}
		_, err := Decode([]byte(raw))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want a reason with %q", name, err, c.want)
		}
	}
}
