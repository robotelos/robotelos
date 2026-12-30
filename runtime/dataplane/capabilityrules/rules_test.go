// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package capabilityrules

import (
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

func TestDecide(t *testing.T) {
	write := taskplanner.Question{Account: "acct", Principal: "ada", Capability: "table.book", Class: taskplanner.KindAction}
	read := taskplanner.Question{Account: "acct", Principal: "ada", Capability: "weather.read", Class: taskplanner.KindQuery}
	tool := taskplanner.Question{Account: "acct", Principal: "ada", Capability: "busy.read", Class: taskplanner.KindQuery, Server: "srv", Tool: "busy"}
	react := taskplanner.Question{Account: "acct", Principal: "ada", Capability: "mcp"}
	nobody := write
	nobody.Principal = ""
	all := Rule{ID: "all"}
	for name, c := range map[string]struct {
		rules  []Rule
		q      taskplanner.Question
		id     string
		admits bool
	}{
		"no rules, compiled in":                {nil, write, RuleDefaultCompiled, true},
		"no rules, a tool":                     {nil, tool, RuleDefaultTool, false},
		"rules and none matches":               {[]Rule{{ID: "r", Class: taskplanner.KindQuery}}, write, RuleNoMatch, false},
		"the class admits a read":              {[]Rule{{ID: "r", Class: taskplanner.KindQuery}}, read, "r", true},
		"another person":                       {[]Rule{{ID: "bob", Principal: "bob"}}, write, RuleNoMatch, false},
		"nobody is no person of a rule":        {[]Rule{{ID: "ada", Principal: "ada"}}, nobody, RuleNoMatch, false},
		"a refusal wins over a narrower yes":   {[]Rule{{ID: "yes", Principal: "ada", Capability: "table.book"}, {ID: "no", Deny: true}}, write, "no", false},
		"a refusal of another person is not":   {[]Rule{all, {ID: "no", Deny: true, Principal: "bob"}}, write, "all", true},
		"the narrowest is named":               {[]Rule{all, {ID: "z", Principal: "ada", Capability: "table.book"}, {ID: "b", Principal: "ada"}}, write, "z", true},
		"equal ones by id":                     {[]Rule{{ID: "b", Principal: "ada"}, {ID: "a", Capability: "table.book"}}, write, "a", true},
		"a yes for all is none for a tool":     {[]Rule{all}, tool, RuleNoMatch, false},
		"a yes for its capability is none":     {[]Rule{{ID: "r", Capability: "busy.read"}}, tool, RuleNoMatch, false},
		"a yes for its server is none":         {[]Rule{{ID: "r", Server: "srv"}}, tool, RuleNoMatch, false},
		"a yes that names the tool":            {[]Rule{{ID: "r", Server: "srv", Tool: "busy"}}, tool, "r", true},
		"a refusal for all is one for a tool":  {[]Rule{{ID: "r", Server: "srv", Tool: "busy"}, {ID: "no", Deny: true}}, tool, "no", false},
		"a yes for all is none for react":      {[]Rule{all}, react, RuleNoMatch, false},
		"a yes that names react":               {[]Rule{{ID: "r", Capability: "mcp"}}, react, "r", true},
		"a rule for a tool is none without it": {[]Rule{{ID: "r", Server: "srv", Tool: "busy"}}, read, RuleNoMatch, false},
	} {
		t.Run(name, func(t *testing.T) {
			if id, admits := Decide(c.rules, c.q); id != c.id || admits != c.admits {
				t.Errorf("Decide = %s, %v; want %s, %v", id, admits, c.id, c.admits)
			}
		})
	}
}

func TestAQuestionThatNamesTooLittleIsRefused(t *testing.T) {
	for _, q := range []taskplanner.Question{
		{Capability: "table.book"}, {Account: "acct"}, {Account: "acct", Capability: "c", Server: "srv"}, {Account: "acct", Capability: "c", Tool: "t"},
	} {
		if _, err := New(nil).Authorize(t.Context(), q); err == nil {
			t.Errorf("%+v was admitted", q)
		}
	}
}
