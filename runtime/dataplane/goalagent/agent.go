// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package goalagent connects the conversation protocol to the engine. As a
// protocol agent it classifies a user's message (see package interaction), hands
// requests for work to the engine as runs, and has the narrator write the reply; as
// a capability provider (Reporter) it posts the engine's outcome back into the
// conversation, also written by the narrator.
//
// No text here is hard-coded: every sentence the user reads is written by the
// narrator from facts. The agent answers at once and the work continues in the
// engine, independent of the connection and of this turn: the turn is short, the run
// is durable.
package goalagent

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/internal/obs"
)

// Agent is a protocol agent that turns requests into runs.
type Agent struct {
	Conversations store.Store // to read the conversation's home account
	DB            *sql.DB     // connects as robotelos_app; used to submit runs
	AgentID       string
	// AdmissionsPerMinute is how many new goals one owner may start with this agent within a minute (ADR 0065 decision 6); zero selects
	// engine.DefaultAdmissionsPerMinute.
	AdmissionsPerMinute int
	// Environment is the environment the agent serves (ADR 0063). It goes into every request, so that the work has an owner
	// (ADR 0065: account, environment, agent and the verified principal). Empty where the installation states none.
	Environment string
	// Interpreter classifies turns the router cannot rule out. It is required: without
	// one the agent would have to guess whether a turn is work, so it fails closed.
	Interpreter *interaction.Interpreter
	// Chooser picks which piece of work a wish is about when more than one is open. Without one such a wish is asked about, never guessed.
	// It also reads which option of an open choice an answer means; without one only the label, the id or the number of an option binds.
	Chooser *interaction.Chooser
	// Narrator writes every message of the agent. It is required: no reply is hard-coded.
	Narrator *narrator.Narrator
	// Capabilities are ids shown to the interpreter for orientation while no engine has said what it offers (engine.Offered). They grant
	// nothing.
	Capabilities []string
	// Telemetry is where the agent records its numbers; the zero value selects the process-wide
	// providers, which do nothing without an SDK.
	Telemetry obs.Providers
	// Now is the clock of an answer, from which "tomorrow" is counted; nil selects time.Now.
	Now func() time.Time
	// Log records why a lineage root fell back to the conversation's own id; nil selects slog.Default().
	Log *slog.Logger

	// lineage reads the rollover chain for the lineage root; nil selects the conversation store and the engine runs. Tests set it.
	lineage lineageReader

	once sync.Once
	inst *instruments
}

// Reply implements the protocol server's Agent.
func (a *Agent) Reply(ctx context.Context, history []protocol.Event) (protocol.AgentTurn, error) {
	if len(history) == 0 {
		return protocol.AgentTurn{}, errors.New("goalagent: no message to answer")
	}
	if a.Interpreter == nil || a.Narrator == nil {
		return protocol.AgentTurn{}, errors.New("goalagent: an interpreter and a narrator are required")
	}
	last := history[len(history)-1]
	// text is the person's words, from which values are taken; said is what the interpreter reads, with PhotoNote when the message
	// carries a photo, so that a message that is only a photo is a turn too.
	text, said := firstText(last), turnText(last)
	prior := history[:len(history)-1]

	// 0. A clear answer to an open choice is handled before anything is classified. The
	// server decides whether it applies; the person gets no second question.
	if eff, ok, err := a.answeredChoice(ctx, text, server.OpenChoices(ctx)); err != nil {
		return protocol.AgentTurn{}, err
	} else if ok {
		return protocol.AgentTurn{Answers: &eff}, nil
	}

	// 0b. A question of the assistant that is still open changes what a short turn means ("ok",
	// "at 19:00"), so it is looked up first, and the cheap router stays out of the way.
	account, origin, predecessor, err := a.origin(ctx, last.ConversationID)
	if err != nil {
		return protocol.AgentTurn{}, err
	}
	// The run acts for the principal that sent the message that triggered it, and keeps the path by which they came in.
	origin.Principal, origin.Via = last.Sender, last.Via
	ctx = withOwner(ctx, a.turnOwner(ctx, account, last.ConversationID, last.Sender))
	open, err := engine.OpenInput(ctx, a.DB, account, last.ConversationID, last.Sender)
	if err != nil {
		return protocol.AgentTurn{}, fmt.Errorf("goalagent: look for an open question: %w", err)
	}

	// 0c. So does a step that waits for the person's yes: "yes" and "no" mean something only
	// because it was asked.
	allApprovals, err := engine.OpenApprovals(ctx, a.DB, account, last.ConversationID)
	if err != nil {
		return protocol.AgentTurn{}, fmt.Errorf("goalagent: look for an open approval: %w", err)
	}
	// One piece of work waits for a yes: a yes is about it. Two or more: a yes that names none approves neither, and the person is asked
	// which (below); the interpreter is told about all of them, so that it can tell a yes from small talk.
	var approval *engine.Approval
	if len(allApprovals) == 1 {
		approval = &allApprovals[0]
	}

	// 0c2. So does a step of a plan that waits for values the person did not give: the interpreter is told which, by name.
	obligations, err := engine.OpenObligationsOf(ctx, a.DB, account, last.ConversationID, ownerOf(ctx))
	if err != nil {
		return protocol.AgentTurn{}, fmt.Errorf("goalagent: look for open obligations: %w", err)
	}
	// What the person may change together with an answer: values of steps that have not started. Only while a question is open.
	var changeable []engine.ChangeableValue
	if len(obligations) > 0 {
		if changeable, err = engine.ChangeableValues(ctx, a.DB, account, last.ConversationID); err != nil {
			return protocol.AgentTurn{}, fmt.Errorf("goalagent: look for values that may be changed: %w", err)
		}
	}

	// 0d. Work that waits because the person said so: "go on" is about it.
	paused, err := engine.PausedWork(ctx, a.DB, account, last.ConversationID, ownerOf(ctx))
	if err != nil {
		return protocol.AgentTurn{}, fmt.Errorf("goalagent: look for paused work: %w", err)
	}

	// 0e. What is being worked on decides whether "forget the taxi, I will walk" is a change of it or a request of its own. Work that
	// stopped by itself (a refusal, an outcome that is not known) the person can only drop, and the interpreter is told about it so that
	// "cancel the reservation" can be about it.
	items, err := engine.OpenWorkItems(ctx, a.DB, account, last.ConversationID, ownerOf(ctx))
	if err != nil {
		return protocol.AgentTurn{}, fmt.Errorf("goalagent: look for the open work: %w", err)
	}
	stopped := stoppedOf(items)
	amendable := slices.ContainsFunc(items, engine.WorkItem.Amendable)

	// 1. Cheap and certain: no classification model, no work. The narrator still writes
	// the reply.
	var in interaction.Interpretation
	if r := interaction.Route(interaction.Turn{Text: said}); open == nil && approval == nil && !amendable && paused == nil && len(stopped) == 0 && len(obligations) == 0 && r.Kind == interaction.NoDomainAction {
		if r.Disposition == interaction.Silent {
			return protocol.AgentTurn{Silent: true}, nil
		}
		in = interaction.Interpretation{Format: interaction.Format, Disposition: r.Disposition, Acts: r.Acts}
	} else {
		// 2. One bounded inference. Its failure is returned, so the user sees that the
		// turn failed; it is never turned into an answer or into work.
		var wait interaction.Open
		if open != nil {
			wait.Input = open.Descriptions()
		}
		for _, ap := range allApprovals {
			wait.Approval = append(wait.Approval, ap.Descriptions()...)
		}
		// A question about named values comes first: the work is waiting for exactly them, and a person who says "four people" is
		// answering, not changing the work. Measured against real models, telling the interpreter about both made a small model take
		// the answer for a change (qwen3:8b: 4 of 16 right with both, 15 of 16 without the work), and no prompt rule fixed it
		// reliably. So work that waits for values is left out, and the other work the person may change is told (robotelos/robotelos#855).
		// A handoff is open for days and is no such question: its work can be changed meanwhile.
		wait.Work = changeableWork(items, holding(obligations))
		if paused != nil {
			wait.Paused = pausedOf(items)
		}
		wait.Stopped = stopped
		goals, err := engine.GoalViews(ctx, a.DB, account, last.ConversationID, last.Sender, ownerOf(ctx))
		if err != nil {
			return protocol.AgentTurn{}, fmt.Errorf("goalagent: look for the goals: %w", err)
		}
		wait.Goals = knownGoals(goals)
		wait.Fields = openFields(obligations)
		wait.Known = knownFields(changeable)
		if in, err = a.Interpreter.InterpretWith(ctx, said, interpreterHistory(prior), a.offered(ctx), wait); err != nil {
			return protocol.AgentTurn{}, fmt.Errorf("goalagent: interpret the turn: %w", err)
		}
	}
	out := interaction.Decide(in)
	// A yes that was not typed (spoken, or of a modality or content that cannot be read) approves a step only when it follows the whole
	// question, heard in full (robotelos/robotelos#522); it is checked once the approval it is about is known, below. A no is taken however
	// it came: it never sends anything.
	spoken := out.Approve && !out.Reject && len(allApprovals) > 0 && !typed(last)
	spokenOutcome := ""

	// 3. The facts the narrator may speak from.
	facts := []narrator.Fact{{ID: "f1", Kind: narrator.KindUserMessage, Data: map[string]any{"text": said}}}
	var require []string
	for i, act := range out.Acts {
		if act.Kind == interaction.ActRequestWork || act.Kind == interaction.ActAnswerInput || act.Kind == interaction.ActAmendWork || act.Kind == interaction.ActSuspendWork || act.Kind == interaction.ActResumeWork {
			continue
		}
		if act.Kind == interaction.ActRepeatQuestion {
			// The repeat is posted on its own, marked (below); the act as a fact would invite an unmarked copy of the question.
			continue
		}
		if act.Kind == interaction.ActAskStatus {
			continue // answered from the ledger (goalStatus), once the other wishes of the turn are recorded
		}
		if act.Kind == interaction.ActApprove || act.Kind == interaction.ActReject {
			// A yes or a no is carried out below when something waits for it; where nothing does it
			// is no more than an acknowledgement.
			if approval != nil || len(allApprovals) > 1 {
				continue
			}
			act.Kind = interaction.ActAcknowledgement
		}
		d := map[string]any{"kind": act.Kind}
		if act.Question != "" {
			d["question"] = act.Question
		}
		facts = append(facts, narrator.Fact{ID: fmt.Sprintf("a%d", i+1), Kind: narrator.KindUserAct, Data: d})
	}

	// 4. Only a request for work creates anything durable. The planner is given the
	// user's own words, never the interpreter's restatement.
	req := engine.Request{
		AccountID: account, ConversationID: last.ConversationID, TriggerEventID: last.EventID, AgentID: a.AgentID, Environment: a.Environment, AdmissionsPerMinute: a.AdmissionsPerMinute, Text: requestText(text, said), Origin: origin,
	}
	// A wish that is about one piece of work (stop, wait, go on) while several are open: which one is decided before anything is recorded.
	runID := ""
	// A stop, a wait or a go-on is told by the engine, also when it is asked which work it is about: such a turn carries no question.
	wish := out.Cancel || out.Suspend || out.Resume
	if wish {
		act := interaction.ActCancelWork
		switch {
		case out.Cancel:
		case out.Suspend:
			act = interaction.ActSuspendWork
		default:
			act = interaction.ActResumeWork
		}
		id, which, err := a.resolveWork(ctx, account, last.ConversationID, text, prior, act, nil)
		if err != nil {
			return protocol.AgentTurn{}, err
		}
		if which != nil {
			facts = append(facts, *which)
			out.Cancel, out.Suspend, out.Resume = false, false, false
		}
		runID = id
	}
	// A person who asks to stop is not answering a question: the open question goes with the
	// work. The engine, which owns the progress of a run, decides what stopping means for it;
	// here the wish is only recorded. If nothing is running, the person is told so.
	// When the stop is recorded the engine tells the person what was stopped, so this turn says nothing more (found live: the model asserted
	// CANCELLED for the act "I will stop", the narrator refused it, and the person read "The agent could not answer" after every stop).
	stopTold := false
	if out.Cancel {
		cancelled, err := a.cancel(ctx, req, open, runID)
		if err != nil {
			return protocol.AgentTurn{}, err
		}
		facts = append(facts, cancelled...)
		stopTold = len(cancelled) == 0
	}
	// A wish to wait, or to go on, is recorded for the run; the engine applies it and tells the person. Where there is nothing to wait
	// or to go on, the person is told so.
	// When it is recorded the engine tells the person (it reports the pause and the go-on), so this turn says nothing more: a second reply
	// would repeat the question that is open, or contradict the report.
	pauseTold := false
	answerTold := false
	if out.Suspend || out.Resume {
		more, err := a.pause(ctx, req, out.Resume, runID)
		if err != nil {
			return protocol.AgentTurn{}, err
		}
		facts = append(facts, more...)
		pauseTold = len(more) == 0
	}
	// The person's yes or no is recorded for the approval that is open; the engine decides what it
	// means. The agent says nothing of its own when it has: the next thing the person hears is the
	// result, or that the work did not go on, from the run.
	decided := false
	if (out.Approve || out.Reject) && len(allApprovals) > 1 {
		// Several pieces of work wait for a yes: which one the person means is decided before anything is recorded.
		act := interaction.ActApprove
		if out.Reject {
			act = interaction.ActReject
		}
		only := map[string]bool{}
		byRun := map[string]*engine.Approval{}
		for i := range allApprovals {
			only[allApprovals[i].RunID] = true
			byRun[allApprovals[i].RunID] = &allApprovals[i]
		}
		id, which, err := a.resolveWork(ctx, account, last.ConversationID, text, prior, act, only)
		if err != nil {
			return protocol.AgentTurn{}, err
		}
		if which != nil {
			facts = append(facts, *which)
		} else {
			approval = byRun[id]
		}
	}
	// A yes that was not typed, for the approval it is about: heard in full, it is recorded as a typed one. Otherwise nothing is approved,
	// and the whole question is asked again, at most maxReasks times; after that the person is told that nothing was approved.
	unheard, reasked := false, false
	// A yes from anybody but the starter is refused below (ErrNotYourWork), as it always was: it is not checked and asks nothing again.
	starter := false
	if spoken && approval != nil {
		switch err := engine.RequireStarter(ctx, a.DB, account, approval.RunID, last.Sender); {
		case err == nil:
			starter = true
		case !errors.Is(err, engine.ErrNotYourWork):
			return protocol.AgentTurn{}, fmt.Errorf("goalagent: look up who started the work: %w", err)
		}
	}
	if spoken && approval != nil && starter && approval.EndsSomething() {
		// A cancel is not agreed to by voice in the first release (design-cancel-with-approval.md, decision 4): nothing is approved, the
		// question stays open, and the person is told that they can agree in writing. A spoken no declines as any.
		unheard, spokenOutcome = true, spokenGaveUp
		facts = append(facts, narrator.Fact{ID: gaveUpID, Kind: narrator.KindSpokenYesGaveUp, Data: map[string]any{}})
		require = []string{narrator.AssertSpokenYesGaveUp}
	} else if spoken && approval != nil && starter {
		check, err := a.checkSpokenYes(ctx, account, last, *approval)
		if err != nil {
			return protocol.AgentTurn{}, err
		}
		switch {
		case check.heard:
			spokenOutcome = spokenHeard
		case check.reask != "":
			unheard, reasked, spokenOutcome = true, true, spokenUnheard
			if !check.posted {
				if err := a.askAgain(ctx, account, last, prior, *approval, check.reask, narrator.KindApprovalAskedAgain); err != nil {
					return protocol.AgentTurn{}, err
				}
			}
		default:
			unheard, spokenOutcome = true, spokenGaveUp
			// A closed fact: nothing of the approval and no words of the person.
			facts = append(facts, narrator.Fact{ID: gaveUpID, Kind: narrator.KindSpokenYesGaveUp, Data: map[string]any{}})
			require = []string{narrator.AssertSpokenYesGaveUp}
		}
	}
	// A request to hear the open question again (robotelos/robotelos#522): the question is repeated, marked, as a message of its own, or
	// the person is asked which question they mean. The open questions the repeat (or the question which) covers are not asked again with
	// the reply; every other open question is, as for any turn.
	repeated := false
	openLeft := obligations // the open questions this turn may still ask
	if out.Repeat {
		which, posted, covered, err := a.repeatQuestion(ctx, account, last, prior, allApprovals, obligations, out.Answer)
		if err != nil {
			return protocol.AgentTurn{}, err
		}
		if which != nil {
			facts = append(facts, *which)
		}
		repeated = posted
		openLeft = slices.DeleteFunc(slices.Clone(obligations), func(o engine.Obligation) bool { return covered[o.ID] })
		if !posted && which == nil && len(obligations) == 0 {
			// Nothing of the sender's to repeat (another member's question): as for another member's yes, no more than an acknowledgement.
			// Its id is not of the form of an act's (a1 to a8).
			facts = append(facts, narrator.Fact{ID: repeatAckID, Kind: narrator.KindUserAct, Data: map[string]any{"kind": interaction.ActAcknowledgement}})
		}
	}
	if (out.Approve || out.Reject) && approval != nil && !unheard {
		decision := engine.DecisionApprove
		if out.Reject {
			decision = engine.DecisionReject
		}
		_, err := engine.RequestApproval(ctx, a.DB, engine.ApprovalDecision{
			AccountID: account, ConversationID: last.ConversationID, TriggerEventID: last.EventID, Decision: decision, WaitID: approval.ID, By: last.Sender,
		})
		switch {
		case err == nil:
			decided = true
		case errors.Is(err, engine.ErrNothingToApprove), errors.Is(err, engine.ErrNotYourWork):
			// Another person's yes is not the starter's: it is no more than an acknowledgement, and the run goes on waiting.
			// It lapsed or was closed in the meantime: the run has told the person, or will.
			facts = append(facts, narrator.Fact{ID: "a9", Kind: narrator.KindUserAct, Data: map[string]any{"kind": interaction.ActAcknowledgement}})
		default:
			return protocol.AgentTurn{}, fmt.Errorf("goalagent: record the decision: %w", err)
		}
	}
	// A change of what is going on is recorded for the run; the engine decides how the plan is revised.
	// Without work there is nothing to change, and the words are a request of their own.
	// A change is about one piece of work: with several open, which one is decided before anything is recorded.
	amendRun, unchanged := "", "" // the run a change is about, and the run that could not be changed
	asksWhich := false            // the turn asks which work a change is about: the open question waits, so that the person is asked one thing
	held := holding(obligations)
	if out.Amend && (len(held) > 0 || len(aboutOf(obligations, resolveAnswerNames(answerValues(in), obligations), nil)) > 0) {
		// While a question is open the plan of its work waits as a whole and is not planned again: values are changed by name, and a turn
		// that changes that work is asked about again. Other work is changed as at any time, and the question stays open. The question of a
		// handoff holds nothing; a value for it is an answer all the same, whatever the turn was taken for.
		out.Amend = false
		var which *narrator.Fact
		// Values on it are what the person gave to what is asked (measured: a model writes them there for "four, no wait, five").
		out.Answer = out.Answer || len(answerValues(in)) > 0
		if !out.Answer && len(changeableWork(items, held)) > 0 {
			id, asked, err := a.resolveChange(ctx, account, last.ConversationID, text, prior, items)
			if err != nil {
				return protocol.AgentTurn{}, err
			}
			waits := slices.ContainsFunc(held, func(o engine.Obligation) bool { return o.RunID == id })
			which, amendRun, out.Amend = asked, id, asked == nil && !waits
		}
		if which != nil {
			facts, asksWhich = append(facts, *which), true
		}
	} else if out.Amend && amendable {
		id, which, err := a.resolveChange(ctx, account, last.ConversationID, text, prior, items)
		if err != nil {
			return protocol.AgentTurn{}, err
		}
		if which != nil {
			facts = append(facts, *which)
			out.Amend = false
		}
		amendRun = id
	}
	if out.Amend {
		if amendRun == "" {
			out.Work = true
		} else if _, err := engine.RequestReplan(ctx, a.DB, engine.ReplanRequest{
			AccountID: account, ConversationID: last.ConversationID, TriggerEventID: last.EventID, Words: text, By: last.Sender, RunID: amendRun, Owner: ownerOf(ctx),
		}); err == nil {
			facts = append(facts, workAccepted("w2"))
		} else if errors.Is(err, engine.ErrNothingToChange) || errors.Is(err, engine.ErrNotYourWork) {
			// The goal cannot be changed now: another change of it is still being taken in, or somebody else asked for it. A change is no
			// request of its own, so the person is told how that goal stands.
			unchanged = amendRun
		} else {
			return protocol.AgentTurn{}, fmt.Errorf("goalagent: record the change: %w", err)
		}
	}
	var partialKeys map[string]string // the refs and keys of the guesses the question asked again after a partial answer asks (issue #522)
	// The guesses a spoken answer takes are judged by what the person heard of the question (issue #522, part 3b); nil for a typed answer.
	// An answer that comes with a request to repeat the question takes no guess its words do not show, typed or spoken.
	guesses := a.spokenGuessesFor(account, last, out.Repeat, obligations)
	switch {
	case out.Answer && len(obligations) > 0 && open == nil:
		// The values the person gave go to the steps that wait for them. What is still missing is asked again; a step that
		// has all it needs goes on with the same Goal, and nothing is planned again.
		answers, changes := splitChanges(resolveAnswerNames(answerValues(in), obligations), changeable)
		var recorded, refused bool
		var more []narrator.Fact
		var err error
		recorded, refused, more, partialKeys, err = a.answerObligations(ctx, account, last, obligations, answers, changeTexts(changes), guesses)
		if err != nil {
			return protocol.AgentTurn{}, err
		}
		if guesses != nil && guesses.gaveUp {
			// A closed fact: nothing of the guess and no words of the person.
			more = append(more, narrator.Fact{ID: guessGaveUpID, Kind: narrator.KindGuessSpokenGaveUp, Data: map[string]any{}})
			require = append(require, narrator.AssertGuessSpokenGaveUp)
		}
		if recorded {
			a.waitState(ctx, "resolved")
		}
		// What the engine will refuse it asks again itself: the answer is not acknowledged.
		if recorded && !refused {
			facts = append(facts, workAccepted("w1"))
		}
		if recorded || refused {
			// An answer that completes what was asked is followed by the work itself and its result, which the engine reports: the
			// acknowledgement adds nothing, and found live it was the turn the narrator model most often got wrong (it asserted a new
			// question for the person's own answer, and the person read that the agent could not answer).
			answerTold = len(more) == 0
		}
		facts = append(facts, more...)
	case out.Answer && open != nil:
		// The answer is planned together with the request it answers. A question that was
		// closed in the meantime (answered, replaced, lapsed) leaves the words as a request of
		// their own: the planner will ask again if they are not enough.
		// No lineage root is looked for: the question belongs to a run of this conversation, whose stored root the engine keeps.
		_, _, err := engine.SubmitAnswer(ctx, a.DB, *open, req)
		switch {
		case err == nil:
			a.waitState(ctx, "resolved")
			facts = append(facts, workAccepted("w1"))
		case errors.Is(err, engine.ErrWaitClosed), errors.Is(err, engine.ErrNotYourWork):
			// A question that is not the sender's (only its starter answers it) is, for them, no question: their words are their own request.
			out.Work = true
		default:
			return protocol.AgentTurn{}, fmt.Errorf("goalagent: submit the answer: %w", err)
		}
	case out.Answer:
		out.Work = true // nothing was asked: the words are a request, and the planner asks if they are not enough
	}
	if out.Work {
		// The lineage root is looked for only when a run is submitted (design-cancel-with-approval.md 3.6), and before the question is
		// closed: a failed read fails the turn and leaves the question open.
		root, err := lineageRoot(ctx, a.lineageReader(), a.log(), account, last.ConversationID, predecessor)
		if err != nil {
			return protocol.AgentTurn{}, err
		}
		req.LineageRoot = root
		// Someone who asks for something else is not answering: the question lapses.
		if open != nil && !out.Answer {
			// Another member's question is not the sender's to put aside (ErrNotYourWork): it stays open.
			if err := engine.CancelWait(ctx, a.DB, account, last.ConversationID, open.ID, last.Sender); err != nil && !errors.Is(err, engine.ErrNotYourWork) {
				return protocol.AgentTurn{}, fmt.Errorf("goalagent: close the open question: %w", err)
			}
		}
		switch _, _, err := engine.Submit(ctx, a.DB, req); {
		case errors.Is(err, engine.ErrAdmissionRate):
			// The person started as many goals as the rate allows within a minute: nothing was started, and the person is told so.
			facts = append(facts, workLimit("w1"))
		case errors.Is(err, engine.ErrNoOwner):
			facts = append(facts, workNoOwner("w1"))
		case err != nil:
			return protocol.AgentTurn{}, fmt.Errorf("goalagent: submit the run: %w", err)
		default:
			facts = append(facts, workAccepted("w1"))
		}
	}
	// How the goals stand is read last, so that it tells what the turn itself recorded (robotelos/robotelos#855).
	if out.Status || unchanged != "" {
		status, err := a.goalStatus(ctx, account, last, prior, unchanged)
		if err != nil {
			return protocol.AgentTurn{}, err
		}
		facts, require = append(facts, status), append(require, narrator.AssertGoalStatus)
	}
	// A turn that is none of those leaves the question open, and the person hears it again with the reply.
	if len(facts) > 1 && !out.Repeat {
		// The turn has something of its own to say: a question that is open for days is not put again with each of them.
		openLeft = slices.DeleteFunc(slices.Clone(openLeft), func(o engine.Obligation) bool { return o.Handoff && !o.Untold(last.EventID) })
	}
	untold := untoldObligations(openLeft, last.EventID)
	handover := len(untold) == 1 && untold[0].Handoff
	if handover {
		openLeft = untold // told alone and whole
	}
	var openKeys map[string]string // the refs and keys of the guesses the open question asks, when the turn asks it (issue #522)
	asking := len(openLeft) > 0 && open == nil && !asksWhich && !out.Answer && !out.Work && !out.Cancel && !out.Approve && !out.Reject && !out.Amend && !out.Suspend && !out.Resume
	if asking {
		asked, keys := stillAskingRefs(openLeft)
		if handover {
			asked = handedOver(asked, untold[0])
		}
		facts, openKeys = append(facts, asked...), keys
	}
	// A question whose report could not be told (design-lost-question.md, L1b) is told with this turn, whatever the person said: a
	// request, small talk, or words that were not for the assistant. Not with an answer, a stop, a wait, a go-on or a yes or no: the
	// engine speaks after those, and the question is part of what it says or goes with the work.
	carry := len(untold) > 0 && !wish && !out.Answer && !decided && !pauseTold && !stopTold && !answerTold
	if carry && !asking {
		asked, keys := stillAskingRefs(untold)
		if handover {
			asked = handedOver(asked, untold[0])
		}
		facts, openKeys = append(facts, asked...), keys
	}
	a.interpreted(ctx, turnOutcome(out, spokenOutcome))
	guesses.count(ctx)
	// A guess not taken must be asked again, and said, by the reply (issue #522, part 3b): the reply is written until it asks it, or the
	// turn fails and is tried again.
	mustAsk := guesses.mustAsk(partialKeys)
	if len(mustAsk) > 0 {
		require = append(require, narrator.AssertNeedsInput)
	}
	// A spoken yes that approved nothing is always told: the person must not take silence for a yes that was taken. The question asked
	// again tells it; the turn adds a reply only for what else it carries. So is a guess a spoken answer did not take.
	gaveUp := spokenOutcome == spokenGaveUp || guesses.held()
	quiet := !gaveUp && !out.Status && (out.Disposition != interaction.Respond || (decided && !out.Work) || ((pauseTold || stopTold || answerTold) && !out.Work) ||
		((reasked || repeated) && len(facts) == 1))
	if quiet && !carry {
		return protocol.AgentTurn{Silent: true}, nil
	}

	// 5. The reply is written by the narrator and checked against the facts. If the model
	// is unavailable the turn fails; nothing is invented. A reply that must tell that a spoken yes approved nothing and does
	// not is written again, and fails the turn if it still does not.
	// A reply that asked a withheld guess again without stating it was posted as the agent's own message (below): a turn processed again
	// finds it and writes nothing more.
	var confirm []string // the refs of the withheld guesses the reply must state and quote
	if len(mustAsk) > 0 {
		if posted, err := a.hasEvent(ctx, account, last.ConversationID, guessReaskEventID(last.EventID)); err != nil || posted {
			return protocol.AgentTurn{Silent: true}, err
		}
		for ref, k := range partialKeys {
			if slices.Contains(mustAsk, k) {
				confirm = append(confirm, ref)
			}
		}
		slices.Sort(confirm)
	}
	openAsked := true // the open question was given to the narrator
	msg, err := a.Narrator.Compose(ctx, narrator.Input{Facts: facts, History: narratorHistory(prior), Require: require, Confirm: confirm})
	if err != nil && carry && ctx.Err() == nil {
		// The turn that carries the question could not be written: it is written once more without it, and the question stays untold
		// for the next turn. A turn that would have been silent without it stays silent.
		carry = false
		if quiet {
			return protocol.AgentTurn{Silent: true}, nil
		}
		openAsked = false // written without it: the reply asks to confirm nothing of it
		msg, err = a.Narrator.Compose(ctx, narrator.Input{Facts: withoutFact(facts, stillAskingID), History: narratorHistory(prior), Require: require, Confirm: confirm})
	}
	if err != nil {
		return protocol.AgentTurn{}, fmt.Errorf("goalagent: write the reply: %w", err)
	}
	// The reply asks the question: it is marked told, as close to the post as this turn comes (the server commits the reply after
	// Reply returns). If that commit is lost, the same message is processed again and its reply asks again (Obligation.Untold).
	if carry && asksFor(msg, stillAskingID) {
		a.markTold(ctx, account, untold, last.EventID)
	}
	turn := say(msg.Text)
	// Only the guesses the reply asks for and states, with a passage found in its text, are flagged: the voice gateway then reports what
	// the person heard of it.
	turn.AsksConfirmation = confirmationFor(msg, partialKeys, openKeys, openAsked)
	var unstated []string
	for _, k := range mustAsk {
		if !slices.Contains(turn.AsksConfirmation, k) {
			unstated = append(unstated, k)
		}
	}
	if len(unstated) > 0 {
		// The reply asks the question again (NEEDS_INPUT is required) but does not state a withheld guess, also when written again. It is
		// not an ordinary reply: it is posted as the agent's own message under an id derived from the answer, marked only with the guesses
		// it states, and hearGuesses takes it as the latest question of every open guess it does not list, not heard for it, and counts it
		// as a reply to a spoken message. The person still gets the question; the guess is taken from no spoken answer after it.
		a.log().WarnContext(ctx, "goalagent: the reply does not state a guess a spoken answer did not take; posted, and that guess is not taken by voice",
			"conversation", last.ConversationID, "unstated_keys", len(unstated), "quoted_refs", msg.QuotedRefs(), "attempts", msg.Attempts)
		if err := a.post(ctx, "the question of guessed values", account, last.ConversationID, guessReaskEventID(last.EventID), protocol.MessageContent{
			Parts: turn.Parts, Agent: &protocol.AgentRef{AgentID: a.AgentID}, AsksConfirmation: turn.AsksConfirmation,
		}); err != nil {
			return protocol.AgentTurn{}, err
		}
		return protocol.AgentTurn{Silent: true}, nil
	}
	return turn, nil
}

// workAccepted is the fact that work was started. It carries no request: the plan has not been
// checked yet, so the acknowledgement may say only that the matter is being looked at, and a
// request in the fact would invite the narrator to promise it.
func workAccepted(id string) narrator.Fact {
	return narrator.Fact{ID: id, Kind: narrator.KindWorkAccepted, Data: map[string]any{}}
}

// interpreterHistory turns earlier messages into what the interpreter may see.
func interpreterHistory(events []protocol.Event) []interaction.HistoryItem {
	var out []interaction.HistoryItem
	for _, e := range events {
		var c protocol.MessageContent
		if json.Unmarshal(e.Content, &c) != nil {
			continue
		}
		out = append(out, interaction.HistoryItem{FromUser: c.Agent == nil, Text: turnText(e)})
	}
	return out
}

// narratorHistory is the same context, in the narrator's type.
func narratorHistory(events []protocol.Event) []narrator.HistoryItem {
	var out []narrator.HistoryItem
	for _, h := range interpreterHistory(events) {
		out = append(out, narrator.HistoryItem{FromUser: h.FromUser, Text: h.Text})
	}
	return out
}

// Resume implements the protocol server's Agent. Nothing here asks for approval yet.
func (a *Agent) Resume(context.Context, []protocol.Event, protocol.ApprovalRequest, bool) (protocol.AgentTurn, error) {
	return protocol.AgentTurn{}, errors.New("goalagent: approvals are not supported yet")
}

func say(s string) protocol.AgentTurn {
	return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart(s)}}
}

// typed says whether a message was typed: its content reads as a message, and the server stamped no modality on it. A spoken message, a
// modality this agent does not know, and content that cannot be read are not typed.
func typed(e protocol.Event) bool {
	raw := bytes.TrimSpace(e.Content)
	if len(raw) == 0 || raw[0] != '{' {
		return false
	}
	var c protocol.MessageContent
	if json.Unmarshal(raw, &c) != nil {
		return false
	}
	return c.Modality == ""
}

// PhotoNote is what the interpreter and the planner read for a photo the person shared with a message (ADR 0057 decision 1): that
// there is one, never its bytes. photos.read reads it.
const PhotoNote = "[shared a photo]"

// turnText is the text of a message as the interpreter reads it: its first text, and PhotoNote when it carries a photo. A value taken
// from the person's words is read from firstText, which never holds the note.
func turnText(e protocol.Event) string {
	text := firstText(e)
	var c protocol.MessageContent
	if json.Unmarshal(e.Content, &c) != nil || !protocol.HasPhoto(c.Parts) {
		return text
	}
	if text == "" {
		return PhotoNote
	}
	return text + " " + PhotoNote
}

// requestText is the request the planner plans and grounds values in: the person's words, or the turn when the message is only a photo,
// so that the planner knows there is one. The note then grounds nothing: no capability takes it as a value.
func requestText(text, turn string) string {
	if strings.TrimSpace(text) == "" {
		return turn
	}
	return text
}

func firstText(e protocol.Event) string {
	var c protocol.MessageContent
	if json.Unmarshal(e.Content, &c) != nil {
		return ""
	}
	for _, p := range c.Parts {
		if p.Text != nil {
			return *p.Text
		}
	}
	return ""
}

// originOf is the origin of a run in a conversation: its channel, caller class and labels, and the principal of the
// message that triggered the run.
func originOf(c protocol.ConversationContent, principal string) engine.Origin {
	return engine.Origin{Channel: c.Channel, CallerClass: c.CallerClass, Labels: c.Labels, Principal: principal}
}

func (a *Agent) lineageReader() lineageReader {
	if a.lineage != nil {
		return a.lineage
	}
	return storeLineage{conversations: a.Conversations, db: a.DB}
}

// offered are the ids the interpreter is shown: what the engine offers, or Capabilities when that is not known. A turn is answered either way.
func (a *Agent) offered(ctx context.Context) []string {
	ids, err := engine.Offered(ctx, a.DB)
	if err != nil {
		a.log().Warn("what the engine offers could not be read", "error", err)
	}
	if ids == nil {
		return a.Capabilities
	}
	return ids
}

func (a *Agent) log() *slog.Logger {
	if a.Log != nil {
		return a.Log
	}
	return slog.Default()
}

func (a *Agent) origin(ctx context.Context, conversationID string) (account string, origin engine.Origin, predecessor string, err error) {
	// The origin is read before the account is known: it is the account.
	err = a.Conversations.View(store.AsSystem(ctx), conversationID, func(r store.Reader) error {
		ev, ok := r.Latest(protocol.TypeConversation, "")
		if !ok {
			return errors.New("the conversation has no conversation event")
		}
		var c protocol.ConversationContent
		if err := json.Unmarshal(ev.Event.Content, &c); err != nil {
			return fmt.Errorf("read the conversation event: %w", err)
		}
		account, origin, predecessor = c.HomeAccount, originOf(c, ""), c.Predecessor
		return nil
	})
	if err != nil {
		return "", engine.Origin{}, "", fmt.Errorf("goalagent: read the account of %s: %w", conversationID, err)
	}
	if account == "" {
		return "", engine.Origin{}, "", fmt.Errorf("goalagent: %s has no home account", conversationID)
	}
	return account, origin, predecessor, nil
}

// Acknowledge implements server.Acknowledger: the narrator words the reply to an answer
// the server applied, so the person, and the other modality, is told what was chosen.
func (a *Agent) Acknowledge(ctx context.Context, history []protocol.Event, e protocol.AnswerEffect) (protocol.AgentTurn, error) {
	if a.Narrator == nil || len(history) == 0 {
		return protocol.AgentTurn{}, errors.New("goalagent: no narrator or no message to acknowledge")
	}
	last := history[len(history)-1]
	facts := []narrator.Fact{
		{ID: "f1", Kind: narrator.KindUserMessage, Data: map[string]any{"text": firstText(last)}},
		{ID: "a1", Kind: narrator.KindUserAct, Data: map[string]any{"kind": "CHOICE_ANSWERED", "selected": e.Label}},
	}
	msg, err := a.Narrator.Compose(ctx, narrator.Input{Facts: facts, History: narratorHistory(history[:len(history)-1])})
	if err != nil {
		return protocol.AgentTurn{}, fmt.Errorf("goalagent: write the acknowledgement: %w", err)
	}
	return say(msg.Text), nil
}

var _ server.Acknowledger = (*Agent)(nil)

// cancel records the wish to stop the work of the conversation and closes the question that is
// open. It returns the facts the narrator may add: that nothing was running, or that the open
// question was dropped. When a run is stopped, its report comes from the engine.
// pause records the wish to let the work wait, or to go on with it. The engine tells the person when it has applied it; when there is
// nothing to wait or to go on (or the work is another person's) the person is told that nothing is running.
func (a *Agent) pause(ctx context.Context, req engine.Request, resume bool, runID string) ([]narrator.Fact, error) {
	pr := engine.PauseRequest{AccountID: req.AccountID, ConversationID: req.ConversationID, TriggerEventID: req.TriggerEventID, Reason: req.Text, By: req.Origin.Principal, RunID: runID, Owner: ownerOf(ctx)}
	var err error
	if resume {
		_, err = engine.RequestResume(ctx, a.DB, pr)
	} else {
		_, err = engine.RequestSuspend(ctx, a.DB, pr)
	}
	switch {
	case err == nil:
		return nil, nil
	case errors.Is(err, engine.ErrNothingToPause), errors.Is(err, engine.ErrNothingToResume), errors.Is(err, engine.ErrNotYourWork), errors.Is(err, engine.ErrNoSuchWork):
		return []narrator.Fact{{ID: "p1", Kind: narrator.KindWorkNone, Data: map[string]any{"reason": "NOTHING_RUNNING"}}}, nil
	default:
		return nil, fmt.Errorf("goalagent: record the wish to wait or to go on: %w", err)
	}
}

func (a *Agent) cancel(ctx context.Context, req engine.Request, open *engine.Wait, runID string) ([]narrator.Fact, error) {
	_, err := engine.RequestAbandon(ctx, a.DB, engine.AbandonRequest{
		AccountID: req.AccountID, ConversationID: req.ConversationID, TriggerEventID: req.TriggerEventID, Reason: req.Text, By: req.Origin.Principal, RunID: runID, Owner: ownerOf(ctx),
	})
	stopped := err == nil
	// Work that another person started is not this person's to stop: for them nothing is running.
	if err != nil && !errors.Is(err, engine.ErrNothingToCancel) && !errors.Is(err, engine.ErrNotYourWork) && !errors.Is(err, engine.ErrNoSuchWork) {
		return nil, fmt.Errorf("goalagent: record the wish to stop: %w", err)
	}
	if stopped {
		count(ctx, a.instruments().stops, obs.KeyOutcome.String("requested"))
	} else {
		count(ctx, a.instruments().stops, obs.KeyOutcome.String("nothing_running"))
	}
	if open != nil {
		// A question that another member was asked is not this person's to stop: for them nothing was asked.
		switch err := engine.CancelWait(ctx, a.DB, req.AccountID, req.ConversationID, open.ID, req.Origin.Principal); {
		case errors.Is(err, engine.ErrNotYourWork):
			open = nil
		case err != nil:
			return nil, fmt.Errorf("goalagent: close the open question: %w", err)
		}
	}
	if open != nil {
		a.waitState(ctx, "cancelled")
		if !stopped {
			return []narrator.Fact{{ID: "c1", Kind: narrator.KindWorkCancelled, Data: map[string]any{"objective": open.Request, "effects": []any{}}}}, nil
		}
	}
	if !stopped {
		return []narrator.Fact{{ID: "c1", Kind: narrator.KindWorkNone, Data: map[string]any{"reason": "NOTHING_RUNNING"}}}, nil
	}
	return nil, nil
}

// resolveWork says which piece of work a wish (a stop, a wait, a go-on) is about. With one candidate, or none, the engine decides as it
// always did and no run is named. With several, a small second question picks one (interaction.Chooser); an answer of "none", or no
// chooser at all, asks the person which, and nothing is recorded. It returns either a run id or a fact for the narrator.
func (a *Agent) resolveWork(ctx context.Context, account, conversation, text string, prior []protocol.Event, act string, only map[string]bool) (string, *narrator.Fact, error) {
	items, err := engine.OpenWorkItems(ctx, a.DB, account, conversation, ownerOf(ctx))
	if err != nil {
		return "", nil, fmt.Errorf("goalagent: look for the open work: %w", err)
	}
	var candidates []interaction.Candidate
	byRef := map[string]engine.WorkItem{}
	for _, it := range items {
		if only != nil && !only[it.RunID] || !candidateFor(act, it) {
			continue
		}
		candidates = append(candidates, interaction.Candidate{Ref: it.Ref, Objective: it.Objective, Status: it.Status})
		byRef[it.Ref] = it
	}
	if len(candidates) < 2 {
		count(ctx, a.instruments().resolutions, obs.KeyOutcome.String("single"))
		return "", nil, nil
	}
	which := func() (string, *narrator.Fact, error) {
		count(ctx, a.instruments().resolutions, obs.KeyOutcome.String("asked"))
		works := make([]string, len(candidates))
		for i, c := range candidates {
			works[i] = c.Objective
		}
		return "", &narrator.Fact{ID: "k1", Kind: narrator.KindWhichWork, Data: map[string]any{"works": works}}, nil
	}
	if a.Chooser == nil {
		return which()
	}
	ref, err := a.Chooser.Choose(ctx, text, interpreterHistory(prior), act, candidates)
	if err != nil {
		return "", nil, fmt.Errorf("goalagent: choose the work the wish is about: %w", err)
	}
	if ref == "" {
		return which()
	}
	count(ctx, a.instruments().resolutions, obs.KeyOutcome.String("chosen"))
	return byRef[ref].RunID, nil, nil
}

// resolveChange is resolveWork for a change of the plan of one of the items. The only one that can be changed is named too, so that a
// change of it that is refused is told as what it is.
func (a *Agent) resolveChange(ctx context.Context, account, conversation, text string, prior []protocol.Event, items []engine.WorkItem) (string, *narrator.Fact, error) {
	id, which, err := a.resolveWork(ctx, account, conversation, text, prior, interaction.ActAmendWork, nil)
	if i := slices.IndexFunc(items, engine.WorkItem.Amendable); id == "" && which == nil && err == nil && i >= 0 {
		id = items[i].RunID
	}
	return id, which, err
}

// candidateFor says whether a piece of open work is a candidate for a wish. Work that stopped by itself is a candidate for a stop
// (robotelos/robotelos#291), and work that stopped revisable also for a change of its plan, with the engine's own filter
// (engine.WorkItem.Amendable, robotelos/robotelos#293): one active run and one revisable run make a choice, never a silent pick.
func candidateFor(act string, it engine.WorkItem) bool {
	switch act {
	case interaction.ActCancelWork:
		return true
	case interaction.ActAmendWork:
		return it.Amendable()
	case interaction.ActSuspendWork:
		return it.Status == "ACTIVE"
	case interaction.ActResumeWork:
		return it.Status == "SUSPENDED"
	}
	return it.Status != "PAUSED"
}

// changeableWork is the work whose plan the person may change now, in its own words: what the engine lets them change
// (engine.WorkItem.Amendable), without the work that waits for values.
func changeableWork(items []engine.WorkItem, obligations []engine.Obligation) []string {
	var out []string
	for _, it := range items {
		if it.Amendable() && !slices.ContainsFunc(obligations, func(o engine.Obligation) bool { return o.RunID == it.RunID }) {
			out = append(out, it.Objective)
		}
	}
	return out
}

// pausedOf is the work that waits because the person said so.
func pausedOf(items []engine.WorkItem) []string {
	var out []string
	for _, it := range items {
		if it.Status == "SUSPENDED" {
			out = append(out, it.Objective)
		}
	}
	return out
}

// stoppedOf is the work that stopped by itself and can only be dropped: a run that stopped revisable is not in it, it is shown to the
// interpreter as open work, so that the person's change of it is an amendment (robotelos/robotelos#293).
func stoppedOf(items []engine.WorkItem) []string {
	var stopped []string
	for _, it := range items {
		if it.Status == "PAUSED" && !it.Revisable {
			stopped = append(stopped, it.Objective)
		}
	}
	return stopped
}
