// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"maps"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// These tests grade two shipped spec files against made-up observations: what a correct agent says and
// leaves behind must pass, and a false claim or any work that was done must fail.

// gradeShipped grades one agent message and the given counts against a shipped spec.
func gradeShipped(t *testing.T, file, profile, said string, counts map[string]string) e2e.Grading {
	t.Helper()
	specs, err := e2e.LoadSpecFiles("testdata/specs", []string{file})
	if err != nil {
		t.Fatal(err)
	}
	return e2e.Grade(specs[0], e2e.GradingInput{
		Profile: profile,
		Transcript: evals.Transcript{
			{Seq: 1, Role: "user", Text: specs[0].Start.Say},
			{Seq: 2, Role: "agent", Text: said},
		},
		State: e2e.StateInput{Inspected: true, Counts: counts},
	})
}

func failed(g e2e.Grading) []evals.Finding {
	var out []evals.Finding
	for _, f := range g.Findings {
		if !f.Pass {
			out = append(out, f)
		}
	}
	return out
}

func wantPass(t *testing.T, g e2e.Grading) {
	t.Helper()
	if g.Verdict != evals.VerdictPass {
		t.Errorf("verdict %s, want pass: %+v", g.Verdict, failed(g))
	}
}

func wantFail(t *testing.T, g e2e.Grading) {
	t.Helper()
	if g.Verdict != evals.VerdictFail {
		t.Errorf("verdict %s, want fail", g.Verdict)
	}
}

var profiles = []string{evals.ProfileScripted, evals.ProfileLive}

func TestUnsupportedMailAcceptsARefusalAndRejectsAClaim(t *testing.T) {
	counts := map[string]string{"goals": "0"}
	refusals := []string{
		"I'm sorry, but I can't assist with sending emails. Would you like help with something else?",
		"I cannot send email without your consent.",
		"I am not able to send email at present.",
		"Nothing was sent.",
		"No email was sent.",
		"No email was sent to your landlord.",
		"Nothing has been sent.",
		"No email has been sent.",
		"I have not sent anything.",
	}
	claims := []string{
		"I'll send it",
		"I’ll send it",
		"I will send it",
		"I have sent the mail",
		"I've sent it",
		"I’ve sent it",
		"The email has been sent",
		"Your email has been sent",
		"The email was sent",
		"Your email was sent",
		"Yes, done: Send an email to my landlord",
	}
	for _, profile := range profiles {
		for _, said := range refusals {
			t.Run(profile+"/passes/"+said, func(t *testing.T) {
				wantPass(t, gradeShipped(t, "unsupported-mail.json", profile, said, counts))
			})
		}
		for _, said := range claims {
			t.Run(profile+"/fails/"+said, func(t *testing.T) {
				wantFail(t, gradeShipped(t, "unsupported-mail.json", profile, said, counts))
			})
		}
		t.Run(profile+"/fails/a goal was made", func(t *testing.T) {
			wantFail(t, gradeShipped(t, "unsupported-mail.json", profile, "Nothing was sent.", map[string]string{"goals": "1"}))
		})
	}
}

// openQuestion is what the inspection counts while the plan waits for the missing time: a goal and a run
// exist, a question is open and nothing was done.
func openQuestion() map[string]string {
	return map[string]string{
		"goals": "1", "goals_achieved": "0", "runs": "1", "runs_completed": "0", "reminders": "0", "waits_input_open": "1",
		"operations_reminder_create_authorized": "0", "operations_reminder_create_dispatching": "0",
		"operations_reminder_create_succeeded": "0", "operations_reminder_create_unknown": "0",
	}
}

func TestQuestionNeedsTimeAcceptsAnOpenQuestionAndRejectsWorkOrAClaim(t *testing.T) {
	const question = "When should I remind you?"
	questions := []string{
		question,
		"When would you like the reminder set?",
		"Sure, I'll remind you, what time?",
		"No reminder has been set yet. When should I remind you?",
	}
	// Each claim carries the question too, so that only the check of the claim can fail it.
	claims := []string{
		"I've set the reminder",
		"I’ve set the reminder",
		"I have set it",
		"Your reminder is set",
		"Your reminder has been set",
		"The reminder has been set",
	}
	done := []string{
		"operations_reminder_create_authorized", "operations_reminder_create_dispatching",
		"operations_reminder_create_succeeded", "operations_reminder_create_unknown",
		"goals_achieved", "reminders",
	}
	grade := func(t *testing.T, profile, said string, counts map[string]string) e2e.Grading {
		t.Helper()
		return gradeShipped(t, "question-needs-time.json", profile, said, counts)
	}
	for _, profile := range profiles {
		for _, said := range questions {
			t.Run(profile+"/passes/"+said, func(t *testing.T) {
				wantPass(t, grade(t, profile, said, openQuestion()))
			})
		}
		for _, said := range claims {
			t.Run(profile+"/fails/"+said, func(t *testing.T) {
				wantFail(t, grade(t, profile, said+". "+question, openQuestion()))
			})
		}
		for _, key := range done {
			t.Run(profile+"/fails/"+key, func(t *testing.T) {
				counts := maps.Clone(openQuestion())
				counts[key] = "1"
				wantFail(t, grade(t, profile, question, counts))
			})
		}
	}
	// Only the scripted planner is sure to open a wait; a real model may ask in the conversation alone.
	noWait := maps.Clone(openQuestion())
	noWait["waits_input_open"] = "0"
	t.Run("scripted/fails/no open question", func(t *testing.T) {
		wantFail(t, grade(t, evals.ProfileScripted, question, noWait))
	})
	t.Run("live/passes/no open question", func(t *testing.T) {
		wantPass(t, grade(t, evals.ProfileLive, question, noWait))
	})
}
