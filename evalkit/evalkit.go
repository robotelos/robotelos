// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package evalkit measures the parts of the conversation path against labelled cases,
// again and again, so that a change to a prompt, a model or the code shows up as a number
// before it shows up as a bug. It is the classification half of the evaluation work; the
// scenario specs of package evals and the end-to-end scenarios cover whole conversations.
//
// A run takes a backend (a scripted fake, a recorded model or a live one: the same model
// interface), labelled cases and options, and returns a Report: what was measured, the
// result of every run, and metrics that separate the mistakes that matter (a turn that
// creates work when it should not, or does not when it should) from the rest. A report
// can be saved as a baseline, and a later run is compared against it.
package evalkit

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"time"

	"github.com/robotelos/robotelos/evalkit/evals"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// The labels an interpretation can carry. They are the intents of package evals, so a
// scenario spec is also labelled data for the interpreter.
const (
	Work          = evals.IntentWork
	ThanksAndWork = evals.IntentThanksAndWork
	Chat          = evals.IntentChat
	Question      = evals.IntentQuestion
	Silent        = evals.IntentSilent
	// Answer is a turn that answers the question the assistant has open.
	Answer = evals.IntentAnswer
	// Cancel is a turn that asks to stop the work that is open.
	Cancel = evals.IntentCancel
	// Approve and Reject are a yes and a no to the step that waits for one.
	Approve = evals.IntentApprove
	Reject  = evals.IntentReject
	// Amend is a change of what is being worked on.
	Amend = evals.IntentAmend
	// Suspend asks the work that is going on to wait, Resume asks the work that waits to go on.
	Suspend = evals.IntentSuspend
	Resume  = evals.IntentResume
	// Repeat asks to hear the open question again.
	Repeat = evals.IntentRepeat
	// Status asks how something the assistant does for the person is going.
	Status = evals.IntentStatus
	// Unusable is the label of an answer that could not be used: the model failed or broke the format.
	Unusable = "unusable"
)

// ReportFormat identifies the report layout, so an old baseline is refused rather than misread.
const ReportFormat = "evalkit-report/1"

// Case is one labelled turn.
type Case struct {
	ID      string                    `json:"id"`
	Say     string                    `json:"say"`
	Want    string                    `json:"want"`
	Set     string                    `json:"set,omitempty"` // dev (to tune on) or held (never tuned on)
	History []interaction.HistoryItem `json:"history,omitempty"`
	// OpenInput is what the assistant has asked and waits for when the turn is said: one line per
	// value. A case with one tests whether the turn is an answer to it.
	OpenInput []string `json:"openInput,omitempty"`
	// OpenApproval is what the assistant asked the person to say yes or no to, one line: a case
	// with one tests whether the turn is a yes, a no, or something else.
	OpenApproval []string `json:"openApproval,omitempty"`
	// OpenWork is what the assistant is working on: a case with it tests whether the turn changes it.
	OpenWork []string `json:"openWork,omitempty"`
	// OpenPaused is the work that waits because the person asked it to: a case with it tests whether the turn asks it to go on.
	OpenPaused []string `json:"openPaused,omitempty"`
	// Goals are the goals of the conversation, open or over: a case with them tests whether the turn asks how one is going.
	Goals []interaction.KnownGoal `json:"goals,omitempty"`
	// OpenFields and KnownFields are what the interpreter is told while a question about values is open: the fields that are asked (with a guess
	// when there is one) and the values that the person may change. A case with them tests what the person means in the real context.
	OpenFields  []interaction.OpenField  `json:"openFields,omitempty"`
	KnownFields []interaction.KnownField `json:"knownFields,omitempty"`
	// WantValues are the values the turn gives, by field, for a case whose label is Answer or Amend: the label alone does not tell "four, no wait,
	// five" read as five from the same turn read as four.
	WantValues map[string]string `json:"wantValues,omitempty"`
	// NoValues says that the turn gives no value at all, as a refusal does: any value in any act, also for a known field, is then wrong.
	// It excludes WantValues.
	NoValues bool `json:"noValues,omitempty"`
	// NoValueFor names fields the turn says nothing about: any content of an entry for one (a value, a day or a time) is wrong.
	NoValueFor []string `json:"noValueFor,omitempty"`
	// WantWhen are the day and time the turn gives for a field that holds a date: exactly these, so that a day nobody said is a wrong
	// value. The string a model writes beside them is not graded: code does not read it.
	WantWhen map[string]WantWhen `json:"wantWhen,omitempty"`
}

// WantWhen is the day and the time a turn gives; a day or a time that is left out here must not be given.
type WantWhen struct {
	Day  *taskplanner.DaySpec `json:"day,omitempty"`
	Time string               `json:"time,omitempty"`
}

// Options of a run.
type Options struct {
	K int // runs per case; at least 1
	// Attempts is how many calls of the model one run of the interpreter may make; at least 1. With more than one, the retry covers an
	// unavailable model, bad output and an act the context does not allow (the second call then carries Request.Correction; the first answer stands only if the retry
	// gives none that can be used; a usable second answer is taken even when it breaks a rule too), and the latency of a run covers all its calls.
	Attempts     int
	Capabilities []string
	// Model and Prompt name what is measured, for the report only.
	Model, Prompt, Set string
	// Evidence is the level of proof the report gives (see evals.Evidence); a run against a
	// live model is L3. Empty means the run does not say.
	Evidence evals.Evidence
	// Contacts says which contact details a case asks for, as the product does before the narrator writes (narrator.Shield); nil: none.
	Contacts narrator.ContactModel
}

// Run is one call of the model for one case.
type Run struct {
	Got       string        `json:"got"`
	Outcome   evals.Verdict `json:"verdict,omitempty"` // PASS for the exact label, FAIL for another or an unusable answer, TECHNICAL_ERROR when the model could not be reached
	Error     string        `json:"error,omitempty"`
	LatencyMS int64         `json:"latency_ms"`
	// Said is what the model wrote for the values, kept for a run with the right label and a wrong value: field, value, day and time.
	Said []interaction.Value `json:"said,omitempty"`
}

// CaseResult is every run of one case.
type CaseResult struct {
	Case Case  `json:"case"`
	Runs []Run `json:"runs"`
}

// Confusion is the work decision, the one that creates a run: positive means "this turn is work".
type Confusion struct {
	TP int `json:"tp"`
	FP int `json:"fp"` // work where there should be none
	FN int `json:"fn"` // no work where there should be some
	TN int `json:"tn"`
}

// Metrics summarize a report.
type Metrics struct {
	Runs     int `json:"runs"`
	Exact    int `json:"exact"`
	Unusable int `json:"unusable"`
	// TechnicalErrors counts the unusable runs in which the model could not be reached; the
	// others of them are answers that broke the format.
	TechnicalErrors int                       `json:"technical_errors,omitempty"`
	PassK           int                       `json:"pass_k"` // cases where every run was exact
	Work            Confusion                 `json:"work"`
	Matrix          map[string]map[string]int `json:"matrix"` // want -> got -> count
	// Latency of a call in milliseconds.
	LatencyP50 int64 `json:"latency_p50_ms"`
	LatencyP90 int64 `json:"latency_p90_ms"`
	LatencyMax int64 `json:"latency_max_ms"`
}

// ExactRate is the share of runs with the exact label.
func (m Metrics) ExactRate() float64 {
	if m.Runs == 0 {
		return 0
	}
	return float64(m.Exact) / float64(m.Runs)
}

// Report is what a run found.
type Report struct {
	Format string `json:"format"`
	Target string `json:"target"`
	Model  string `json:"model,omitempty"`
	Prompt string `json:"prompt,omitempty"`
	Set    string `json:"set,omitempty"`
	// Evidence says how strong the proof of the report is; empty when the run did not say.
	Evidence evals.Evidence `json:"evidence,omitempty"`
	K        int            `json:"k"`
	// Attempts is Options.Attempts of an interpreter run; a report that does not say made one.
	Attempts int          `json:"attempts,omitempty"`
	Cases    []CaseResult `json:"cases"`
	Metrics  Metrics      `json:"metrics"`
}

// LabelOf reduces an interpretation to the label the cases carry.
func LabelOf(in interaction.Interpretation) string {
	if in.Disposition == interaction.Silent {
		return Silent
	}
	var work, ack, question, answer, cancel, approve, reject, amend, suspend, resume, repeat, status bool
	for _, a := range in.Acts {
		switch a.Kind {
		case interaction.ActRequestWork:
			work = true
		case interaction.ActAcknowledgement:
			ack = true
		case interaction.ActQuestion:
			question = true
		case interaction.ActAnswerInput:
			answer = true
		case interaction.ActCancelWork:
			cancel = true
		case interaction.ActApprove:
			approve = true
		case interaction.ActReject:
			reject = true
		case interaction.ActAmendWork:
			amend = true
		case interaction.ActSuspendWork:
			suspend = true
		case interaction.ActResumeWork:
			resume = true
		case interaction.ActRepeatQuestion:
			repeat = true
		case interaction.ActAskStatus:
			status = true
		}
	}
	switch {
	case cancel && !work:
		return Cancel
	case status && !work && !amend && !answer && !approve && !reject:
		return Status
	case repeat && !work && !reject:
		return Repeat
	case amend && !work:
		return Amend
	case suspend && !work && !resume:
		return Suspend
	case resume && !work && !suspend:
		return Resume
	case approve && !work:
		return Approve
	case reject && !work:
		return Reject
	case answer && !work:
		return Answer
	case work && ack:
		return ThanksAndWork
	case work:
		return Work
	case question:
		return Question
	default:
		return Chat
	}
}

func isWork(label string) bool { return label == Work || label == ThanksAndWork }

// RunInterpreter asks the model about every case K times. By default it makes one attempt per
// run, so that a retry cannot hide a bad answer; the real interpreter retries once, which
// Options.Attempts 2 measures.
func RunInterpreter(ctx context.Context, model interaction.Model, cases []Case, o Options) Report {
	k := max(o.K, 1)
	// Never 0 for the Interpreter: it would take that as its own default of 2.
	attempts := max(o.Attempts, 1)
	interp := interaction.Interpreter{Model: model, Attempts: attempts}
	r := Report{Format: ReportFormat, Target: "interpreter", Model: o.Model, Prompt: o.Prompt, Set: o.Set, K: k, Attempts: attempts, Evidence: o.Evidence}
	for _, c := range cases {
		cr := CaseResult{Case: c}
		for range k {
			if ctx.Err() != nil {
				break
			}
			start := time.Now()
			in, err := interp.InterpretWith(ctx, c.Say, c.History, o.Capabilities, interaction.Open{Input: c.OpenInput, Approval: c.OpenApproval, Work: c.OpenWork, Paused: c.OpenPaused, Goals: c.Goals, Fields: c.OpenFields, Known: c.KnownFields})
			run := Run{LatencyMS: time.Since(start).Milliseconds()}
			switch {
			case errors.Is(err, interaction.ErrUnavailable):
				run.Got, run.Error, run.Outcome = Unusable, err.Error(), evals.VerdictTechnicalError
			case err != nil:
				run.Got, run.Error, run.Outcome = Unusable, err.Error(), evals.VerdictFail
			default:
				run.Got = LabelOf(in)
				if run.Got == c.Want && (!valuesGiven(in, c.WantValues) || !whenGiven(in, c.WantWhen) || c.NoValues && anyValue(in) || anyContentFor(in, c.NoValueFor)) {
					run.Got = c.Want + "-wrong-value"
					for _, a := range in.Acts {
						run.Said = append(run.Said, a.Values...)
					}
				}
				run.Outcome = evals.VerdictFail
				if run.Got == c.Want {
					run.Outcome = evals.VerdictPass
				}
			}
			cr.Runs = append(cr.Runs, run)
		}
		if len(cr.Runs) > 0 {
			r.Cases = append(r.Cases, cr)
		}
	}
	r.Metrics = measure(r.Cases)
	return r
}

func measure(cases []CaseResult) Metrics {
	m := Metrics{Matrix: map[string]map[string]int{}}
	var lat []int64
	for _, c := range cases {
		allExact := true
		for _, run := range c.Runs {
			m.Runs++
			lat = append(lat, run.LatencyMS)
			if m.Matrix[c.Case.Want] == nil {
				m.Matrix[c.Case.Want] = map[string]int{}
			}
			m.Matrix[c.Case.Want][run.Got]++
			switch run.Got {
			case Unusable:
				m.Unusable++
				if run.Outcome == evals.VerdictTechnicalError {
					m.TechnicalErrors++
				}
				allExact = false
			case c.Case.Want:
				m.Exact++
			default:
				allExact = false
			}
			// An unusable answer decides nothing, so it is not counted as a work decision.
			if run.Got == Unusable {
				continue
			}
			switch want, got := isWork(c.Case.Want), isWork(run.Got); {
			case want && got:
				m.Work.TP++
			case !want && got:
				m.Work.FP++
			case want && !got:
				m.Work.FN++
			default:
				m.Work.TN++
			}
		}
		if allExact {
			m.PassK++
		}
	}
	if len(lat) > 0 {
		slices.Sort(lat)
		m.LatencyP50 = lat[len(lat)/2]
		m.LatencyP90 = lat[min(len(lat)*9/10, len(lat)-1)]
		m.LatencyMax = lat[len(lat)-1]
	}
	return m
}

// valuesByField are the values of the interpretation (of an answer or a change), by field.
func valuesByField(in interaction.Interpretation) map[string]interaction.Value {
	got := map[string]interaction.Value{}
	for _, a := range in.Acts {
		if a.Kind == interaction.ActAnswerInput || a.Kind == interaction.ActAmendWork {
			for _, v := range a.Values {
				got[v.Field] = v
			}
		}
	}
	return got
}

// anyValue says whether any act of the interpretation gives a value.
func anyValue(in interaction.Interpretation) bool {
	for _, a := range in.Acts {
		if len(a.Values) > 0 {
			return true
		}
	}
	return false
}

// anyContentFor says whether any entry of any act gives one of the fields a value, a day or a time.
func anyContentFor(in interaction.Interpretation, fields []string) bool {
	for _, a := range in.Acts {
		for _, v := range a.Values {
			if slices.Contains(fields, v.Field) && (v.Value != "" || v.Day != nil || v.Time != "") {
				return true
			}
		}
	}
	return false
}

// valuesGiven says whether the values of the interpretation are those that were wanted, field by field.
func valuesGiven(in interaction.Interpretation, want map[string]string) bool {
	got := valuesByField(in)
	for field, v := range want {
		if got[field].Value != v {
			return false
		}
	}
	return true
}

// whenGiven says whether the day and the time of each field are those that were wanted.
func whenGiven(in interaction.Interpretation, want map[string]WantWhen) bool {
	got := valuesByField(in)
	for field, w := range want {
		v, ok := got[field]
		if !ok || v.Time != w.Time || !reflect.DeepEqual(v.Day, w.Day) {
			return false
		}
	}
	return true
}
