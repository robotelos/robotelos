// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package interaction

// Outcome is the consequence of a turn. Work is true only for a request for work:
// it is the one outcome that creates anything durable. The outcome carries no
// words: what the user is told is written by the narrator from the facts.
type Outcome struct {
	Disposition string // RESPOND, WAIT, SILENT
	Work        bool
	// Answer is true when the turn answers the question that is open. The caller binds it to
	// that question, if there is one, and creates the run that carries the answer.
	Answer bool
	// Cancel is true when the person wants the open work stopped. A cancellation may come with
	// a new request: the work is stopped first, and the request is new work.
	Cancel bool
	// Approve and Reject are the person's yes or no to the step that waits for it. The caller
	// binds them to the approval that is open, if there is one.
	Approve, Reject bool
	// Amend is the person changing what is being worked on ("forget the taxi, I will walk"). The caller
	// binds it to the work that is open, if there is any; where there is none, the words are a request.
	Amend bool
	// Suspend and Resume are the person asking the work to wait, and to go on. The caller binds them to the work that is open,
	// or paused; a turn that says both says neither.
	Suspend, Resume bool
	// Repeat is the person asking to hear the open question again (robotelos/robotelos#522). The caller asks it again from what it stored.
	// A yes in the same turn approves nothing: the person asked to hear what they would agree to.
	Repeat bool
	// Status is the person asking how the work is going. It creates nothing and goes with any other act but a stop, which is told by what
	// it stopped.
	Status bool
	// Objective is the interpreter's wording of the request, kept for the log. The
	// planner is given the user's own words, never this: a second intent string that
	// can disagree with the turn is not accepted.
	Objective string
	// Acts are the validated acts, for the facts the narrator receives.
	Acts []Act
}

// Decide turns a validated interpretation into a consequence. It is the only place
// that decides whether a turn creates work, and it does so from the acts.
func Decide(in Interpretation) Outcome {
	out := Outcome{Disposition: in.Disposition, Acts: in.Acts}
	if in.Disposition != Respond {
		out.Acts = nil
		return out // WAIT and SILENT say nothing and create nothing
	}
	for _, a := range in.Acts {
		switch a.Kind {
		case ActRequestWork:
			out.Work, out.Objective = true, a.Objective
		case ActAnswerInput:
			out.Answer = true
		case ActCancelWork:
			out.Cancel = true
		case ActApprove:
			out.Approve = true
		case ActReject:
			out.Reject = true
		case ActAmendWork:
			out.Amend = true
		case ActSuspendWork:
			out.Suspend = true
		case ActResumeWork:
			out.Resume = true
		case ActRepeatQuestion:
			out.Repeat = true
		case ActAskStatus:
			out.Status = true
		}
	}
	if out.Cancel || out.Reject {
		out.Repeat = false // a stop or a no closes the question: there is nothing to repeat
	}
	if out.Repeat {
		out.Approve = false // a yes beside "say that again" is not a yes to a question heard
	}
	if out.Cancel {
		out.Answer = false                     // the open question goes with the work
		out.Approve, out.Reject = false, false // and so does the step that waited for a yes
	}
	if out.Cancel {
		out.Amend = false // a stop is a stop
	}
	if out.Cancel {
		out.Suspend, out.Resume = false, false // a stop wins over waiting
		out.Status = false                     // and tells itself what it stopped
	}
	if out.Suspend && out.Resume {
		out.Suspend, out.Resume = false, false // both in one turn: the code does not guess
	}
	if out.Amend {
		out.Approve, out.Reject = false, false // the change closes the step that waited for a yes
	}
	if out.Work {
		out.Amend = false  // a request is new work; the work that is going on goes on
		out.Answer = false // a new request is not an answer; the open question lapses
	}
	return out
}
