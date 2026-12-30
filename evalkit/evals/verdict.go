// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals

// Verdict is the judgement on one run. It follows the evaluation SDK of the predecessor
// (composeEvaluationVerdict): a run that proved nothing is not a pass, and a run that could not
// be made is not a verdict on the system.
type Verdict string

// The verdicts.
const (
	VerdictPass       Verdict = "PASS"       // something was judged, and everything judged passed
	VerdictFail       Verdict = "FAIL"       // a deterministic criterion failed; nothing can upgrade it
	VerdictUnrunnable Verdict = "UNRUNNABLE" // the run could not start, or needs what the channel or target does not offer (a call); a run that judged nothing is INCOMPLETE
	// VerdictIncomplete: the run ran, but a required criterion could not be judged (or no required
	// one was judged at all). Nothing judged failed, yet the run proved less than the spec asks.
	VerdictIncomplete     Verdict = "INCOMPLETE"
	VerdictTechnicalError Verdict = "TECHNICAL_ERROR" // the run could not be made: not a verdict on the system
	// VerdictUnknown: an attempt of the trial has an intent and no result. The target may have been
	// touched and the outcome is not known; it is never a pass and is never deleted or hidden by a retry.
	VerdictUnknown Verdict = "UNKNOWN"
)

// Passed reports whether the verdict is a pass. Only a pass is one.
func (v Verdict) Passed() bool { return v == VerdictPass }

// Compose is the rule of graders without required criteria (the component evals of evalkit judge
// by outcomeOf, which follows it); it is kept on purpose, and today only its test calls it. A run of
// a conversation uses ComposeRun. Compose gives the verdict of a run from whether it could be made and what was judged. A
// technical error stays one whatever the findings say; a failed finding makes a fail; no
// finding at all is unrunnable, never a pass. A judge that is added later may refine a pass
// but never upgrade any other verdict.
func Compose(technical bool, findings []Finding) Verdict {
	switch {
	case technical:
		return VerdictTechnicalError
	case len(findings) == 0:
		return VerdictUnrunnable
	case !Passed(findings):
		return VerdictFail
	}
	return VerdictPass
}

// ComposeRun gives the verdict of a run of a spec whose criteria may be required or not. A
// technical error stays one. A failed required finding is a fail, and nothing that was not
// judged can hide it. Otherwise a required criterion that was not judged, or no required finding
// judged at all, makes the run incomplete; only then is it a pass. A finding the runner adds itself
// carries a zero criterion and so counts as required.
func ComposeRun(technical bool, findings []Finding, notJudged []Criterion) Verdict {
	if technical {
		return VerdictTechnicalError
	}
	judgedRequired := false
	for _, f := range findings {
		if !f.Criterion.IsRequired() {
			continue
		}
		if !f.Pass {
			return VerdictFail
		}
		judgedRequired = true
	}
	for _, c := range notJudged {
		if c.IsRequired() {
			return VerdictIncomplete
		}
	}
	if !judgedRequired {
		return VerdictIncomplete
	}
	return VerdictPass
}

// Evidence says how strong the proof of a result is, by what the run went through. The levels
// are those of the evaluation SDK of the predecessor.
type Evidence string

// The levels of evidence.
const (
	EvidenceL0 Evidence = "L0" // pure: parser, evaluator, decision
	EvidenceL1 Evidence = "L1" // in process, with a scripted model and simulated providers
	EvidenceL2 Evidence = "L2" // the real engine and database, with a scripted model
	EvidenceL3 Evidence = "L3" // a real model, repeated trials, simulated external writes
	EvidenceL4 Evidence = "L4" // a provider's sandbox, to show its contract
)

// Valid reports whether e is one of the levels.
func (e Evidence) Valid() bool {
	switch e {
	case EvidenceL0, EvidenceL1, EvidenceL2, EvidenceL3, EvidenceL4:
		return true
	}
	return false
}

// EvidenceFor is the level a profile of the system under test implies: a live model is L3, a
// scripted one through the real stack is L2. A run without a profile claims none.
func EvidenceFor(profile string) Evidence {
	switch profile {
	case ProfileLive:
		return EvidenceL3
	case ProfileScripted:
		return EvidenceL2
	}
	return ""
}

// Comparable reports whether two results may be compared. Results of different levels prove
// different things; a result that states no level is not held against any.
func Comparable(a, b Evidence) bool { return a == "" || b == "" || a == b }
