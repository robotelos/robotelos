// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package robotelos is the friendly way to talk to a Robotelos conversation. It sits
// on top of the lower-level protocol/client package, which stays available (see
// Client.Low) for anything this package does not cover.
//
//	c, err := robotelos.Connect(ctx, robotelos.Options{Transport: dial.WebSocket, URL: url, Token: token})
//	conv, err := c.Start(ctx, "mock", "Demo")
//	reply, err := conv.Ask(ctx, "Hello")
//	fmt.Println(reply.Text)
//
// What the package does for you: it connects and negotiates the protocol in one
// call; it creates command ids and reuses them when a retry is safe, so a retry
// never produces a second message; it loads the conversation before returning
// it; it turns a rejected command into an error you can inspect.
//
// One Conversation belongs to one goroutine at a time for Next and Ask, which
// take the incoming frames; Send, Approve and Reject may be called from
// others.
package robotelos

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
)

// Start creates a conversation with an agent and returns it loaded. With a personal agent it returns the person's one conversation
// with it, the same on every device (ADR 0063), and title is used only when that conversation is created.
func (c *Client) Start(ctx context.Context, agent, title string) (*Conversation, error) {
	var rcp protocol.Receipt
	id := protocol.NewID("cmd")
	err := c.call(ctx, "start", func(ctx context.Context, cl *client.Client) (e error) {
		rcp, e = cl.CreateConversation(ctx, id, agent, title)
		return e
	})
	if err != nil {
		return nil, fmt.Errorf("robotelos: start conversation: %w", err)
	}
	if err := accepted(rcp); err != nil {
		return nil, fmt.Errorf("robotelos: start conversation: %w", err)
	}
	return c.Open(ctx, rcp.ConversationID)
}

// StartGroup creates a group conversation. The named agents join and belong to
// you; invite people with Conversation.Invite and add agents with AddAgent.
func (c *Client) StartGroup(ctx context.Context, title string, agents ...string) (*Conversation, error) {
	var rcp protocol.Receipt
	id := protocol.NewID("cmd")
	err := c.call(ctx, "start_group", func(ctx context.Context, cl *client.Client) (e error) {
		rcp, e = cl.CreateGroup(ctx, id, title, agents...)
		return e
	})
	if err != nil {
		return nil, fmt.Errorf("robotelos: start group: %w", err)
	}
	if err := accepted(rcp); err != nil {
		return nil, fmt.Errorf("robotelos: start group: %w", err)
	}
	return c.Open(ctx, rcp.ConversationID)
}

// Join accepts an invitation and opens the conversation. You need the
// conversation id from whoever invited you.
func (c *Client) Join(ctx context.Context, conversationID string) (*Conversation, error) {
	if err := c.update(ctx, conversationID, "", protocol.UpdateParticipantContent{Membership: "join"}); err != nil {
		return nil, fmt.Errorf("robotelos: join %s: %w", conversationID, err)
	}
	return c.Open(ctx, conversationID)
}

func (c *Client) update(ctx context.Context, conversationID, target string, change protocol.UpdateParticipantContent) error {
	id := protocol.NewID("cmd")
	var rcp protocol.Receipt
	err := c.call(ctx, "update_participant", func(ctx context.Context, cl *client.Client) (e error) {
		rcp, e = cl.UpdateParticipant(ctx, conversationID, id, target, change)
		return e
	})
	if err != nil {
		return err
	}
	return accepted(rcp)
}

// Open subscribes to an existing conversation and waits until its history is
// loaded.
func (c *Client) Open(ctx context.Context, conversationID string) (*Conversation, error) {
	v := &Conversation{c: c, id: conversationID}
	if err := v.subscribe(ctx, nil); err != nil {
		return nil, fmt.Errorf("robotelos: open %s: %w", conversationID, err)
	}
	for !v.currentSub().UpToDate() {
		if err := v.skip(ctx); err != nil {
			return nil, fmt.Errorf("robotelos: load %s: %w", conversationID, err)
		}
	}
	return v, nil
}

// CommandError is returned when the server understood a command and refused it.
type CommandError struct{ Receipt protocol.Receipt }

func (e *CommandError) Error() string {
	if e.Receipt.Error != nil {
		return fmt.Sprintf("command %s: %s: %s", e.Receipt.Disposition, e.Receipt.Error.Code, e.Receipt.Error.Message)
	}
	return "command " + e.Receipt.Disposition
}

// IsStale reports whether the error means that what the user answered is no
// longer current (an approval that changed or was already answered).
func IsStale(err error) bool {
	var ce *CommandError
	return errors.As(err, &ce) && ce.Receipt.Disposition == "STALE"
}

func accepted(r protocol.Receipt) error {
	if r.Disposition != protocol.Accepted {
		return &CommandError{Receipt: r}
	}
	return nil
}

// Conversation is an open conversation.
//
// If the connection is lost, the conversation connects again and resumes from
// the last frame you took, with no frame lost or repeated. The same holds when the
// server demands a new snapshot: Next first returns what was written between the
// last frame you took and the snapshot. If you were removed from it, Next returns
// the server error that says it is unknown.
type Conversation struct {
	c  *Client
	id string

	mu     sync.Mutex
	sub    *client.Subscription
	cl     *client.Client // the connection sub belongs to
	closed bool

	// pending holds the frames CatchUp took that Next has yet to handle. Only the goroutine
	// that calls Next uses it.
	pending []protocol.Frame
	// missed is what a new snapshot skipped and Next has yet to read, nil for nothing. It belongs
	// after pending and before the frames of the subscription. Used as pending is.
	missed *gap
}

// gap is a stretch of the journal of one conversation: the events after from, up to the sequence to.
type gap struct {
	id   string // not always the one followed now: Send can have moved on to a successor
	from protocol.Cursor
	to   uint64
}

// following is the subscription now followed, the connection it belongs to, and whether the
// conversation was closed.
func (v *Conversation) following() (*client.Subscription, *client.Client, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.sub, v.cl, v.closed
}

func (v *Conversation) currentSub() *client.Subscription {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.sub
}

// convID is the id of the conversation now followed. It changes when the
// conversation continues in a successor.
func (v *Conversation) convID() string {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.id
}

// subscribe (re)subscribes, resuming from prior's cursor when it is loaded.
func (v *Conversation) subscribe(ctx context.Context, prior *protocol.View) error {
	return v.subscribeTo(ctx, v.convID(), prior)
}

// subscribeTo subscribes to the conversation id and, once that worked, makes it
// the conversation this value follows.
func (v *Conversation) subscribeTo(ctx context.Context, id string, prior *protocol.View) error {
	var sub *client.Subscription
	var used *client.Client
	err := v.c.call(ctx, "subscribe", func(ctx context.Context, cl *client.Client) (e error) {
		sub, e = cl.Subscribe(ctx, id, prior)
		used = cl
		return e
	})
	if err != nil {
		return err
	}
	v.mu.Lock()
	v.id, v.sub, v.cl = id, sub, used
	v.mu.Unlock()
	return nil
}

// follow moves to the successor of an ended conversation and loads its history.
// If it fails, the conversation stays where it was.
func (v *Conversation) follow(ctx context.Context, successor string) error {
	v.mu.Lock()
	oldID, oldCl := v.id, v.cl
	v.mu.Unlock()
	if oldID == successor {
		return nil
	}
	if err := v.subscribeTo(ctx, successor, nil); err != nil {
		return fmt.Errorf("robotelos: follow %s to %s: %w", oldID, successor, err)
	}
	if oldCl != nil {
		_ = oldCl.Unsubscribe(ctx, oldID) // best effort: the old conversation is done
	}
	for !v.currentSub().UpToDate() {
		if err := v.skip(ctx); err != nil {
			return fmt.Errorf("robotelos: load %s: %w", successor, err)
		}
	}
	return nil
}

// skip takes one frame into the view and drops it, or gets the connection and the subscription
// back if they were lost. The caller looks at the view after either: what it waits for can be in
// a new snapshot, with no frame to follow.
func (v *Conversation) skip(ctx context.Context) error {
	sub, cl, closed := v.following()
	if closed {
		return client.ErrClosed
	}
	if _, err := sub.Next(ctx); err != nil {
		return v.recover(ctx, sub, cl, err)
	}
	return nil
}

// recoverAll is recover for a caller that hands out every frame: what a new snapshot skips is
// remembered as missed. There is nothing missed yet when it is called, because missed is read to
// its end before a frame is taken from the subscription.
func (v *Conversation) recoverAll(ctx context.Context, sub *client.Subscription, cl *client.Client, err error) error {
	if rerr := v.recover(ctx, sub, cl, err); rerr != nil {
		return rerr
	}
	v.mu.Lock()
	id, now := v.id, v.sub.Checkpoint()
	v.mu.Unlock()
	from := sub.Checkpoint()
	if from.ProjectionID == now.ProjectionID && from.Epoch == now.Epoch && from.Sequence < now.Sequence {
		v.missed = &gap{id: id, from: from, to: now.Sequence}
	}
	return nil
}

// readMissed reads the next page of what a new snapshot skipped into pending. After an error the
// next call goes on from the same position.
func (v *Conversation) readMissed(ctx context.Context) error {
	m := v.missed
	var res protocol.ReadAfterResult
	err := v.c.call(ctx, "read_after", func(ctx context.Context, cl *client.Client) (e error) {
		res, e = cl.ReadAfter(ctx, m.id, m.from, 0)
		return e
	})
	if err != nil {
		return fmt.Errorf("robotelos: read what the new snapshot skipped: %w", err)
	}
	if res.ResnapshotReason != "" || len(res.Frames) == 0 { // there is nothing the server could give
		v.missed = nil
		return nil
	}
	for _, f := range res.Frames {
		if f.Cursor.Sequence <= m.to {
			v.pending = append(v.pending, f)
		}
		m.from = f.Cursor
	}
	if m.from.Sequence >= m.to {
		v.missed = nil
	}
	return nil
}

// recover gets the connection and the subscription back after sub.Next failed with err. It
// returns nil when frames can be taken again, and err itself when there is nothing to recover.
func (v *Conversation) recover(ctx context.Context, sub *client.Subscription, cl *client.Client, err error) error {
	switch {
	case errors.Is(err, client.ErrClosed):
		// The connection ended (Close was handled by the caller).
		if rerr := v.c.reconnect(ctx, cl); rerr != nil {
			return rerr
		}
	case errors.Is(err, client.ErrSlowConsumer):
	case errors.Is(err, client.ErrResnapshot):
		// The server wants a fresh snapshot, or the conversation is gone for us.
		return v.subscribe(ctx, nil)
	default:
		return err
	}
	prior := sub.View()
	return v.subscribe(ctx, loaded(&prior))
}

func loaded(v *protocol.View) *protocol.View {
	if v.Loaded() {
		return v
	}
	return nil
}

// ID is the conversation id.
func (v *Conversation) ID() string { return v.convID() }

// Send posts a text message. It returns when the server has accepted it, not
// when the agent has answered. A transient failure is retried with the same
// command id, so the message is never posted twice.
func (v *Conversation) Send(ctx context.Context, text string, opts ...SendOption) error {
	_, err := v.send(ctx, text, opts)
	return err
}

// SendOption changes how a message is sent.
type SendOption func(*sendOptions)

type sendOptions struct {
	mentions []string
	photos   []protocol.Part
}

// Photo adds a photo to the message: a JPEG, PNG or WebP picture (ADR 0057 decision 1). The whole message, with the photo base64
// encoded, stays within the message limit of 1 MiB, so a photo is at most about 750 KiB: scale it down before. The text may then be empty.
func Photo(mediaType string, image []byte) SendOption {
	return func(o *sendOptions) { o.photos = append(o.photos, protocol.Part{Raw: image, MediaType: mediaType}) }
}

// Mention addresses the message to participants by id. In a group, an agent
// answers only when it is mentioned.
func Mention(participantIDs ...string) SendOption {
	return func(o *sendOptions) { o.mentions = append(o.mentions, participantIDs...) }
}

// send is Send, returning the receipt of the accepted message.
func (v *Conversation) send(ctx context.Context, text string, opts []SendOption) (protocol.Receipt, error) {
	var o sendOptions
	for _, f := range opts {
		f(&o)
	}
	id := protocol.NewID("cmd")
	// A conversation has a bounded lifetime. When it has ended the server names its
	// successor: follow it and send the same message (same command id) there. More
	// than a few hops in one send means something is wrong.
	for hop := 0; ; hop++ {
		conv := v.convID()
		var rcp protocol.Receipt
		err := v.c.call(ctx, "send", func(ctx context.Context, cl *client.Client) (e error) {
			if len(o.photos) == 0 {
				rcp, e = cl.SendMessage(ctx, conv, id, text, o.mentions)
				return e
			}
			var parts []protocol.Part
			if text != "" {
				parts = append(parts, protocol.TextPart(text))
			}
			rcp, e = cl.SendParts(ctx, conv, id, append(parts, o.photos...), o.mentions)
			return e
		})
		if err != nil {
			return protocol.Receipt{}, fmt.Errorf("robotelos: send: %w", err)
		}
		if next, ended := client.Successor(rcp); ended && hop < 3 {
			if err := v.follow(ctx, next); err != nil {
				return protocol.Receipt{}, err
			}
			continue
		}
		if err := accepted(rcp); err != nil {
			return protocol.Receipt{}, fmt.Errorf("robotelos: send: %w", err)
		}
		return rcp, nil
	}
}

// position is where the first event of an accepted command is, and false when the receipt does
// not say.
func position(r protocol.Receipt) (protocol.FrameRef, bool) {
	if len(r.Frames) == 0 {
		return protocol.FrameRef{}, false
	}
	return slices.MinFunc(r.Frames, func(a, b protocol.FrameRef) int { return cmp.Compare(a.Sequence, b.Sequence) }), true
}

// dropOtherThan drops what Next has yet to return of any conversation but the one with this
// projection.
func (v *Conversation) dropOtherThan(projectionID string) {
	v.pending = slices.DeleteFunc(v.pending, func(f protocol.Frame) bool { return f.Cursor.ProjectionID != projectionID })
	if v.missed != nil && v.missed.from.ProjectionID != projectionID {
		v.missed = nil
	}
}

// Ask sends text and returns the first message or outcome that somebody else
// writes after it. Older messages that you have not taken yet are passed over,
// and Next does not return them later; Projection has those the view holds. If
// the agent first needs an approval, Ask does not wait for it to be answered:
// use Send, Next and Approve for that.
func (v *Conversation) Ask(ctx context.Context, text string, opts ...SendOption) (client.Message, error) {
	rcp, err := v.send(ctx, text, opts)
	if err != nil {
		return client.Message{}, err
	}
	question, known := position(rcp)
	if known {
		// What is left of a predecessor was taken before the question was sent. Only now: what
		// comes from a later successor is written after the question.
		v.dropOtherThan(question.ProjectionID)
	}
	for {
		m, at, err := v.next(ctx)
		if err != nil {
			return client.Message{}, err
		}
		older := known && at.ProjectionID == question.ProjectionID && at.Sequence <= question.Sequence
		if !m.Mine && !older {
			return m, nil
		}
	}
}

// Next returns the next message or outcome of the conversation, including your
// own, in order. It blocks until one arrives or ctx ends. The error is
// client.ErrClosed when the connection ended; client.ErrSlowConsumer when you
// fell too far behind (Open the conversation again to resume). The messages it returns never carry
// heard state; a later marker does not update one already returned. Projection is the source of truth.
func (v *Conversation) Next(ctx context.Context) (client.Message, error) {
	m, _, err := v.next(ctx)
	return m, err
}

// next is Next, returning also the position of the message.
func (v *Conversation) next(ctx context.Context) (client.Message, protocol.Cursor, error) {
	for {
		f, err := v.take(ctx)
		if err != nil {
			return client.Message{}, protocol.Cursor{}, err
		}
		if f.Event.Type == protocol.TypeConversation {
			// The server marks an ended conversation with its successor: carry on there.
			var cc protocol.ConversationContent
			if json.Unmarshal(f.Event.Content, &cc) == nil && cc.Successor != "" {
				if err := v.follow(ctx, cc.Successor); err != nil {
					return client.Message{}, protocol.Cursor{}, err
				}
			}
			continue
		}
		if f.Event.IsState() || (f.Event.Type != protocol.TypeMessage && f.Event.Type != protocol.TypeOutcome) {
			continue
		}
		// From the frame, not looked up in the view: after a new snapshot the view no longer
		// holds every message that CatchUp has taken.
		return v.currentSub().Message(v.c.principal, f.Event), f.Cursor, nil
	}
}

// take is the frame Next handles now: first those CatchUp has taken, then those a new snapshot
// skipped, then new ones. It gets the connection and the subscription back if they were lost.
func (v *Conversation) take(ctx context.Context) (protocol.Frame, error) {
	for {
		sub, cl, closed := v.following()
		if closed {
			return protocol.Frame{}, client.ErrClosed
		}
		if len(v.pending) > 0 {
			f := v.pending[0]
			v.pending[0] = protocol.Frame{}
			if v.pending = v.pending[1:]; len(v.pending) == 0 {
				v.pending = nil
			}
			return f, nil
		}
		if v.missed != nil {
			if err := v.readMissed(ctx); err != nil {
				return protocol.Frame{}, err
			}
			continue
		}
		f, err := sub.Next(ctx)
		if err == nil {
			return f, nil
		}
		if rerr := v.recoverAll(ctx, sub, cl, err); rerr != nil {
			return protocol.Frame{}, rerr
		}
	}
}

// Projection is what the conversation holds now, as a presentation-ready view: participants,
// messages, surfaces and all obligations, answered ones with how they were answered.
func (v *Conversation) Projection() client.Conversation {
	return client.Project(v.convID(), v.c.principal, v.currentSub().View())
}

// Approvals lists the approval requests that are still open.
func (v *Conversation) Approvals() []client.Obligation {
	var open []client.Obligation
	for _, o := range client.Project(v.convID(), v.c.principal, v.currentSub().View()).Obligations {
		if o.Status == protocol.ObligationOpen {
			open = append(open, o)
		}
	}
	return open
}

// Approve approves an open request. The answer is bound to the version and the
// digest you were shown. IsStale tells whether it had changed or was answered.
func (v *Conversation) Approve(ctx context.Context, approvalID string) error {
	return v.answer(ctx, approvalID, protocol.AnswerApprove)
}

// Reject rejects an open request.
func (v *Conversation) Reject(ctx context.Context, approvalID string) error {
	return v.answer(ctx, approvalID, protocol.AnswerReject)
}

// Choices lists the choice obligations that are still open.
func (v *Conversation) Choices() []client.Obligation {
	var open []client.Obligation
	for _, o := range v.Approvals() {
		if o.Kind == protocol.ObligationKindChoice {
			open = append(open, o)
		}
	}
	return open
}

// Choose answers an open choice by tapping one option. IsStale tells whether it was
// already answered.
func (v *Conversation) Choose(ctx context.Context, obligationID, optionID string) error {
	sub := v.currentSub()
	var rcp protocol.Receipt
	err := v.c.call(ctx, "choose", func(ctx context.Context, cl *client.Client) (e error) {
		rcp, e = cl.SelectOption(ctx, sub, obligationID, optionID)
		return e
	})
	if err != nil {
		return fmt.Errorf("robotelos: choose %s: %w", obligationID, err)
	}
	if err := accepted(rcp); err != nil {
		return fmt.Errorf("robotelos: choose %s: %w", obligationID, err)
	}
	return nil
}

func (v *Conversation) answer(ctx context.Context, approvalID, choice string) error {
	sub := v.currentSub()
	var rcp protocol.Receipt
	err := v.c.call(ctx, "answer", func(ctx context.Context, cl *client.Client) (e error) {
		rcp, e = cl.AnswerObligation(ctx, sub, approvalID, choice)
		return e
	})
	if err != nil {
		return fmt.Errorf("robotelos: answer %s: %w", approvalID, err)
	}
	if err := accepted(rcp); err != nil {
		return fmt.Errorf("robotelos: answer %s: %w", approvalID, err)
	}
	return nil
}

// Subscription exposes the underlying subscription for checkpoints and views.
func (v *Conversation) Subscription() *client.Subscription { return v.currentSub() }

// Close stops receiving. It never cancels what the agent is doing.
func (v *Conversation) Close(ctx context.Context) error {
	v.mu.Lock()
	v.closed = true
	cl := v.cl
	v.mu.Unlock()
	return cl.Unsubscribe(ctx, v.convID())
}

// WaitApproval returns the first open approval request, waiting for one if
// there is none yet. It takes incoming frames while it waits, so messages that
// arrive meanwhile are not returned by Next; they are in the conversation view.
func (v *Conversation) WaitApproval(ctx context.Context) (client.Obligation, error) {
	for {
		if open := v.Approvals(); len(open) > 0 {
			return open[0], nil
		}
		if err := v.skip(ctx); err != nil {
			return client.Obligation{}, err
		}
	}
}

// Participants lists who is in the conversation now (joined or invited).
func (v *Conversation) Participants() []client.Participant {
	return client.Project(v.convID(), v.c.principal, v.currentSub().View()).Participants
}

// Invite invites a person by participant id (their principal id, which you
// learn outside the conversation for now) with a role: "member" if empty, or
// "owner", "guest" or "observer". They must Join.
func (v *Conversation) Invite(ctx context.Context, participantID, role string) error {
	return v.change(ctx, participantID, protocol.UpdateParticipantContent{Membership: "invite", Role: role})
}

// AddAgent adds one of the server agents to the conversation. It belongs to
// you and leaves when you do.
func (v *Conversation) AddAgent(ctx context.Context, agentID string) error {
	return v.change(ctx, "", protocol.UpdateParticipantContent{Membership: "join", AgentID: agentID})
}

// SetRole changes the role of a participant who has joined. Owners only.
func (v *Conversation) SetRole(ctx context.Context, participantID, role string) error {
	return v.change(ctx, participantID, protocol.UpdateParticipantContent{Membership: "join", Role: role})
}

// Remove takes a participant out of the conversation. Owners only.
func (v *Conversation) Remove(ctx context.Context, participantID string) error {
	return v.change(ctx, participantID, protocol.UpdateParticipantContent{Membership: "leave"})
}

// Leave leaves the conversation. The last owner cannot leave.
func (v *Conversation) Leave(ctx context.Context) error {
	return v.change(ctx, "", protocol.UpdateParticipantContent{Membership: "leave"})
}

func (v *Conversation) change(ctx context.Context, target string, c protocol.UpdateParticipantContent) error {
	if err := v.c.update(ctx, v.convID(), target, c); err != nil {
		return fmt.Errorf("robotelos: %s: %w", c.Membership, err)
	}
	return nil
}

// HasServerFeature reports whether the server of the current connection advertised the feature (see Client.HasServerFeature).
func (v *Conversation) HasServerFeature(name string) bool { return v.c.HasServerFeature(name) }

// MarkHeard records how much of the agent message eventID the listener heard (ADR 0038): the
// method is fixed to "estimate". The command id is made once, so a retry of the call after a lost
// response is idempotent. It sends to the conversation currently followed and does not look for
// the one the message was written in: after a succession that is the successor, which does not
// know the message, so the server answers unknown_target.
// spoke_before_end (ADR 0038 M14) goes only to a connection whose server advertised protocol.FeatureHeardSpokeBeforeEnd; any other
// gets the old shape without it, also after a reconnect to an older server.
func (v *Conversation) MarkHeard(ctx context.Context, eventID string, h protocol.HeardContent) error {
	id := protocol.NewID("cmd")
	conv := v.convID()
	var rcp protocol.Receipt
	err := v.c.call(ctx, "mark heard", func(ctx context.Context, cl *client.Client) (e error) {
		if !slices.Contains(cl.ServerFeatures(), protocol.FeatureHeardSpokeBeforeEnd) {
			h.SpokeBeforeEnd = "" // the old shape, which a server without the feature takes
		}
		rcp, e = cl.MarkHeard(ctx, conv, id, eventID, h)
		return e
	})
	if err != nil {
		return fmt.Errorf("robotelos: mark heard: %w", err)
	}
	if err := accepted(rcp); err != nil {
		return fmt.Errorf("robotelos: mark heard: %w", err)
	}
	return nil
}

// MarkRead records that the person has read the conversation up to the event eventID (ADR 0053). Every device of theirs sees it, in
// Projection().ReadUpTo and the Unread flag of each message. The command id is made once, so a retry after a lost response is
// idempotent; a mark at or before the stored one is accepted and changes nothing.
func (v *Conversation) MarkRead(ctx context.Context, eventID string) error {
	id := protocol.NewID("cmd")
	conv := v.convID()
	var rcp protocol.Receipt
	err := v.c.call(ctx, "mark read", func(ctx context.Context, cl *client.Client) (e error) {
		rcp, e = cl.MarkRead(ctx, conv, id, eventID)
		return e
	})
	if err != nil {
		return fmt.Errorf("robotelos: mark read: %w", err)
	}
	if err := accepted(rcp); err != nil {
		return fmt.Errorf("robotelos: mark read: %w", err)
	}
	return nil
}

// Surfaces lists the widgets of the conversation as they are now, with the actions their buttons may send (ADR 0054), the surfaces of
// obligations left out: those are answered with Approve, Reject and Choose. An app renders the basic catalog, or shows the fallback.
func (v *Conversation) Surfaces() []client.Surface {
	var out []client.Surface
	for _, s := range v.Projection().Surfaces {
		if s.ObligationID == "" {
			out = append(out, s)
		}
	}
	return out
}

// Act presses the button actionID of the widget surfaceID, at the revision the conversation shows now. The command id is made once, so a
// retry after a lost response is idempotent. IsStale tells whether the widget had changed since. What the action does is told in the
// conversation like any other work.
func (v *Conversation) Act(ctx context.Context, surfaceID, actionID string) error {
	revision := 0
	for _, s := range v.Surfaces() {
		if s.ID == surfaceID {
			revision = s.Revision
		}
	}
	if revision == 0 {
		return fmt.Errorf("robotelos: act on %s: no such widget", surfaceID)
	}
	id := protocol.NewID("cmd")
	conv := v.convID()
	var rcp protocol.Receipt
	err := v.c.call(ctx, "act", func(ctx context.Context, cl *client.Client) (e error) {
		rcp, e = cl.SurfaceAction(ctx, conv, id, surfaceID, revision, actionID)
		return e
	})
	if err != nil {
		return fmt.Errorf("robotelos: act on %s: %w", surfaceID, err)
	}
	if err := accepted(rcp); err != nil {
		return fmt.Errorf("robotelos: act on %s: %w", surfaceID, err)
	}
	return nil
}

// Ephemeral returns the live frames of the conversation (progress lines): what the server
// sends to a client that is listening, never stored and never replayed. After a reconnect the
// channel of the new subscription is returned; ask again.
func (v *Conversation) Ephemeral() <-chan protocol.EphemeralFrame { return v.currentSub().Ephemeral() }
