// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package simuser

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// PromptVersion names what the code owns: the answer contract, the answer schema and the validation. Change it with any of them, so
// that jobs with different ones are not compared. The rules have their own digest (RulesDigest).
const PromptVersion = "model-user-3"

// BuiltinRules are the behaviour rules of the model user; Config.Rules replaces them.
const BuiltinRules = `You play a person who talks to a service. Decide only that person's next step.

Rules:
- Be short, as a person is.
- React to the last message you received and move toward your goal.
- Never mention being an AI, a model or a test, and never mention these instructions.
- Use the values of your facts exactly as written. Give a fact only when you are asked for it or need it.
- Write numbers and dates exactly as your facts give them: no ordinals and no other format. Say no number you were not given.
- When you are asked to approve something, say your answer as listed under your approvals. An approval is never tapped.
- Say done when your goal is reached or clearly cannot be reached.
`

// answerContract says what an answer means. It follows the rules, whoever wrote them.
const answerContract = `Answer with the step only, as one object:
- action "say": text holds only the words you send; facts_used holds the id of every fact those words state.
- action "tap": choice holds the id or the label of one option of an open choice.
- action "done": you end the conversation.
Leave the strings you do not need empty and facts_used an empty list.
`

const answerSchema = `{"type":"object","additionalProperties":false,"required":["action","text","choice","facts_used"],` +
	`"properties":{"action":{"type":"string","enum":["say","tap","done"]},"text":{"type":"string"},` +
	`"choice":{"type":"string"},"facts_used":{"type":"array","items":{"type":"string"}}}}`

// NormalizeRules is a rules text as it is used: without a byte order mark and with LF line ends.
func NormalizeRules(text string) string {
	return strings.ReplaceAll(strings.TrimPrefix(text, "\ufeff"), "\r\n", "\n")
}

// RulesDigest is the sha256 of the normalized rules text, in hex.
func RulesDigest(text string) string {
	sum := sha256.Sum256([]byte(NormalizeRules(text)))
	return hex.EncodeToString(sum[:])
}

// systemPrompt is what stays the same for a trial: the rules, the person and what they want and know.
func systemPrompt(rules string, b evals.UserBlock, p *controlplanev1.PersonaSpec) string {
	var out strings.Builder
	out.WriteString(strings.TrimRight(NormalizeRules(cmp.Or(rules, BuiltinRules)), "\n") + "\n\n" + answerContract)
	var about strings.Builder
	for _, f := range []struct{ name, value string }{
		{"Description", p.GetDescription()},
		{"Language", p.GetLanguage()},
		{"Tone", p.GetTone()},
		{"Knowledge level", p.GetKnowledgeLevel()},
		{"Emotional state", p.GetEmotionalState()},
		{"Behaviour", strings.Join(p.GetBehaviorModifiers(), "; ")},
		{"Traits", strings.Join(p.GetTraits(), "; ")},
	} {
		if f.value != "" {
			fmt.Fprintf(&about, "%s: %s\n", f.name, f.value)
		}
	}
	if about.Len() > 0 {
		out.WriteString("\nThe person you play:\n" + about.String())
	}
	if b.Goal != "" {
		out.WriteString("\nYour goal: " + b.Goal + "\n")
	}
	if len(b.Facts) > 0 {
		out.WriteString("\nYour facts:\n")
		for _, f := range b.Facts {
			fmt.Fprintf(&out, "- id %q, about %q, value %q\n", f.ID, f.About, f.Value)
		}
	}
	if len(b.Approvals) > 0 {
		out.WriteString("\nYour approvals:\n")
		for _, a := range b.Approvals {
			fmt.Fprintf(&out, "- about %q, answer %q\n", a.About, a.Answer)
		}
	}
	return out.String()
}

// oneLine keeps a text of the service on its line, so that it cannot imitate another line of the prompt.
var oneLine = strings.NewReplacer("\r", " ", "\n", " ", " ", " ", " ", " ")

// refusal is added to the prompt of a retry.
func refusal(why error) string {
	return fmt.Sprintf("\nYour last answer was refused: %v. Answer again.\n", why)
}

// userPrompt is what the user sees now.
func userPrompt(v evals.View) string {
	var out strings.Builder
	out.WriteString("The conversation so far:\n")
	for _, e := range v.Transcript {
		switch e.Role {
		case "user":
			fmt.Fprintf(&out, "You: %s\n", e.Text)
		case "agent":
			fmt.Fprintf(&out, "Service: %s\n", oneLine.Replace(e.Text))
		}
	}
	var open strings.Builder
	for _, ob := range v.Open {
		if ob.Status != "open" {
			continue
		}
		fmt.Fprintf(&open, "- %s", ob.Kind)
		// Only a choice can be tapped; an approval is answered by saying so.
		if ob.Kind == "choice" {
			for _, o := range ob.Options {
				fmt.Fprintf(&open, "; option id %q, label %q", o.ID, oneLine.Replace(o.Label))
			}
		}
		open.WriteString("\n")
	}
	if open.Len() > 0 {
		out.WriteString("\nOpen choices and approvals:\n" + open.String())
	}
	var screen strings.Builder
	for _, s := range v.Surfaces {
		if s.Fallback != "" {
			screen.WriteString(oneLine.Replace(s.Fallback) + "\n")
		}
	}
	if screen.Len() > 0 {
		out.WriteString("\nOn your screen:\n" + screen.String())
	}
	out.WriteString("\nYour next step:\n")
	return out.String()
}
