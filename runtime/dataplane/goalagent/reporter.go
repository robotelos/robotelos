// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

// Reporter is the engine's provider for the system capability conversation.post: it
// has the narrator write a message from the facts in the input and appends it to the
// conversation as a message from the agent. The event id comes from the Operation, so
// posting twice (a retry after a crash) appends one message; Lookup is the evidence
// the engine uses to resolve an unknown outcome. The text is never part of the input:
// it is written at posting time, from facts.
type Reporter struct {
	Conversations store.Store
	Narrator      *narrator.Narrator
	// Progress, when set, is told that the result is being posted, so that no status line
	// for this run is sent after it. The lines of the conversation's other runs go on.
	Progress *ProgressEmitter
	// AfterPost, when set, is called with the people of the conversation once the report is in it, whether this attempt
	// appended it or an earlier one did, so that it can plan what has to happen because of the message (a notification of
	// somebody who is not connected). It must be idempotent. An error makes the engine try the whole post again.
	AfterPost func(ctx context.Context, account, conversation, eventID string, people []string) error
	// ComposeTimeout bounds the writing of one message over all attempts of the model; zero sets no
	// limit of its own. Posting is not bounded by it.
	ComposeTimeout time.Duration
}

var _ engine.Provider = Reporter{}

type postInput struct {
	ConversationID string          `json:"conversation_id"`
	AgentID        string          `json:"agent_id"`
	EventID        string          `json:"event_id"`
	Facts          []narrator.Fact `json:"facts"`
	// ConfirmRefs maps the ref of each guess the report asks to confirm, as its entry in the facts names it, to its key
	// (engine.ConfirmationKey), beside the facts: the narrator is never given the keys. An input stored before them has none.
	ConfirmRefs map[string]string `json:"confirm_refs,omitempty"`
	// Surfaces are widgets made from what capabilities returned (ADR 0054), posted with the message and anchored to it. Each replaces
	// the surface of its id with a new revision. They are made when the input is, so a repeated post posts the same ones.
	Surfaces []PostSurface `json:"surfaces,omitempty"`
}

// PostSurface is one widget of a report: its id (protocol.CheckSurface) and what it shows. The revision and the anchor are set when
// it is posted.
type PostSurface struct {
	ID       string            `json:"id"`
	Messages []json.RawMessage `json:"messages"`
	Fallback string            `json:"fallback"`
	Actions  []string          `json:"actions,omitempty"`
}

// Invoke implements engine.Provider.
func (r Reporter) Invoke(ctx context.Context, c engine.Call) (json.RawMessage, error) {
	var in postInput
	if err := json.Unmarshal(c.Input, &in); err != nil || in.ConversationID == "" || in.EventID == "" || len(in.Facts) == 0 {
		return nil, errors.New("goalagent: bad conversation.post input")
	}
	if r.Narrator == nil {
		return nil, errors.New("goalagent: the reporter has no narrator")
	}
	done := json.RawMessage(`{"event_id":"` + in.EventID + `"}`)
	if posted, err := r.has(ctx, c, in); err != nil || posted {
		if err == nil {
			err = r.afterPost(ctx, c.AccountID, in) // the earlier attempt may have stopped before this
		}
		return done, err
	}
	// The surfaces are made with the input, so one that cannot be posted never will be: refuse it before any model writes.
	if err := checkSurfaces(in); err != nil {
		return nil, fmt.Errorf("goalagent: the report for %s: %w", in.ConversationID, err)
	}
	// No transaction is open while the model writes.
	r.Progress.Close(c.RunID, in.ConversationID)
	msg, err := r.compose(ctx, in.Facts)
	var confirm []string
	if err != nil {
		// A run that stopped by itself, and a question for approval, are told even if no model can write them: the person is not
		// to wait for nothing. Every other report waits for a model and is made again; on its last try, a goal that was reached is told
		// in fixed words too (robotelos/robotelos#1050).
		text, ok := fixedSentence(in.Facts)
		if !ok && c.Attempt >= engine.MaxReportAttempts {
			if text, ok = reachedSentence(in.Facts); ok {
				done = json.RawMessage(`{"event_id":"` + in.EventID + `","` + engine.ReportFixed + `":true}`)
			}
		}
		if !ok {
			return nil, fmt.Errorf("goalagent: write the message for %s: %w", in.ConversationID, err)
		}
		msg = narrator.Message{Text: text}
	} else {
		// Only a message the model wrote, that asks for the values, and only the guesses it states: a fixed sentence asks to confirm nothing.
		confirm = quotedKeys(msg, in.Facts, in.ConfirmRefs)
	}
	err = r.Conversations.Update(store.WithAccount(ctx, c.AccountID), in.ConversationID, func(tx store.Tx) error {
		if tx.HasEvent(in.EventID) {
			return nil
		}
		sender := ""
		for id, m := range tx.Members() {
			if m.Kind == "agent" && m.AgentID == in.AgentID && m.Membership == "join" {
				sender = id
				break
			}
		}
		if sender == "" {
			return errors.New("the agent is not in the conversation")
		}
		content, err := json.Marshal(protocol.MessageContent{
			Parts: []protocol.Part{protocol.TextPart(msg.Text)},
			Agent: &protocol.AgentRef{AgentID: in.AgentID},
			// A question for approval says so, whoever wrote it (ADR 0038 M14); the voice gateway marks what the person heard of it.
			AsksApproval: asksApproval(in.Facts),
			// The keys of the guesses it asks to confirm (issue #522); the voice gateway marks what the person heard of it.
			AsksConfirmation: confirm,
		})
		if err != nil {
			return fmt.Errorf("encode the report: %w", err)
		}
		now := time.Now().UTC().Format(time.RFC3339Nano)
		events := []protocol.Event{{
			EventID: in.EventID, ConversationID: in.ConversationID, Type: protocol.TypeMessage, Sender: sender,
			CreatedAt: now, Content: content,
		}}
		surfaces, err := surfaceEvents(tx, in, sender, now)
		if err != nil {
			return err
		}
		_, err = tx.Append("", "", append(events, surfaces...))
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("goalagent: post to %s: %w", in.ConversationID, err)
	}
	if err := r.afterPost(ctx, c.AccountID, in); err != nil {
		return nil, err
	}
	return done, nil
}

// afterPost tells AfterPost who is in the conversation.
func (r Reporter) afterPost(ctx context.Context, account string, in postInput) error {
	if r.AfterPost == nil {
		return nil
	}
	var people []string
	err := r.Conversations.View(store.WithAccount(ctx, account), in.ConversationID, func(rd store.Reader) error {
		for id, m := range rd.Members() {
			if m.Kind == "member" && m.Membership == "join" {
				people = append(people, id)
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("goalagent: read the people of %s: %w", in.ConversationID, err)
	}
	if err := r.AfterPost(ctx, account, in.ConversationID, in.EventID, people); err != nil {
		return fmt.Errorf("goalagent: after the post to %s: %w", in.ConversationID, err)
	}
	return nil
}

// compose writes the message within ComposeTimeout; the caller posts it on its own context.
func (r Reporter) compose(ctx context.Context, facts []narrator.Fact) (narrator.Message, error) {
	if r.ComposeTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, r.ComposeTimeout)
		defer cancel()
	}
	return r.Narrator.Compose(ctx, narrator.Input{Facts: facts, Require: narrator.Required(facts)})
}

func (r Reporter) has(ctx context.Context, c engine.Call, in postInput) (bool, error) {
	found := false
	err := r.Conversations.View(store.WithAccount(ctx, c.AccountID), in.ConversationID, func(rd store.Reader) error {
		found = rd.HasEvent(in.EventID)
		return nil
	})
	return found, err
}

// Lookup implements engine.Provider.
func (r Reporter) Lookup(ctx context.Context, c engine.Call) (json.RawMessage, bool, error) {
	var in postInput
	if err := json.Unmarshal(c.Input, &in); err != nil {
		return nil, false, errors.New("goalagent: bad conversation.post input")
	}
	found, err := r.has(ctx, c, in)
	if err != nil || !found {
		return nil, false, err
	}
	out, _ := json.Marshal(map[string]string{"event_id": in.EventID})
	return out, true, nil
}

// fixedSentence is the fixed sentence for a fact that the person must not be left without (a run
// that stopped, a question for approval) among the facts, if there is one.
func fixedSentence(facts []narrator.Fact) (string, bool) {
	for _, f := range facts {
		if text, ok := narrator.Fallback(f); ok {
			return text, true
		}
	}
	return "", false
}

// reachedSentence is the fixed sentence for a goal that was reached, if the facts hold one. It leaves out what was found.
func reachedSentence(facts []narrator.Fact) (string, bool) {
	for _, f := range facts {
		if text, ok := narrator.ReachedFallback(f); ok {
			return text, true
		}
	}
	return "", false
}

// asksApproval reports whether the facts of a post hold a question for approval.
func asksApproval(facts []narrator.Fact) bool {
	for _, f := range facts {
		if f.Kind == narrator.KindApprovalRequested {
			return true
		}
	}
	return false
}

// quotedKeys are the keys of the guesses the message states (issue #522): of each ref the model quoted with a passage found in the text
// (narrator.Message.Confirms), the key in refs, when a plan.needs_input fact the message asserts NEEDS_INPUT for names that ref. An
// unknown ref, or a ref of a fact the message does not ask for, gives nothing.
func quotedKeys(msg narrator.Message, facts []narrator.Fact, refs map[string]string) []string {
	asked := map[string]bool{}
	for _, f := range facts {
		if f.Kind == narrator.KindPlanNeedsInput && asksFor(msg, f.ID) {
			for _, ref := range factRefs(f) {
				asked[ref] = true
			}
		}
	}
	var out []string
	for _, ref := range msg.QuotedRefs() {
		if k, ok := refs[ref]; ok && asked[ref] {
			out = append(out, k)
		}
	}
	return out
}

// factRefs are the refs the ask entries of a plan.needs_input fact name.
func factRefs(f narrator.Fact) []string {
	raw, err := json.Marshal(f.Data["ask"])
	if err != nil {
		return nil
	}
	var entries []struct {
		Ref string `json:"ref"`
	}
	if json.Unmarshal(raw, &entries) != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.Ref != "" {
			out = append(out, e.Ref)
		}
	}
	return out
}

// surfaceEvents makes the state events of the report's surfaces: each the next revision of its id, anchored to the report. A surface
// that protocol.CheckSurface refuses fails the post: the engine tries it again, and a generator that makes it wrong is a bug to fix,
// not something to tell the person half of. A surface whose id another participant holds is left to them and the report goes out
// without it: trying again would not change whose it is, and the words never wait for a widget.
func surfaceEvents(tx store.Tx, in postInput, sender, now string) ([]protocol.Event, error) {
	out := make([]protocol.Event, 0, len(in.Surfaces))
	for _, ps := range in.Surfaces {
		revision := 1
		if prev, ok := tx.Latest(protocol.TypeSurface, ps.ID); ok {
			if prev.Event.Sender != sender {
				continue
			}
			var sc protocol.SurfaceContent
			if err := json.Unmarshal(prev.Event.Content, &sc); err != nil {
				return nil, fmt.Errorf("read the surface %s: %w", ps.ID, err)
			}
			revision = sc.Revision + 1
		}
		sc := protocol.SurfaceContent{
			Format: protocol.SurfaceFormatA2UI, CatalogID: protocol.A2UIBasicCatalog, Revision: revision, Messages: ps.Messages,
			Fallback: []protocol.Part{protocol.TextPart(ps.Fallback)}, AnchorEventID: in.EventID, Actions: ps.Actions,
		}
		if err := protocol.CheckSurface(ps.ID, sc); err != nil {
			return nil, err
		}
		content, err := json.Marshal(sc)
		if err != nil {
			return nil, fmt.Errorf("encode the surface %s: %w", ps.ID, err)
		}
		out = append(out, protocol.Event{
			EventID: protocol.NewID("evt"), ConversationID: in.ConversationID, Type: protocol.TypeSurface, Sender: sender,
			StateKey: &ps.ID, CreatedAt: now, Content: content,
		})
	}
	return out, nil
}

// maxReportSurfaces bounds the surfaces of one report.
const maxReportSurfaces = protocol.MaxMessageSurfaces

// checkSurfaces checks the report's surfaces as they will be posted, but for their revision: at most maxReportSurfaces, each id once.
func checkSurfaces(in postInput) error {
	if len(in.Surfaces) > maxReportSurfaces {
		return fmt.Errorf("%d surfaces, more than %d", len(in.Surfaces), maxReportSurfaces)
	}
	for i, ps := range in.Surfaces {
		for _, other := range in.Surfaces[:i] {
			if other.ID == ps.ID {
				return fmt.Errorf("the surface %s twice", ps.ID)
			}
		}
		sc := protocol.SurfaceContent{
			Format: protocol.SurfaceFormatA2UI, CatalogID: protocol.A2UIBasicCatalog, Revision: 1, Messages: ps.Messages,
			Fallback: []protocol.Part{protocol.TextPart(ps.Fallback)}, Actions: ps.Actions,
		}
		if err := protocol.CheckSurface(ps.ID, sc); err != nil {
			return err
		}
	}
	return nil
}
