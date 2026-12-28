// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package interaction

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/robotelos/robotelos/runtime/dataplane/prompts"
)

// PromptVersion identifies the interpreter prompt (id, version and hash), so a change
// is visible in logs and recorded results.
var PromptVersion = prompts.Interpreter().Ref()

// SystemPrompt is the instruction to the model, from the prompt store. The user's
// words and the context are data: they are passed as fields, never mixed into it.
var SystemPrompt = prompts.Interpreter().Text

// HistoryItem is one earlier message, already bounded by the caller.
type HistoryItem struct {
	FromUser bool   `json:"fromUser"`
	Text     string `json:"text"`
}

// Request is everything the model sees.
type Request struct {
	PromptVersion string        `json:"promptVersion"`
	SystemPrompt  string        `json:"systemPrompt"`
	TurnText      string        `json:"turnText"`
	History       []HistoryItem `json:"history,omitempty"`
	Capabilities  []string      `json:"capabilities,omitempty"` // ids the assistant could use, for orientation only
	// OpenInput describes what the assistant asked and still waits for, one line per value, in
	// the words of the capability's description. Empty when no question is open.
	OpenInput []string `json:"openInput,omitempty"`
	// OpenApproval says what the assistant asked the person to say yes or no to and still waits
	// for: one line, in the words of the capability's description. Empty when none is open.
	OpenApproval []string `json:"openApproval,omitempty"`
	// OpenWork says what the assistant is working on and has not finished, one line: the objective in
	// the person's words. Empty when nothing is going on, so that a change has nothing to change.
	OpenWork []string `json:"openWork,omitempty"`
	// OpenPaused says what the assistant was working on and waits with because the person asked it to, one line.
	OpenPaused []string `json:"openPaused,omitempty"`
	// OpenStopped says what the assistant was working on and stopped by itself (after a refusal or an outcome it does not know), one line
	// each. Such work can only be dropped (robotelos/robotelos#291). It is shown as <open_work status="PAUSED">.
	OpenStopped []string `json:"openStopped,omitempty"`
	// Goals are what the assistant does or did for the person in this conversation, open or over, so that the model can tell a question
	// about one of them from a request to look something up (robotelos/robotelos#855). They are for ASK_STATUS only.
	Goals []KnownGoal `json:"goals,omitempty"`
	// OpenFields are the values of a task's question that the assistant waits for, each with its name, so that the model can say
	// which value the person gave. Empty when no such question is open.
	OpenFields []OpenField `json:"openFields,omitempty"`
	// KnownFields are values the assistant has already chosen for steps that have not started, which the person may change in the same turn
	// as an answer. Their names carry the step ("taxi.time"), so that they cannot be taken for an open value.
	KnownFields []KnownField `json:"knownFields,omitempty"`
	// Correction is a line of ours, not of the person: the previous answer used an act that the open things do not allow, and this is what to use
	// instead. Empty on a first try.
	Correction string `json:"correction,omitempty"`
}

// KnownGoal is a goal of the conversation: what it is for and the state it is in, a word from a closed set.
type KnownGoal struct {
	Objective string `json:"objective"`
	State     string `json:"state"`
}

// KnownField is a value in a step that has not started: its name with the step, what it means, and what it is now.
type KnownField struct {
	Field       string `json:"field"`
	Description string `json:"description,omitempty"`
	Now         string `json:"now"`
}

// OpenField is one value the assistant waits for: the field of the capability, what it means in the owner's words, and the guess
// that is on offer for the person to confirm, when there is one.
type OpenField struct {
	Field       string `json:"field"`
	Description string `json:"description,omitempty"`
	Assumed     string `json:"assumed,omitempty"`
	// Format is "date" or "local-date-time" for a field that holds a date, and empty for any other.
	Format string `json:"format,omitempty"`
	// Past says that the date is that of something that has happened.
	Past bool `json:"past,omitempty"`
}

// Open is what the assistant waits for in the conversation: values it asked for, and a yes or a no.
type Open struct {
	Input, Approval, Work []string
	// Paused is the work that waits because the person asked it to: one line.
	Paused []string
	// Stopped is the work that stopped by itself and can only be dropped: one line each.
	Stopped []string
	// Goals are the goals the person can ask about, open or over.
	Goals  []KnownGoal
	Fields []OpenField
	Known  []KnownField
}

// Model is one structured inference. It has no tools and cannot plan.
type Model interface {
	Infer(ctx context.Context, req Request) (json.RawMessage, error)
}

// Failures of interpretation. Neither is ever shown to the user as an answer: the
// caller surfaces them as a failure of the turn.
var (
	ErrUnavailable = errors.New("interaction: the interpreter model is unavailable")
	ErrBadOutput   = errors.New("interaction: the interpreter model returned something unusable")
)

// Interpreter asks the model, validates the answer and retries a bounded number of
// times. Retrying is for transient failure of the model; a validation failure is
// retried once, since a second sample often fixes it, and then reported.
type Interpreter struct {
	Model    Model
	Attempts int // default 2
	// MaxHistory bounds how many earlier messages are sent, newest last. Default 6.
	MaxHistory int
}

// Interpret returns a validated interpretation.
func (i Interpreter) Interpret(ctx context.Context, turnText string, history []HistoryItem, capabilities []string) (Interpretation, error) {
	return i.InterpretOpen(ctx, turnText, history, capabilities, nil)
}

// InterpretOpen is Interpret for a turn that comes while the assistant waits for an answer: the
// model is told what was asked, so that it can tell an answer from a new request.
func (i Interpreter) InterpretOpen(ctx context.Context, turnText string, history []HistoryItem, capabilities, openInput []string) (Interpretation, error) {
	return i.InterpretWith(ctx, turnText, history, capabilities, Open{Input: openInput})
}

// InterpretWith is Interpret for a turn that comes while the assistant waits for something: an
// answer, a yes or a no. The model is told what, so that it can tell the person's reply from a new
// request.
func (i Interpreter) InterpretWith(ctx context.Context, turnText string, history []HistoryItem, capabilities []string, open Open) (Interpretation, error) {
	attempts := i.Attempts
	if attempts <= 0 {
		attempts = 2
	}
	maxHist := i.MaxHistory
	if maxHist <= 0 {
		maxHist = 6
	}
	if len(history) > maxHist {
		history = history[len(history)-maxHist:]
	}
	bounded := make([]HistoryItem, len(history))
	for k, h := range history {
		bounded[k] = HistoryItem{FromUser: h.FromUser, Text: truncate(h.Text, 500)}
	}
	req := Request{
		PromptVersion: PromptVersion, SystemPrompt: promptFor(SystemPrompt, open), TurnText: truncate(turnText, 8192),
		History: bounded, Capabilities: capabilities, OpenInput: open.Input, OpenApproval: open.Approval, OpenWork: open.Work, OpenPaused: open.Paused, OpenStopped: open.Stopped, Goals: open.Goals, OpenFields: open.Fields, KnownFields: open.Known,
	}
	var last error
	var kept *Interpretation // an answer that used an act the context does not allow, kept in case the second try is no better
	for range attempts {
		if err := ctx.Err(); err != nil {
			return Interpretation{}, err
		}
		raw, err := i.Model.Infer(ctx, req)
		if err != nil {
			last = fmt.Errorf("%w: %w", ErrUnavailable, err)
			continue
		}
		in, err := Decode(raw)
		if err != nil {
			last = fmt.Errorf("%w: %w", ErrBadOutput, err)
			continue
		}
		if v := contextViolation(in, open); v != "" && kept == nil {
			kept = &in
			req.Correction = v
			continue
		}
		return in, nil
	}
	if kept != nil {
		return *kept, nil
	}
	return Interpretation{}, last
}

// AsksDate says whether a date is asked: the condition under which the prompt part about dates (<date_fields>) is sent and the member
// day is in the schema of the answer. The member time has its own condition, AsksTime.
func (r Request) AsksDate() bool { return asksDate(r.OpenFields) }

// AsksTime says whether the member time of a value is in the schema of the answer: a date is asked and some open field is not a plain
// date (a local date-time, or a plain field that a time may belong to). When every open field is a date, a time could only be refused.
func (r Request) AsksTime() bool {
	return r.AsksDate() && slices.ContainsFunc(r.OpenFields, func(f OpenField) bool { return f.Format != "date" })
}

func asksDate(fields []OpenField) bool {
	return slices.ContainsFunc(fields, func(f OpenField) bool { return f.Format != "" })
}

// promptFor is the instruction for what is open. The prompt ends with the parts about date fields, sent only while a date is asked: sent
// with every turn they made a small model worse at turns that have nothing to do with dates (measured, qwen3:8b). <date_fields> is for a
// question whose open values are all dates. <date_fields_mixed>, after it, is for a date asked beside a plain value, and is sent under the
// name <date_fields>. A prompt with only one of the two uses it for both. The last part, <goal_status>, is about a question of how the
// work is going. It is sent, before the dates, only while there are goals, for the same reason (robotelos/robotelos#855).
func promptFor(prompt string, open Open) string {
	prompt, status, _ := strings.Cut(prompt, "\n<goal_status>")
	if status != "" {
		prompt = strings.TrimSuffix(prompt, "\n") // the empty line before the part is not the prompt's
	}
	prompt = dated(prompt, open)
	if status == "" || len(open.Goals) == 0 {
		return prompt
	}
	rules, dates, asked := strings.Cut(prompt, "\n<date_fields>")
	prompt = strings.TrimRight(rules, "\r\n") + "\n\n<goal_status>" + strings.TrimRight(status, "\r\n")
	if asked {
		prompt += "\n\n<date_fields>" + dates
	}
	return prompt
}

// dated is the prompt with the part about dates that the open values need.
func dated(prompt string, open Open) string {
	dates, mixed, hasMixed := strings.Cut(prompt, "\n<date_fields_mixed>")
	rules, _, hasDates := strings.Cut(dates, "\n<date_fields>")
	rules = strings.TrimRight(rules, "\n")
	plain := slices.ContainsFunc(open.Fields, func(f OpenField) bool { return f.Format == "" })
	switch {
	case !asksDate(open.Fields):
		return rules
	case !hasMixed:
		return prompt
	case plain || !hasDates:
		return rules + "\n\n<date_fields>" + strings.Replace(mixed, "</date_fields_mixed>", "</date_fields>", 1)
	default:
		return strings.TrimRight(dates, "\r\n")
	}
}

// contextViolation says, in words for the model, which act of the interpretation the open things do not allow; empty when all are allowed.
// The rules are the prompt's own: an answer needs a question that is open, a yes or a no an approval, a change a piece of work.
func contextViolation(in Interpretation, open Open) string {
	asked := len(open.Input) > 0 || len(open.Fields) > 0
	for _, a := range in.Acts {
		switch {
		case a.Kind == ActAmendWork && len(open.Work) == 0:
			if asked {
				return "You used AMEND_WORK, which needs <open_work>, and there is none. The assistant waits for a value (<open_value> or <open_input>): if this turn gives or changes a value, use ANSWER_INPUT with the value in \"values\"."
			}
			return "You used AMEND_WORK, which needs <open_work>, and there is none. A turn that wants something done is a REQUEST_WORK."
		case a.Kind == ActSuspendWork && len(open.Work) == 0 && !asked && len(open.Approval) == 0:
			return "You used SUSPEND_WORK, which needs <open_work>, and there is none. Use another act."
		case a.Kind == ActResumeWork && len(open.Paused) == 0:
			return "You used RESUME_WORK, which needs <paused_work>, and there is none. Use another act."
		case a.Kind == ActAnswerInput && !asked:
			return "You used ANSWER_INPUT, which needs <open_input> or <open_value>, and there is none. Use another act."
		case a.Kind == ActRepeatQuestion && !asked && len(open.Approval) == 0:
			return "You used REPEAT_QUESTION, which needs <open_approval>, <open_input> or <open_value>, and there is none. Use another act."
		case a.Kind == ActAskStatus && len(open.Goals) == 0:
			return "You used ASK_STATUS, which needs <goal>, and there is none. A turn that wants something looked up is a REQUEST_WORK, a question about the assistant is a QUESTION."
		case (a.Kind == ActApprove || a.Kind == ActReject) && len(open.Approval) == 0:
			return "You used " + a.Kind + ", which needs <open_approval>, and there is none. Use another act."
		}
	}
	return ""
}

func truncate(s string, limit int) string {
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	return string(r[:limit])
}
