// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

// A spoken yes approves only a question the person heard in full (robotelos/robotelos#522, ADR 0038 M14).

// maxReasks is how often the question of one approval is asked again after a spoken yes that did not follow it heard in full.
const maxReasks = 2

// The ids of the facts of a spoken yes that approved nothing.
const (
	askedAgainID = "q1"
	gaveUpID     = "v1"
)

// What came of a spoken yes, for the count of turns.
const (
	spokenHeard   = "heard"
	spokenUnheard = "unheard"
	spokenGaveUp  = "gave_up"
)

// spokenYes is what the conversation says about a spoken yes to one approval.
type spokenYes struct {
	heard bool
	// reask is the event id of the question asked again that this yes calls for; "" when the question was asked as often as allowed.
	reask string
	// posted says that reask is in the conversation already: an earlier attempt of this turn posted it.
	posted bool
}

// reaskEventID names the k-th time, counted from 0, that the question of an approval is asked again, so that a turn that is processed again
// finds what it posted.
func reaskEventID(waitID string, k int) string {
	sum := sha256.Sum256([]byte("approval.asked_again\x1f" + waitID + "\x1f" + strconv.Itoa(k)))
	return "evt_" + hex.EncodeToString(sum[:12])
}

// checkSpokenYes reads, in one view of the conversation, whether the yes follows the latest question of the approval that was asked
// before it, heard in full (server.HeardInFull), and otherwise which question asked again it calls for. The latest question is the first
// one (ap.QuestionEventID) or one of the times it was asked again, counted from the log by their ids and not by the engine. A yes that is
// not in the conversation is an error.
func (a *Agent) checkSpokenYes(ctx context.Context, account string, yes protocol.Event, ap engine.Approval) (spokenYes, error) {
	var out spokenYes
	err := a.Conversations.View(store.WithAccount(ctx, account), yes.ConversationID, func(r store.Reader) error {
		y, ok := r.Event(yes.EventID)
		if !ok {
			// The message a turn answers is committed before the turn: a fault of the platform, so the turn fails and is tried again.
			return fmt.Errorf("the yes %s is not in the conversation", yes.EventID)
		}
		latest, latestSeq := "", uint64(0)
		if q, ok := r.Event(ap.QuestionEventID); ok && q.Seq < y.Seq {
			latest, latestSeq = q.Event.EventID, q.Seq
		}
		asked := 0
		for k := range maxReasks {
			e, ok := r.Event(reaskEventID(ap.ID, k))
			if !ok || e.Seq >= y.Seq {
				continue
			}
			asked++
			if e.Seq > latestSeq {
				latest, latestSeq = e.Event.EventID, e.Seq
			}
		}
		// The times the person asked to hear it again: their ids are derived from the wait and the person's messages before the yes
		// (repeatEventID), never found by the asks_approval flag, which names no approval.
		if y.Seq > 0 {
			msgs := r.Messages(y.Seq - 1)
			repeats := map[string]bool{}
			// Only the starter is repeated to, and only the starter's yes is checked here: the requests are the yes sender's own messages,
			// found by sender without decoding any content.
			for _, m := range msgs {
				if m.Sender == yes.Sender {
					repeats[repeatEventID(ap.ID, m.EventID)] = true
				}
			}
			for _, m := range slices.Backward(msgs) {
				if !repeats[m.EventID] {
					continue
				}
				if e, ok := r.Event(m.EventID); ok && e.Seq < y.Seq && e.Seq > latestSeq {
					latest = e.Event.EventID
				}
				break
			}
		}
		if latest != "" && server.HeardInFull(r, latest, yes.EventID, yes.Sender) {
			out.heard = true
			return nil
		}
		if asked < maxReasks {
			out.reask = reaskEventID(ap.ID, asked)
			out.posted = r.HasEvent(out.reask)
		}
		return nil
	})
	if err != nil {
		return spokenYes{}, fmt.Errorf("goalagent: read what was heard of the approval question: %w", err)
	}
	return out, nil
}

// askAgain has the narrator write the whole question of the approval again and posts it as the agent's message that asks for an approval,
// with the event id id: posting twice appends one message. kind is narrator.KindApprovalAskedAgain after an unheard spoken yes and
// narrator.KindApprovalRepeated when the person asked to hear it again. It has no fixed sentence: when no model can write it, the turn
// fails.
func (a *Agent) askAgain(ctx context.Context, account string, yes protocol.Event, prior []protocol.Event, ap engine.Approval, id, kind string) error {
	data := map[string]any{}
	if err := json.Unmarshal(ap.Payload, &data); err != nil {
		return fmt.Errorf("goalagent: read the approval question: %w", err)
	}
	// Somebody may have joined since the question was asked.
	alone, err := Alone(a.Conversations)(ctx, account, yes.ConversationID, yes.Sender)
	if err != nil {
		return fmt.Errorf("goalagent: who reads the conversation: %w", err)
	}
	if !alone {
		data = engine.WithoutPrivate(data)
	}
	delete(data, engine.DataMadeForAlone)
	facts := []narrator.Fact{
		{ID: "f1", Kind: narrator.KindUserMessage, Data: map[string]any{"text": firstText(yes)}},
		{ID: askedAgainID, Kind: kind, Data: data},
	}
	msg, err := a.Narrator.Compose(ctx, narrator.Input{Facts: facts, History: narratorHistory(prior), Require: []string{narrator.AssertAsksApprovalAgain}})
	if err != nil {
		return fmt.Errorf("goalagent: write the approval question again: %w", err)
	}
	return a.post(ctx, "the approval question", account, yes.ConversationID, id, protocol.MessageContent{
		Parts: []protocol.Part{protocol.TextPart(msg.Text)}, Agent: &protocol.AgentRef{AgentID: a.AgentID}, AsksApproval: true,
	})
}
