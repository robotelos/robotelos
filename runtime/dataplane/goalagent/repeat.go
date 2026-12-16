// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/internal/obs"
)

// A person who asks to hear the open question again (interaction.ActRepeatQuestion, robotelos/robotelos#522) gets the whole question
// again, written by the narrator from what is stored, and marked as the question is: an approval question with asks_approval, a question
// of guessed values with the keys of its guesses. The voice gateway then reports what was heard of it, and a yes heard in full counts.
// The repeat is posted as the agent's own message, under an id derived from the question and the person's request, and related to no
// message: it is not one of the times an approval question is asked again after an unheard yes (maxReasks), nor one of the replies to
// spoken messages after which a spoken guess is given up on (maxGuessReplies). Only the person who started the work is answered; with more
// than one such question open, the person is asked which, and none is picked.

// repeatEventID names the approval question asked again because the person asked to hear it again with the message requestID: a turn
// that is processed again finds what it posted, and a spoken yes finds it from the messages before it (checkSpokenYes).
func repeatEventID(waitID, requestID string) string {
	sum := sha256.Sum256([]byte("approval.repeated\x1f" + waitID + "\x1f" + requestID))
	return "evt_" + hex.EncodeToString(sum[:12])
}

// guessRepeatEventID names the question of guessed values asked again because the person asked to hear it again with the message
// requestID, for the questions (waits) waitIDs.
func guessRepeatEventID(waitIDs []string, requestID string) string {
	ids := slices.Clone(waitIDs)
	slices.Sort(ids)
	sum := sha256.Sum256([]byte("guess.repeated\x1f" + strings.Join(ids, "\x1e") + "\x1f" + requestID))
	return "evt_" + hex.EncodeToString(sum[:12])
}

// repeatAckID is the id of the acknowledgement of a request to repeat that has nothing of the sender's to repeat. The facts of acts are
// a1 to a8 (interaction.MaxActs): this id is not of that form.
const repeatAckID = "r1"

// repeatQuestion repeats the question the person asked to hear again. It returns the fact that asks which question is meant when more
// than one is open and the person's words do not say which (interaction.Chooser; never a silent pick), whether a question was repeated
// (posted now or by an earlier attempt of this turn), and the ids of the open questions for values the repeat, or the question which,
// covers, which the reply must not ask again. Nothing is repeated, and no fact is returned, when no question of the sender's work is
// open. With answering, the turn also answers the question of guessed values: that reply asks it again itself, so only an approval
// question is a candidate.
func (a *Agent) repeatQuestion(ctx context.Context, account string, last protocol.Event, prior []protocol.Event, approvals []engine.Approval,
	obligations []engine.Obligation, answering bool,
) (*narrator.Fact, bool, map[string]bool, error) {
	byRun := map[string]engine.Approval{}
	var runs []string
	for _, ap := range approvals {
		switch err := engine.RequireStarter(ctx, a.DB, account, ap.RunID, last.Sender); {
		case err == nil:
			if _, ok := byRun[ap.RunID]; !ok {
				runs = append(runs, ap.RunID)
			}
			byRun[ap.RunID] = ap
		case !errors.Is(err, engine.ErrNotYourWork):
			return nil, false, nil, fmt.Errorf("goalagent: look up who started the work: %w", err)
		}
	}
	// The questions for values of each run with a guess to confirm: all of the run's that the sender may answer, so that a repeat of its
	// guesses also asks its plain questions.
	questions := map[string][]engine.Obligation{}
	if !answering {
		guessed := map[string]bool{}
		for _, o := range obligations {
			if slices.Contains(o.Responders, last.Sender) && asksGuess(o) {
				guessed[o.RunID] = true
			}
		}
		for _, o := range obligations {
			if !guessed[o.RunID] || !slices.Contains(o.Responders, last.Sender) {
				continue
			}
			if _, ok := questions[o.RunID]; !ok && !slices.Contains(runs, o.RunID) {
				runs = append(runs, o.RunID)
			}
			questions[o.RunID] = append(questions[o.RunID], o)
		}
	}
	coveredBy := func(runIDs ...string) map[string]bool {
		out := map[string]bool{}
		for _, r := range runIDs {
			for _, o := range questions[r] {
				out[o.ID] = true
			}
		}
		return out
	}
	if len(runs) == 0 {
		return nil, false, nil, nil
	}
	run := runs[0]
	if len(runs) > 1 {
		chosen, which, err := a.chooseQuestion(ctx, account, last, prior, runs)
		if err != nil || which != nil {
			return which, false, coveredBy(runs...), err
		}
		run = chosen
	}
	if ap, ok := byRun[run]; ok {
		id := repeatEventID(ap.ID, last.EventID)
		if posted, err := a.hasEvent(ctx, account, last.ConversationID, id); err != nil || posted {
			return nil, posted, nil, err
		}
		return nil, true, nil, a.askAgain(ctx, account, last, prior, ap, id, narrator.KindApprovalRepeated)
	}
	return nil, true, coveredBy(run), a.repeatGuesses(ctx, account, last, prior, questions[run])
}

// asksGuess says that the question o asks to confirm a guessed value.
func asksGuess(o engine.Obligation) bool {
	return slices.ContainsFunc(o.Asks, func(ask taskplanner.Ask) bool { return confirmKey(o, ask) != "" })
}

// chooseQuestion says which of the runs, each with a question open, the request to repeat is about, from the person's words (as
// resolveWork does for a wish): the run, or the fact that asks which, when the words name none, no chooser is set, or the work cannot be
// told apart.
func (a *Agent) chooseQuestion(ctx context.Context, account string, last protocol.Event, prior []protocol.Event, runs []string) (string, *narrator.Fact, error) {
	items, err := engine.OpenWorkItems(ctx, a.DB, account, last.ConversationID)
	if err != nil {
		return "", nil, fmt.Errorf("goalagent: look for the open work: %w", err)
	}
	var candidates []interaction.Candidate
	byRef := map[string]string{}
	for _, it := range items {
		if slices.Contains(runs, it.RunID) {
			candidates = append(candidates, interaction.Candidate{Ref: it.Ref, Objective: it.Objective, Status: it.Status})
			byRef[it.Ref] = it.RunID
		}
	}
	which := func() (string, *narrator.Fact, error) {
		count(ctx, a.instruments().resolutions, obs.KeyOutcome.String("asked"))
		works := make([]string, len(candidates))
		for i, c := range candidates {
			works[i] = c.Objective
		}
		return "", &narrator.Fact{ID: "k1", Kind: narrator.KindWhichWork, Data: map[string]any{"works": works}}, nil
	}
	if a.Chooser == nil || len(candidates) < 2 {
		return which()
	}
	ref, err := a.Chooser.Choose(ctx, firstText(last), interpreterHistory(prior), interaction.ActRepeatQuestion, candidates)
	if err != nil {
		return "", nil, fmt.Errorf("goalagent: choose the question to repeat: %w", err)
	}
	if byRef[ref] == "" {
		return which()
	}
	count(ctx, a.instruments().resolutions, obs.KeyOutcome.String("chosen"))
	return byRef[ref], nil, nil
}

// repeatGuesses has the narrator write the open question of guessed values obligations again and posts it as the agent's message, marked
// with the key of every guess it asks. It is related to no message, so it is not counted as a reply to a spoken message (hearGuesses). A
// message that does not ask, and say, every open guess is not posted, and the turn fails.
func (a *Agent) repeatGuesses(ctx context.Context, account string, last protocol.Event, prior []protocol.Event, obligations []engine.Obligation) error {
	waits := make([]string, 0, len(obligations))
	for _, o := range obligations {
		waits = append(waits, o.ID)
	}
	id := guessRepeatEventID(waits, last.EventID)
	if posted, err := a.hasEvent(ctx, account, last.ConversationID, id); err != nil || posted {
		return err
	}
	asked, refs := stillAskingRefs(obligations)
	facts := append([]narrator.Fact{{ID: "f1", Kind: narrator.KindUserMessage, Data: map[string]any{"text": firstText(last)}}}, asked...)
	msg, err := a.Narrator.Compose(ctx, narrator.Input{Facts: facts, History: narratorHistory(prior), Require: []string{narrator.AssertNeedsInput}})
	if err != nil {
		return fmt.Errorf("goalagent: write the question of guessed values again: %w", err)
	}
	keys := confirmationFor(msg, nil, refs, true)
	for _, k := range refs {
		if !slices.Contains(keys, k) {
			// Fail closed: a repeat that does not ask a guess, and say it, is not posted.
			return errors.New("goalagent: the repeated question does not ask every open guess")
		}
	}
	slices.Sort(keys)
	keys = slices.Compact(keys)
	return a.post(ctx, account, last.ConversationID, id, protocol.MessageContent{
		Parts: []protocol.Part{protocol.TextPart(msg.Text)}, Agent: &protocol.AgentRef{AgentID: a.AgentID}, AsksConfirmation: keys,
	})
}

// hasEvent says whether the conversation holds the event id.
func (a *Agent) hasEvent(ctx context.Context, account, conversation, id string) (bool, error) {
	has := false
	err := a.Conversations.View(store.WithAccount(ctx, account), conversation, func(r store.Reader) error {
		has = r.HasEvent(id)
		return nil
	})
	if err != nil {
		return false, fmt.Errorf("goalagent: look for %s: %w", id, err)
	}
	return has, nil
}

// post appends content as the agent's message with the event id id, related to no message: posting twice appends one message.
func (a *Agent) post(ctx context.Context, account, conversation, id string, content protocol.MessageContent) error {
	raw, err := json.Marshal(content)
	if err != nil {
		return fmt.Errorf("goalagent: encode the message: %w", err)
	}
	err = a.Conversations.Update(store.WithAccount(ctx, account), conversation, func(tx store.Tx) error {
		if tx.HasEvent(id) {
			return nil
		}
		sender := ""
		for pid, m := range tx.Members() {
			if m.Kind == "agent" && m.AgentID == a.AgentID && m.Membership == "join" {
				sender = pid
				break
			}
		}
		if sender == "" {
			return errors.New("the agent is not in the conversation")
		}
		_, err := tx.Append("", "", []protocol.Event{{
			EventID: id, ConversationID: conversation, Type: protocol.TypeMessage, Sender: sender,
			CreatedAt: time.Now().UTC().Format(time.RFC3339Nano), Content: raw,
		}})
		return err
	})
	if err != nil {
		return fmt.Errorf("goalagent: post the question again to %s: %w", conversation, err)
	}
	return nil
}
