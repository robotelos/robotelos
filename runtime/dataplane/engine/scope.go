// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import "fmt"

// scope is the open work a person's words in a conversation can be about (ADR 0065 decision 4): the work of the conversation, as
// before, and the work of the person's owner in every other conversation of the same agent, so that a goal set on the phone is found
// from the app. Without an owner (a turn of no verified principal) it is the conversation's work only.
type scope struct {
	account, conversation string
	owner                 Owner
}

// runs is the condition that a run of alias is in the scope, with its parameters numbered from n, and those parameters. The owner of a
// run whose environment was not filled yet matches any environment: one engine serves one environment (FillOwners). So does an owner
// whose agent states no environment, as an installation that names none: its engine filled no environment either, or one this agent
// cannot know.
func (s scope) runs(alias string, n int) (string, []any) {
	principal, agent, env := "", "", ""
	if s.owner.Principal != "" && s.owner.Agent != "" {
		principal, agent, env = s.owner.Principal, s.owner.Agent, s.owner.Environment
	}
	return fmt.Sprintf(`(%[1]s.conversation_id = $%[2]d OR ($%[3]d <> '' AND %[1]s.account_id = $%[6]d AND %[1]s.owner_principal = $%[3]d
		AND %[1]s.owner_agent = $%[4]d AND ($%[5]d = '' OR COALESCE(%[1]s.owner_environment, $%[5]d) = $%[5]d)))`, alias, n, n+1, n+2, n+3, n+4),
		[]any{s.conversation, principal, agent, env, s.account}
}
