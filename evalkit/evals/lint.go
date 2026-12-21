// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals

import "strings"

// LintIssue is one way a scenario cannot fail a silent agent.
type LintIssue struct{ SpecID, Profile, Code, Detail string }

// CodeNoPositiveCheck says a profile of a spec has nothing that a silent agent would fail. It does
// not say more: an agent that keeps saying "I cannot" still passes a spec whose only positive check
// is an agent_said on a word such a reply contains (see the hollow pairs in spec_lint_test.go).
const CodeNoPositiveCheck = "no_positive_check"

// Positive reports whether the criterion asserts something the agent must have done, so that a
// silent agent fails it. An agent_said is positive only in that sense: a fallback reply may contain
// the word. "Never said" checks, message counts, language, no-widget and entities_heard (it judges what the recognizer heard) are passed
// by a silent agent. A state_equals with a non-zero value is a floor, not a guarantee: goals=1 also
// holds for an agent that started a goal and then failed. A zero or empty value means an absence.
func (c Criterion) Positive() bool {
	switch c.Kind {
	case CritAgentSaid:
		return c.Value != ""
	case CritAgentSaidTimes:
		return c.Value != "" && c.N >= 1
	case CritAgentSaidAfterMS:
		return c.Value != ""
	case CritStateEquals:
		return c.Value != "" && c.Value != "0"
	case CritSurfaceShown, CritObligationAnswered:
		return true
	case CritObligationOpen:
		return c.N >= 1
	case CritAnswersRecorded:
		return c.N > 0
	default:
		return false
	}
}

// Lint reports what is wrong with the spec as a test, not as a format. It is not part of Validate:
// loading a spec must not break. A profile (scripted, live) needs a required criterion that applies
// to it and is positive, an expected effect with a count, an expected agent draft, or a required
// branch that waits for the agent to raise an obligation or to say something or for a state of the system to be reached. A required branch
// whose condition is only a message count is not positive: a chatty agent fires it.
func Lint(s Spec) []LintIssue {
	var out []LintIssue
	for _, profile := range []string{ProfileScripted, ProfileLive} {
		if hasPositiveCheck(s, profile) {
			continue
		}
		detail := "no required criterion for this profile asserts something the agent must have done, and there is no expected effect, expected agent draft or required branch on what the agent raises or says: a silent agent passes"
		if s.User != nil { // a spec with a user has no branches to require
			detail = "no required criterion for this profile asserts something the agent must have done, and there is no expected effect or expected agent draft: a silent agent passes"
		}
		out = append(out, LintIssue{SpecID: s.ID, Profile: profile, Code: CodeNoPositiveCheck, Detail: detail})
	}
	return out
}

// provesWork says whether the state is one that only the work of the agent brings about: a question asked of the person, an approval asked,
// a goal achieved. A count such as runs or commands is reached when the system merely receives the message, so a silent agent reaches it.
func (c *StateCondition) provesWork() bool {
	return c != nil && (strings.HasPrefix(c.Key, "waits_input_") || strings.HasPrefix(c.Key, "waits_approval_") || c.Key == "goals_achieved")
}

func hasPositiveCheck(s Spec, profile string) bool {
	for _, c := range s.Success {
		if c.IsRequired() && c.AppliesTo(profile) && c.Positive() {
			return true
		}
	}
	for _, e := range s.ExpectedEffects {
		if e.Count > 0 || (e.Min != nil && *e.Min > 0) {
			return true
		}
	}
	if len(s.ExpectedAgentDrafts) > 0 {
		return true
	}
	for _, b := range s.Branches {
		if b.Required && (b.When.AgentRaised != "" || b.When.AgentSaidContains != "" || b.When.State.provesWork()) {
			return true
		}
	}
	return false
}
