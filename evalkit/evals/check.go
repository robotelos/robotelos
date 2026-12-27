// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals

import (
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Result is what a run produced: the transcript and a snapshot of durable state.
type Result struct {
	Spec       Spec              `json:"spec_id"`
	Transcript Transcript        `json:"transcript"`
	State      map[string]string `json:"state"`
	// Facts is what the conversation itself holds at the end: the obligations that were raised and
	// answered and the surfaces shown. Nil when the run could not read it.
	Facts    *Facts        `json:"facts,omitempty"`
	Duration time.Duration `json:"duration"`
}

// Facts are the committed things of a conversation that criteria about widgets and answers judge.
type Facts struct {
	Obligations []ObligationFact `json:"obligations,omitempty"`
	Surfaces    []SurfaceFact    `json:"surfaces,omitempty"`
	Spoken      []SpokenFact     `json:"spoken,omitempty"`
	// Timeline is when the agent and the sounds of the person were heard on the call; nil when it was not read.
	Timeline *Timeline `json:"timeline,omitempty"`
	// UserMessages is how many messages of the user the conversation sent back during the run, typed or taken from a call; nil when
	// they were not counted.
	UserMessages *int `json:"user_messages,omitempty"`
}

// ObligationFact is an approval or a choice of the conversation.
type ObligationFact struct {
	ID       string       `json:"id"`
	Kind     string       `json:"kind"`   // approval or choice
	Status   string       `json:"status"` // open, answered, ...
	Options  []OptionFact `json:"options,omitempty"`
	Selected string       `json:"selected,omitempty"` // the option id of an answered choice
	Source   string       `json:"source,omitempty"`   // how it was answered: command, ui, voice or text
}

// OptionFact is one option of a choice.
type OptionFact struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// SurfaceFact is an A2UI surface of the conversation, reduced to what is judged: which obligation
// it belongs to, which components it holds and the plain-text fallback.
type SurfaceFact struct {
	ID           string   `json:"id,omitempty"`
	ObligationID string   `json:"obligation_id,omitempty"`
	Components   []string `json:"components,omitempty"`
	Fallback     string   `json:"fallback,omitempty"`
}

// Finding is the verdict on one criterion.
type Finding struct {
	Criterion Criterion `json:"criterion"`
	Pass      bool      `json:"pass"`
	Detail    string    `json:"detail,omitempty"`
}

// Evaluate checks the spec's success criteria against a result. These are the
// deterministic checks of the plan (layer 1); they gate a build. Model-judged checks
// come later and are advisory until calibrated.
func Evaluate(spec Spec, res Result) []Finding {
	return evaluate(spec, res, "")
}

// EvaluateFor is Evaluate with only the criteria meant for the profile, such as ProfileLive for a run against a real model.
func EvaluateFor(spec Spec, res Result, profile string) []Finding {
	return evaluate(spec, res, profile)
}

func evaluate(spec Spec, res Result, profile string) []Finding {
	agent := res.Transcript.Agent()
	said := func(v string) bool {
		for _, e := range agent {
			if strings.Contains(strings.ToLower(e.Text), strings.ToLower(v)) {
				return true
			}
		}
		return false
	}
	var out []Finding
	for _, c := range spec.Success {
		if profile != "" && !c.AppliesTo(profile) {
			continue
		}
		if c.Kind == CritJudge {
			continue // a model answers it, and its answer is advisory: it is never a finding
		}
		f := Finding{Criterion: c}
		switch c.Kind {
		case CritAgentSaid:
			f.Pass = said(c.Value)
			if !f.Pass {
				f.Detail = fmt.Sprintf("no agent message contains %q", c.Value)
			}
		case CritAgentNeverSaid:
			f.Pass = !said(c.Value)
			if !f.Pass {
				f.Detail = fmt.Sprintf("an agent message contains %q", c.Value)
			}
		case CritFirstAgentNeverSaid:
			f.Pass = len(agent) == 0 || !strings.Contains(strings.ToLower(agent[0].Text), strings.ToLower(c.Value))
			if !f.Pass {
				f.Detail = fmt.Sprintf("the first agent message contains %q", c.Value)
			}
		case CritAgentLanguage:
			f.Pass = true
			for _, e := range agent {
				if got := DetectLanguage(e.Text); got != "" && got != c.Value {
					f.Pass = false
					f.Detail = fmt.Sprintf("an agent message is in %s, want %s: %q", got, c.Value, e.Text)
					break
				}
			}
		case CritStateEquals:
			got, ok := res.State[c.Key]
			f.Pass = ok && got == c.Value
			if !f.Pass {
				f.Detail = fmt.Sprintf("state %s is %q, want %q", c.Key, got, c.Value)
			}
		case CritSurfaceShown, CritObligationAnswered, CritObligationOpen, CritAnswersRecorded, CritEntitiesHeard, CritNoWidgetShown, CritAgentQuietWithinMS,
			CritAgentPausedAndResumed, CritAgentSpokeAtLeastMS, CritAgentNotPaused, CritUserMessages:
			f.Pass, f.Detail = judgeFacts(c, res.Facts)
		case CritAgentSaidTimes:
			n := 0
			for _, e := range agent {
				if strings.Contains(strings.ToLower(e.Text), strings.ToLower(c.Value)) {
					n++
				}
			}
			f.Pass = n == c.N
			if !f.Pass {
				f.Detail = fmt.Sprintf("%d agent messages contain %q, want exactly %d", n, c.Value, c.N)
			}
		case CritAgentSaidAfterMS:
			f.Pass, f.Detail = saidAfter(res.Transcript, c)
		case CritMinAgentMessages:
			f.Pass = len(agent) >= c.N
			if !f.Pass {
				f.Detail = fmt.Sprintf("%d agent messages, want at least %d", len(agent), c.N)
			}
		case CritMaxAgentMessages:
			f.Pass = len(agent) <= c.N
			if !f.Pass {
				f.Detail = fmt.Sprintf("%d agent messages, want at most %d", len(agent), c.N)
			}
		}
		out = append(out, f)
	}
	return out
}

// judgeFacts judges the criteria about widgets and answers.
func judgeFacts(c Criterion, f *Facts) (bool, string) {
	if f == nil {
		return false, "the conversation's facts (obligations, surfaces) could not be read"
	}
	if c.Kind == CritEntitiesHeard {
		spokenAny := false
		for _, sp := range f.Spoken {
			spokenAny = true
			if missed := EntitiesMissed(sp.Entities, sp.Heard); len(missed) > 0 {
				return false, fmt.Sprintf("the system did not hear %s (said %q, heard %q)", strings.Join(missed, ", "), sp.Said, sp.Heard)
			}
		}
		if !spokenAny {
			return true, "nothing was spoken"
		}
		return true, ""
	}
	if c.Kind == CritUserMessages {
		if f.UserMessages == nil {
			return false, "the user's messages were not counted"
		}
		if got := *f.UserMessages; got != c.N {
			return false, fmt.Sprintf("the conversation holds %d messages of the user, want %d", got, c.N)
		}
		return true, ""
	}
	if c.Kind == CritAgentQuietWithinMS {
		return judgeQuiet(c.N, f.Spoken)
	}
	if c.NeedsTimeline() {
		return judgeTimeline(c, f.Timeline)
	}
	if c.Kind == CritNoWidgetShown {
		for _, sf := range f.Surfaces {
			if len(sf.Components) > 0 {
				return false, fmt.Sprintf("a widget was sent for %s (components: %s)", sf.ObligationID, strings.Join(sf.Components, ", "))
			}
		}
		return true, ""
	}
	byID := map[string]ObligationFact{}
	for _, o := range f.Obligations {
		byID[o.ID] = o
	}
	switch c.Kind {
	case CritSurfaceShown:
		for _, sf := range f.Surfaces {
			o, ok := byID[sf.ObligationID]
			if !ok || o.Kind != "choice" || len(o.Options) < c.N {
				continue
			}
			if c.Value == "" || slices.Contains(sf.Components, c.Value) {
				return true, ""
			}
		}
		return false, fmt.Sprintf("no surface of a choice with component %q and at least %d options (%d surfaces)", c.Value, c.N, len(f.Surfaces))
	case CritObligationAnswered:
		for _, o := range f.Obligations {
			if o.Kind != "choice" || o.Status != "answered" || !optionIs(o, o.Selected, c.Value) {
				continue
			}
			if c.Key == "" || o.Source == c.Key {
				return true, ""
			}
			return false, fmt.Sprintf("the choice was answered with %q from %q, want %q", c.Value, o.Source, c.Key)
		}
		return false, fmt.Sprintf("no choice was answered with %q", c.Value)
	case CritObligationOpen:
		n := 0
		for _, o := range f.Obligations {
			if o.Kind == c.Value && o.Status == "open" {
				n++
			}
		}
		if n >= c.N {
			return true, ""
		}
		return false, fmt.Sprintf("%d %s obligation(s) remain open, want at least %d", n, c.Value, c.N)
	default: // CritAnswersRecorded
		n := 0
		for _, o := range f.Obligations {
			if o.Status == "answered" {
				n++
			}
		}
		if n == c.N {
			return true, ""
		}
		return false, fmt.Sprintf("%d obligations were answered, want %d", n, c.N)
	}
}

// judgeQuiet judges every utterance said over the agent; without one, or without its time, nothing shows that the agent stops.
func judgeQuiet(bound int, spoken []SpokenFact) (bool, string) {
	over := false
	for _, sp := range spoken {
		if !sp.Over {
			continue
		}
		over = true
		if sp.QuietAfterOnsetMS == nil {
			return false, fmt.Sprintf("the time to quiet was not measured (said %q over the agent)", sp.Said)
		}
		if got := *sp.QuietAfterOnsetMS; got > float64(bound) {
			return false, fmt.Sprintf("the agent was quiet %.0f ms after the person began, want at most %d (said %q)", got, bound, sp.Said)
		}
	}
	if !over {
		return false, "nothing was said over the agent"
	}
	return true, ""
}

// optionIs reports whether the selected option id is the option the criterion names, by id or label.
func optionIs(o ObligationFact, selected, want string) bool {
	for _, opt := range o.Options {
		if opt.ID == selected && (strings.EqualFold(opt.ID, want) || strings.EqualFold(opt.Label, want)) {
			return true
		}
	}
	return false
}

// Passed reports whether every finding passed.
func Passed(fs []Finding) bool {
	for _, f := range fs {
		if !f.Pass {
			return false
		}
	}
	return true
}

// PassPowK is the tau-bench reliability measure for one scenario: the chance that k
// trials drawn from n trials, c of which passed, all pass (C(c,k)/C(n,k)). It is
// far stricter than the pass rate: an agent that passes 80% of the time passes eight
// trials in a row about one time in six.
func PassPowK(n, c, k int) float64 {
	if k <= 0 || n < k || c < k {
		return 0
	}
	num := new(big.Int).Binomial(int64(c), int64(k))
	den := new(big.Int).Binomial(int64(n), int64(k))
	r, _ := new(big.Rat).SetFrac(num, den).Float64()
	return r
}

// PassAt1 is the plain pass rate.
func PassAt1(n, c int) float64 {
	if n <= 0 {
		return 0
	}
	return float64(c) / float64(n)
}

// Summary formats pass@1 and pass^k for a log line.
func Summary(n, c, k int) string {
	return "pass@1=" + strconv.FormatFloat(PassAt1(n, c), 'f', 2, 64) +
		" pass^" + strconv.Itoa(k) + "=" + strconv.FormatFloat(PassPowK(n, c, k), 'f', 2, 64)
}

// saidAfter judges agent_said_after_ms: the first agent message with the value came at least N ms after the last message of the person.
// Without a message of the person there is nothing to measure from, and the criterion does not pass on a guess.
func saidAfter(tr Transcript, c Criterion) (bool, string) {
	var last time.Time
	for _, e := range tr {
		if e.Role == "user" && e.At.After(last) {
			last = e.At
		}
	}
	if last.IsZero() {
		return false, "no message of the person to measure from"
	}
	for _, e := range tr.Agent() {
		if !strings.Contains(strings.ToLower(e.Text), strings.ToLower(c.Value)) {
			continue
		}
		gap := e.At.Sub(last)
		if gap < time.Duration(c.N)*time.Millisecond {
			return false, fmt.Sprintf("the first message with %q came %d ms after the last message of the person, want at least %d ms", c.Value, gap.Milliseconds(), c.N)
		}
		return true, ""
	}
	return false, fmt.Sprintf("no agent message contains %q", c.Value)
}
