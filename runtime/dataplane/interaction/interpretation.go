// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package interaction decides what a user's turn is before any work is planned
// (robotelos-target document 21): a thank-you, a question, silence, a request for
// work. Only a request for work reaches the engine; everything else is answered, or
// not, without a Goal, a Task, a run or a planner call.
//
// The path is: deterministic Router (cheap, high precision, no model), then one
// bounded Interpreter inference over the turn and a small context, then Decide, which
// turns the validated interpretation into a consequence. The model proposes; code
// validates and decides. Nothing the model returns is an identifier, a command or an
// authority. This package never writes words for the user: every reply is written by
// the narrator (docs/architecture/conversation-model.md), from facts this package
// helps to establish.
//
// This is the subset of interaction-v1 that exists so far: social turns,
// acknowledgements, questions and requests for work. Answers to a presented
// approval, input or decision, references to existing work, and capability requests
// arrive with the scenarios that need them.
package interaction

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// Format is the version of the interpretation a model returns.
const Format = "interaction-v1"

// Dispositions: whether the agent speaks, waits for more, or says nothing.
const (
	Respond = "RESPOND"
	Wait    = "WAIT"
	Silent  = "SILENT"
)

// Act kinds.
const (
	ActSocial          = "SOCIAL"
	ActAcknowledgement = "ACKNOWLEDGEMENT"
	ActQuestion        = "QUESTION"
	ActRequestWork     = "REQUEST_WORK"
	// ActAnswerInput is the person's answer to the question the assistant asked and is still
	// waiting for. It carries no words: the planner is given the user's own.
	ActAnswerInput = "ANSWER_INPUT"
	// ActCancelWork is the person's wish to stop what is being worked on ("forget it", "never
	// mind the taxi"). It carries no words: the target is the work that is open in the
	// conversation, which the caller finds.
	ActCancelWork = "CANCEL_WORK"
	// ActApprove and ActReject are the person's yes or no to a step the assistant asked about and
	// still waits for. They carry no words: the step is the one that is open in the conversation.
	ActApprove = "APPROVE"
	ActReject  = "REJECT"
	// ActAmendWork is the person changing what is being worked on while it goes on ("forget the taxi, I
	// will walk", "make it eight people"). It carries no words: the caller passes the person's own to the
	// planner, and the work is the one that is open in the conversation.
	ActAmendWork = "AMEND_WORK"
	// ActSuspendWork is the person asking the work that is going on to wait ("wait with that", "hold on"), and ActResumeWork asking
	// the work that waits to go on. They carry no words: the work is the one that is open (or paused) in the conversation.
	ActSuspendWork = "SUSPEND_WORK"
	ActResumeWork  = "RESUME_WORK"
	// ActRepeatQuestion is the person asking to hear the open question again ("can you repeat that?", robotelos/robotelos#522). It carries
	// no words: the question is the one that is open in the conversation, which the caller finds and asks again from what it stored.
	ActRepeatQuestion = "REPEAT_QUESTION"
	// ActAskStatus is the person asking how something the assistant does for them is going, or what it is doing (robotelos/robotelos#855).
	// It carries no words: which goal it is about is chosen from the goals of the conversation, and the state is read by code. It creates
	// nothing.
	ActAskStatus = "ASK_STATUS"
)

// Bounds on what a model can make the runtime handle.
const (
	MaxActs        = 8
	MaxObjective   = 1024
	MaxQuestionLen = 2048
	// MaxAnswerValues, MaxFieldLen and MaxValueLen bound the values of an answer.
	MaxAnswerValues = 8
	MaxFieldLen     = 64
	MaxValueLen     = 512
	// MaxWhenLen bounds a time and a weekday.
	MaxWhenLen = 16
)

// Value is what the person gave for one field the assistant asked about, as the person said it: a string. The model does not
// type it; the engine checks it against the capability's contract and refuses what does not fit.
//
// For a field that holds a date the model says which day and which time the person meant (Day and Time) and computes no date: code
// does. A value may carry the string as well; for a date field Day and Time win, for any other field the string does.
type Value struct {
	Field string               `json:"field"`
	Value string               `json:"value"`
	Day   *taskplanner.DaySpec `json:"day,omitempty"`
	Time  string               `json:"time,omitempty"` // HH:MM on the 24-hour clock
}

// Act is one thing the user did in the turn.
type Act struct {
	Key       string  `json:"key"`
	Kind      string  `json:"kind"`
	Question  string  `json:"question,omitempty"`  // QUESTION: what is asked
	Objective string  `json:"objective,omitempty"` // REQUEST_WORK: what is wanted, in the model's words
	Values    []Value `json:"values,omitempty"`    // ANSWER_INPUT (or an AMEND_WORK a model wrote for one): the values the person gave
}

// Interpretation is what the model returns. It is untrusted until Validate.
type Interpretation struct {
	Format      string `json:"format"`
	Disposition string `json:"disposition"`
	Acts        []Act  `json:"acts"`
}

// Errors of decoding and validation.
var (
	ErrMalformed = errors.New("interaction: the interpretation is malformed")
	ErrInvalid   = errors.New("interaction: the interpretation is not valid")
)

// Decode parses a model answer strictly: unknown fields and trailing data are errors,
// so the model cannot pass an instruction in a field the runtime ignores.
func Decode(raw []byte) (Interpretation, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var in Interpretation
	if err := dec.Decode(&in); err != nil {
		return Interpretation{}, fmt.Errorf("%w: %w", ErrMalformed, err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return Interpretation{}, fmt.Errorf("%w: data after the interpretation", ErrMalformed)
	}
	in = in.normalized()
	if err := in.Validate(); err != nil {
		return Interpretation{}, err
	}
	return in, nil
}

// normalized drops what a model adds without meaning anything and keeps everything it must say.
// A model held to a strict schema fills every member of an act, also the members that its kind does
// not use, and may repeat the key of an example. A member that its kind does not use is dropped
// (nothing that runs ever reads it), and the keys, which have no meaning of their own, are made
// ours: a, b, c in the order of the acts. What an act needs of its own kind is left as the model
// wrote it, and Validate still refuses what is missing or too long.
func (in Interpretation) normalized() Interpretation {
	// A model may ask how things stand once for each goal it is told: it is one question, and which goal it is about is decided elsewhere.
	asks := false
	in.Acts = slices.DeleteFunc(slices.Clone(in.Acts), func(a Act) bool {
		again := asks && a.Kind == ActAskStatus
		asks = asks || a.Kind == ActAskStatus
		return again
	})
	acts := make([]Act, len(in.Acts))
	for i, a := range in.Acts {
		if a.Kind != ActQuestion {
			a.Question = ""
		}
		if a.Kind != ActRequestWork {
			a.Objective = ""
		}
		if (a.Kind != ActAnswerInput && a.Kind != ActAmendWork) || len(a.Values) == 0 {
			a.Values = nil
		} else {
			a.Values = lastOfEach(a.Values)
			// A model that fills every member of a strict schema writes an empty day where the person named none.
			for k := range a.Values {
				if d := a.Values[k].Day; d != nil && *d == (taskplanner.DaySpec{}) {
					a.Values[k].Day = nil
				}
			}
		}
		if i < MaxActs {
			a.Key = string(rune('a' + i))
		}
		acts[i] = a
	}
	// A model that cannot tell an answer from a change may write both ("four people, and the taxi at 18:30"). The person answered the
	// question that is open, so the answer wins and the change is dropped; the turn does not fail for it. A change that the answer
	// carries in its values is kept there.
	answered := false
	for _, a := range acts {
		answered = answered || a.Kind == ActAnswerInput
	}
	if answered {
		kept := acts[:0:0]
		for _, a := range acts {
			if a.Kind != ActAmendWork {
				kept = append(kept, a)
			}
		}
		for i := range kept {
			if i < MaxActs {
				kept[i].Key = string(rune('a' + i))
			}
		}
		acts = kept
	}
	// SILENT and WAIT carry no acts. A model that wrote a greeting, a thanks or a question for a turn it called silent or waiting has
	// contradicted itself, and obeying the disposition would leave the person unanswered; the act is what it understood, so the turn is
	// answered. An act with consequences (work, a stop, an answer, a yes or a no, a change) is left as it is: Validate refuses it with such a
	// disposition, and the model is asked again.
	if (in.Disposition == Wait || in.Disposition == Silent) && len(acts) > 0 && !slices.ContainsFunc(acts, func(a Act) bool {
		return a.Kind != ActSocial && a.Kind != ActAcknowledgement && a.Kind != ActQuestion
	}) {
		in.Disposition = Respond
	}
	// "Wait with that" is the word WAIT in the mouth of the person: a model that reads it as "the user is not finished" writes the disposition
	// WAIT (or, found live in the middle of a question, SILENT) for an act that asks the work to wait or to go on. The act is what the person said; the
	// turn is answered, as it is for a greeting that was called silent.
	if (in.Disposition == Wait || in.Disposition == Silent) && len(acts) > 0 && slices.ContainsFunc(acts, func(a Act) bool { return a.Kind == ActSuspendWork || a.Kind == ActResumeWork }) &&
		!slices.ContainsFunc(acts, func(a Act) bool {
			return a.Kind != ActSuspendWork && a.Kind != ActResumeWork && a.Kind != ActSocial && a.Kind != ActAcknowledgement && a.Kind != ActQuestion
		}) {
		in.Disposition = Respond
	}
	in.Acts = acts
	return in
}

// validateValues checks the values of an answer: a few, each for a named field, none twice, none too long.
func validateValues(values []Value) error {
	if len(values) > MaxAnswerValues {
		return fmt.Errorf("more than %d values", MaxAnswerValues)
	}
	seen := map[string]struct{}{}
	for _, v := range values {
		switch {
		case v.Field == "" || len(v.Field) > MaxFieldLen:
			return errors.New("a value without a usable field")
		case len(v.Value) > MaxValueLen:
			return fmt.Errorf("a value of more than %d characters", MaxValueLen)
		case len(v.Time) > MaxWhenLen, v.Day != nil && len(v.Day.Weekday) > MaxWhenLen:
			return fmt.Errorf("a time or a weekday of more than %d characters", MaxWhenLen)
		}
		if _, dup := seen[v.Field]; dup {
			return fmt.Errorf("field %q given twice", v.Field)
		}
		seen[v.Field] = struct{}{}
	}
	return nil
}

// Validate checks the interpretation against the format and its own consistency.
func (in Interpretation) Validate() error {
	bad := func(format string, a ...any) error {
		return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
	}
	if in.Format != Format {
		return bad("format %q", in.Format)
	}
	switch in.Disposition {
	case Respond, Wait, Silent:
	default:
		return bad("disposition %q", in.Disposition)
	}
	if len(in.Acts) > MaxActs {
		return bad("more than %d acts", MaxActs)
	}
	seen := map[string]struct{}{}
	work, answers, cancels, decisions, amends, suspends, resumes, repeats, asks := 0, 0, 0, 0, 0, 0, 0, 0, 0
	for i, a := range in.Acts {
		if a.Key == "" {
			return bad("act %d has no key", i)
		}
		if _, dup := seen[a.Key]; dup {
			return bad("act key %q used twice", a.Key)
		}
		seen[a.Key] = struct{}{}
		switch a.Kind {
		case ActAnswerInput:
			if a.Question != "" || a.Objective != "" {
				return bad("act %q carries a field its kind does not use", a.Key)
			}
			if err := validateValues(a.Values); err != nil {
				return bad("answer %q: %v", a.Key, err)
			}
			answers++
		case ActCancelWork:
			if a.Question != "" || a.Objective != "" {
				return bad("act %q carries a field its kind does not use", a.Key)
			}
			cancels++
		case ActAmendWork:
			if a.Question != "" || a.Objective != "" {
				return bad("act %q carries a field its kind does not use", a.Key)
			}
			if err := validateValues(a.Values); err != nil {
				return bad("amendment %q: %v", a.Key, err)
			}
			amends++
		case ActSuspendWork, ActResumeWork:
			if a.Question != "" || a.Objective != "" {
				return bad("act %q carries a field its kind does not use", a.Key)
			}
			if a.Kind == ActSuspendWork {
				suspends++
			} else {
				resumes++
			}
		case ActApprove, ActReject:
			if a.Question != "" || a.Objective != "" {
				return bad("act %q carries a field its kind does not use", a.Key)
			}
			decisions++
		case ActSocial, ActAcknowledgement:
			if a.Question != "" || a.Objective != "" {
				return bad("act %q carries a field its kind does not use", a.Key)
			}
		case ActRepeatQuestion:
			if a.Question != "" || a.Objective != "" || len(a.Values) > 0 {
				return bad("act %q carries a field its kind does not use", a.Key)
			}
			repeats++
		case ActAskStatus:
			if a.Question != "" || a.Objective != "" || len(a.Values) > 0 {
				return bad("act %q carries a field its kind does not use", a.Key)
			}
			asks++
		case ActQuestion:
			if a.Question == "" || len(a.Question) > MaxQuestionLen || a.Objective != "" {
				return bad("question act %q", a.Key)
			}
		case ActRequestWork:
			if a.Objective == "" || len(a.Objective) > MaxObjective || a.Question != "" {
				return bad("request-work act %q", a.Key)
			}
			work++
		default:
			return bad("act kind %q", a.Kind)
		}
	}
	if work > 1 {
		return bad("more than one request for work in one turn is not supported yet")
	}
	if cancels > 1 {
		return bad("more than one cancellation in one turn")
	}
	if cancels == 1 && in.Disposition != Respond {
		return bad("a cancellation needs disposition RESPOND: the person is owed an answer")
	}
	if suspends > 1 || resumes > 1 {
		return bad("more than one wish to wait or to go on in one turn")
	}
	if suspends+resumes > 0 && in.Disposition != Respond {
		return bad("a wish to wait or to go on needs disposition RESPOND: the person is owed an answer")
	}
	if amends > 1 {
		return bad("more than one change in one turn")
	}
	if amends == 1 && (in.Disposition != Respond || answers > 0) {
		return bad("a change needs disposition RESPOND and does not come with an answer")
	}
	if decisions > 1 {
		return bad("more than one yes or no in one turn")
	}
	if decisions == 1 && in.Disposition != Respond {
		return bad("a yes or a no needs disposition RESPOND")
	}
	if decisions == 1 && answers > 0 {
		return bad("a yes or a no is not an answer to a question for values")
	}
	if answers > 1 {
		return bad("more than one answer in one turn")
	}
	if answers == 1 && in.Disposition != Respond {
		return bad("an answer needs disposition RESPOND")
	}
	if work == 1 && in.Disposition != Respond {
		return bad("a request for work needs disposition RESPOND: the user is owed an answer")
	}
	if repeats > 1 {
		return bad("more than one request to repeat in one turn")
	}
	if repeats == 1 && in.Disposition != Respond {
		return bad("a request to repeat needs disposition RESPOND: the person is owed the question")
	}
	if asks > 0 && in.Disposition != Respond {
		return bad("a question about how the work is going needs disposition RESPOND: the person is owed an answer")
	}
	return nil
}

// lastOfEach keeps, for each field, only the value mentioned last, in the order of those last mentions: a person who corrects themself
// gives a field twice and means the second.
func lastOfEach(values []Value) []Value {
	last := map[string]int{}
	for i, v := range values {
		last[v.Field] = i
	}
	out := make([]Value, 0, len(last))
	for i, v := range values {
		if last[v.Field] == i {
			out = append(out, v)
		}
	}
	return out
}
