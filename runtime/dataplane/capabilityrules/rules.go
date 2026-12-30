// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package capabilityrules answers the policy question of the engine from the rules of an account: which person may use which
// capability (robotelos/robotelos#945, ADR 0035 decisions 10 and 11). The rules are rows of the data database, so the engine asks no
// other service. There is no policy language: a rule names what it is for, and what it leaves empty it does not restrict.
package capabilityrules

import (
	"cmp"
	"slices"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// The ids of the answers that no rule of the account gave. They hold a colon, which the id of a stored rule cannot.
const (
	// RuleDefaultCompiled admits a capability that compiled-in code carries out while the account has no rules.
	RuleDefaultCompiled = "default:compiled-in"
	// RuleDefaultTool refuses a capability that a tool of a server carries out while the account has no rules.
	RuleDefaultTool = "default:tool"
	// RuleNoMatch refuses what no rule of an account with rules admits.
	RuleNoMatch = "none:no-match"
)

// Rule is one rule of an account. An empty field does not restrict it.
type Rule struct {
	ID        string
	Deny      bool
	Principal string
	// Capability is the id of a capability, or the key of the ReAct strategy.
	Capability string
	// Class is taskplanner.KindQuery or taskplanner.KindAction.
	Class  string
	Server string
	Tool   string
}

// covers says whether the rule speaks about the question.
func (r Rule) covers(q taskplanner.Question) bool {
	for _, f := range [][2]string{{r.Principal, q.Principal}, {r.Capability, q.Capability}, {r.Class, q.Class}, {r.Server, q.Server}, {r.Tool, q.Tool}} {
		if f[0] != "" && f[0] != f[1] {
			return false
		}
	}
	// What a tool of a server carries out is admitted only by a rule that names both: a rule that was written for the capability says
	// nothing about the servers that may carry it out later. A refusal needs no such care.
	// The key of the ReAct strategy has no class and stands for every tool of an agent, so a rule for everything does not admit it either.
	switch {
	case r.Deny:
		return true
	case q.Tool != "":
		return r.Server != "" && r.Tool != ""
	case q.Class == "":
		return r.Capability != ""
	}
	return true
}

// narrow is how many fields restrict the rule.
func (r Rule) narrow() int {
	n := 0
	for _, f := range []string{r.Principal, r.Capability, r.Class, r.Server, r.Tool} {
		if f != "" {
			n++
		}
	}
	return n
}

// Decide is the id of the rule that answers the question and whether it admits. Without a rule the default answers: an account with a
// policy is never judged by it (Policy). A rule that refuses wins over every rule that admits,
// however narrow, and without a rule for the question an account with rules refuses. Of several rules with the same answer the
// narrowest is named, then the first by id, so the same rules always give the same name.
func Decide(rules []Rule, q taskplanner.Question) (id string, admits bool) {
	if len(rules) == 0 {
		if q.Tool != "" {
			return RuleDefaultTool, false
		}
		return RuleDefaultCompiled, true
	}
	var found []Rule
	for _, r := range rules {
		if r.covers(q) {
			found = append(found, r)
		}
	}
	if len(found) == 0 {
		return RuleNoMatch, false
	}
	first := slices.MinFunc(found, func(a, b Rule) int {
		if a.Deny != b.Deny {
			if a.Deny {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(b.narrow(), a.narrow()), cmp.Compare(a.ID, b.ID))
	})
	return first.ID, !first.Deny
}
