// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package client is a Go client for the Robotelos Conversation Protocol. It
// works over any transport.Conn and keeps a protocol.View per subscription.
package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/transport"
)

// ErrResnapshot means the server demanded a new snapshot; call Subscribe again.
var ErrResnapshot = errors.New("client: resnapshot required")

// ErrClosed means the connection ended.
var ErrClosed = errors.New("client: connection closed")

// ErrSlowConsumer means the consumer fell so far behind that the subscription's
// bounded queue overflowed and was dropped. Nothing is lost: the view's cursor
// is the last frame the consumer applied, so subscribing again with the view
// resumes from there. Use WithQueueLimit to change the bound.
var ErrSlowConsumer = errors.New("client: consumer too slow, queue overflowed; resubscribe to resume")

// Client speaks the message layer over one connection.
type Client struct {
	conn transport.Conn

	mu      sync.Mutex
	next    int
	pending map[string]chan protocol.Response
	subs    map[string]*Subscription
	done    chan struct{}
	err     error
	// features are what the server advertised at Initialize: this connection's, because a client speaks over one connection.
	features []string
}

// New starts a client on conn. Call Initialize before anything else.
func New(conn transport.Conn) *Client {
	c := &Client{
		conn:    conn,
		pending: map[string]chan protocol.Response{},
		subs:    map[string]*Subscription{},
		done:    make(chan struct{}),
	}
	go c.readLoop()
	return c
}

// Close closes the connection. It cancels no server-side work.
func (c *Client) Close() error { return c.conn.Close() }

func (c *Client) readLoop() {
	ctx := context.Background()
	for {
		raw, err := c.conn.Recv(ctx)
		if err != nil {
			c.finish(err)
			return
		}
		var env protocol.Envelope
		if json.Unmarshal(raw, &env) != nil {
			continue
		}
		switch env.Kind() {
		case "response":
			c.mu.Lock()
			ch := c.pending[env.ID]
			delete(c.pending, env.ID)
			c.mu.Unlock()
			if ch != nil {
				ch <- protocol.Response{ID: env.ID, OK: *env.OK, Result: env.Result, Error: env.Error}
			}
		case "push":
			c.route(env)
		}
	}
}

func (c *Client) route(env protocol.Envelope) {
	var probe struct {
		ConversationID string `json:"conversation_id"`
	}
	if json.Unmarshal(env.Body, &probe) != nil {
		return
	}
	c.mu.Lock()
	sub := c.subs[probe.ConversationID]
	c.mu.Unlock()
	if sub != nil {
		sub.enqueue(env)
	}
}

func (c *Client) finish(_ error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return
	}
	c.err = ErrClosed
	close(c.done)
	for _, s := range c.subs {
		s.close()
	}
}

// call sends a request and waits for its response.
func (c *Client) call(ctx context.Context, op string, body, out any) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("marshal %s: %w", op, err)
	}
	c.mu.Lock()
	if c.err != nil {
		c.mu.Unlock()
		return c.err
	}
	c.next++
	id := "r" + strconv.Itoa(c.next)
	ch := make(chan protocol.Response, 1)
	c.pending[id] = ch
	c.mu.Unlock()

	msg, err := json.Marshal(protocol.Request{ID: id, Op: op, Body: raw, Trace: traceOf(ctx)})
	if err != nil {
		return fmt.Errorf("marshal request: %w", err)
	}
	if err := c.conn.Send(ctx, msg); err != nil {
		c.drop(id)
		return fmt.Errorf("send %s: %w", op, err)
	}
	select {
	case resp := <-ch:
		return decodeResponse(op, resp, out)
	case <-c.done:
		// The read loop queues a response before it ends the client, so one may be waiting
		// next to the closed done. Take it: it is the reason, for example limit_exceeded.
		select {
		case resp := <-ch:
			return decodeResponse(op, resp, out)
		default:
			return ErrClosed
		}
	case <-ctx.Done():
		c.drop(id)
		return ctx.Err()
	}
}

// decodeResponse turns a response into the call's result or its protocol error.
func decodeResponse(op string, resp protocol.Response, out any) error {
	if !resp.OK {
		if resp.Error == nil {
			return &protocol.Error{Code: protocol.CodeInternal}
		}
		return resp.Error
	}
	if out != nil {
		if err := json.Unmarshal(resp.Result, out); err != nil {
			return fmt.Errorf("decode %s result: %w", op, err)
		}
	}
	return nil
}

func (c *Client) drop(id string) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

// Initialize negotiates versions and reports capabilities.
func (c *Client) Initialize(ctx context.Context, req protocol.InitializeRequest) (protocol.InitializeResult, error) {
	if len(req.ProtocolVersions) == 0 {
		req.ProtocolVersions = []string{protocol.Version}
	}
	var res protocol.InitializeResult
	err := c.call(ctx, protocol.OpInitialize, req, &res)
	if err == nil {
		c.mu.Lock()
		c.features = slices.Clone(res.Capabilities.Features)
		c.mu.Unlock()
	}
	return res, err
}

// UpdateCapabilities changes what the connection reports it can render. A server that sends widgets
// to a connection that can now render them demands a new snapshot of every conversation it follows
// (Subscription.Next returns ErrResnapshot): subscribe again.
func (c *Client) UpdateCapabilities(ctx context.Context, caps protocol.ClientCapabilities) (protocol.UpdateCapabilitiesResult, error) {
	var res protocol.UpdateCapabilitiesResult
	err := c.call(ctx, protocol.OpUpdateCapabilities, protocol.UpdateCapabilitiesRequest{Capabilities: caps.Raw()}, &res)
	return res, err
}

// RefreshAuth gives the server a new token for this connection before the old one
// expires (InitializeResult.SessionExpiresAt). The token must be for the same
// principal. A refused token leaves the connection to end at its old expiry.
func (c *Client) RefreshAuth(ctx context.Context, token string) (protocol.RefreshAuthResult, error) {
	var res protocol.RefreshAuthResult
	err := c.call(ctx, protocol.OpRefreshAuth, protocol.RefreshAuthRequest{Token: token}, &res)
	return res, err
}

// Command submits a command and returns its receipt. Retrying with the same
// command_id and payload is safe and returns the original receipt.
func (c *Client) Command(ctx context.Context, cmd protocol.Command) (protocol.Receipt, error) {
	var r protocol.Receipt
	err := c.call(ctx, protocol.OpCommand, cmd, &r)
	return r, err
}

// CreateConversation opens a direct conversation with an agent.
func (c *Client) CreateConversation(ctx context.Context, commandID, agentID, title string) (protocol.Receipt, error) {
	content, err := json.Marshal(protocol.CreateConversationContent{
		Kind: "direct", Title: title, Participants: []protocol.ParticipantRef{{AgentID: agentID}},
	})
	if err != nil {
		return protocol.Receipt{}, fmt.Errorf("marshal create_conversation: %w", err)
	}
	return c.Command(ctx, protocol.Command{CommandID: commandID, Type: protocol.CmdCreateConversation, Content: content})
}

// CreateGroup opens a group conversation. The agents (zero or more, by id) join
// at once and belong to the caller; others are invited or added later.
func (c *Client) CreateGroup(ctx context.Context, commandID, title string, agentIDs ...string) (protocol.Receipt, error) {
	refs := make([]protocol.ParticipantRef, 0, len(agentIDs))
	for _, id := range agentIDs {
		refs = append(refs, protocol.ParticipantRef{AgentID: id})
	}
	content, err := json.Marshal(protocol.CreateConversationContent{Kind: "group", Title: title, Participants: refs})
	if err != nil {
		return protocol.Receipt{}, fmt.Errorf("marshal create_conversation: %w", err)
	}
	return c.Command(ctx, protocol.Command{CommandID: commandID, Type: protocol.CmdCreateConversation, Content: content})
}

// UpdateParticipant changes who is in a conversation: invite, join or leave,
// with the roles the server allows. target is the participant the change is
// about; empty means yourself.
func (c *Client) UpdateParticipant(ctx context.Context, conversationID, commandID, target string, change protocol.UpdateParticipantContent) (protocol.Receipt, error) {
	content, err := json.Marshal(change)
	if err != nil {
		return protocol.Receipt{}, fmt.Errorf("marshal update_participant: %w", err)
	}
	cmd := protocol.Command{CommandID: commandID, Type: protocol.CmdUpdateParticipant, ConversationID: conversationID, Content: content}
	if target != "" {
		if cmd.Target, err = json.Marshal(protocol.UpdateParticipantTarget{ParticipantID: target}); err != nil {
			return protocol.Receipt{}, fmt.Errorf("marshal target: %w", err)
		}
	}
	return c.Command(ctx, cmd)
}

// SendMessage submits a text message that mentions participants. In a group
// conversation an agent answers only when it is mentioned.
func (c *Client) SendMessage(ctx context.Context, conversationID, commandID, text string, mentions []string) (protocol.Receipt, error) {
	cmd, err := textCommand(conversationID, commandID, text)
	if err != nil {
		return protocol.Receipt{}, err
	}
	if len(mentions) > 0 {
		content, err := json.Marshal(protocol.SubmitMessageContent{Parts: []protocol.Part{protocol.TextPart(text)}, Mentions: mentions})
		if err != nil {
			return protocol.Receipt{}, fmt.Errorf("marshal submit_message: %w", err)
		}
		cmd.Content = content
	}
	return c.Command(ctx, cmd)
}

// SendParts submits a message of the given parts, such as a text and a photo (ADR 0057 decision 1). The server checks a photo's type
// against its bytes.
func (c *Client) SendParts(ctx context.Context, conversationID, commandID string, parts []protocol.Part, mentions []string) (protocol.Receipt, error) {
	content, err := json.Marshal(protocol.SubmitMessageContent{Parts: parts, Mentions: mentions})
	if err != nil {
		return protocol.Receipt{}, fmt.Errorf("marshal submit_message: %w", err)
	}
	return c.Command(ctx, protocol.Command{CommandID: commandID, Type: protocol.CmdSubmitMessage, ConversationID: conversationID, Content: content})
}

// SendText submits a plain text message.
func (c *Client) SendText(ctx context.Context, conversationID, commandID, text string) (protocol.Receipt, error) {
	cmd, err := textCommand(conversationID, commandID, text)
	if err != nil {
		return protocol.Receipt{}, err
	}
	return c.Command(ctx, cmd)
}

func textCommand(conversationID, commandID, text string) (protocol.Command, error) {
	content, err := json.Marshal(protocol.SubmitMessageContent{Parts: []protocol.Part{protocol.TextPart(text)}})
	if err != nil {
		return protocol.Command{}, fmt.Errorf("marshal submit_message: %w", err)
	}
	return protocol.Command{
		CommandID: commandID, Type: protocol.CmdSubmitMessage, ConversationID: conversationID, Content: content,
	}, nil
}

// MarkHeard records how much of the agent message eventID the sender heard (ADR 0038). The method
// is always protocol.HeardMethodEstimate: a client reports its own playout counter, nothing else is
// accepted. A repeat with the same commandID is idempotent.
func (c *Client) MarkHeard(ctx context.Context, conversationID, commandID, eventID string, h protocol.HeardContent) (protocol.Receipt, error) {
	h.Method = protocol.HeardMethodEstimate
	content, err := json.Marshal(h)
	if err != nil {
		return protocol.Receipt{}, fmt.Errorf("marshal mark_heard: %w", err)
	}
	target, err := json.Marshal(protocol.MarkHeardTarget{EventID: eventID})
	if err != nil {
		return protocol.Receipt{}, fmt.Errorf("marshal target: %w", err)
	}
	return c.Command(ctx, protocol.Command{
		CommandID: commandID, Type: protocol.CmdMarkHeard, ConversationID: conversationID, Target: target, Content: content,
	})
}

// MarkRead records that the sender has read the conversation up to the event eventID (ADR 0053). Read state only moves forward: a
// mark at or before the stored one is accepted and changes nothing. A repeat with the same commandID is idempotent.
func (c *Client) MarkRead(ctx context.Context, conversationID, commandID, eventID string) (protocol.Receipt, error) {
	target, err := json.Marshal(protocol.MarkReadTarget{EventID: eventID})
	if err != nil {
		return protocol.Receipt{}, fmt.Errorf("marshal target: %w", err)
	}
	return c.Command(ctx, protocol.Command{
		CommandID: commandID, Type: protocol.CmdMarkRead, ConversationID: conversationID, Target: target,
	})
}

// SurfaceAction presses the button actionID of revision revision of the surface surfaceID (ADR 0054). It sends nothing else: what the
// action does is decided by whoever made the surface. A press on another revision than the current one is answered as stale. A repeat
// with the same commandID is idempotent.
func (c *Client) SurfaceAction(ctx context.Context, conversationID, commandID, surfaceID string, revision int, actionID string) (protocol.Receipt, error) {
	target, err := json.Marshal(protocol.SurfaceActionTarget{SurfaceID: surfaceID, Revision: revision})
	if err != nil {
		return protocol.Receipt{}, fmt.Errorf("marshal target: %w", err)
	}
	content, err := json.Marshal(protocol.SurfaceActionContent{ActionID: actionID})
	if err != nil {
		return protocol.Receipt{}, fmt.Errorf("marshal content: %w", err)
	}
	return c.Command(ctx, protocol.Command{
		CommandID: commandID, Type: protocol.CmdSurfaceAction, ConversationID: conversationID, Target: target, Content: content,
	})
}

// GetReceipt recovers the receipt of a command whose response was lost.
func (c *Client) GetReceipt(ctx context.Context, cmd protocol.Command) (protocol.Receipt, error) {
	var r protocol.Receipt
	err := c.call(ctx, protocol.OpGetReceipt, protocol.GetReceiptRequest{Command: cmd}, &r)
	return r, err
}

// ReadAfter reads frames after a cursor without subscribing.
func (c *Client) ReadAfter(ctx context.Context, conversationID string, cur protocol.Cursor, limit int) (protocol.ReadAfterResult, error) {
	var r protocol.ReadAfterResult
	err := c.call(ctx, protocol.OpReadAfter, protocol.ReadAfterRequest{ConversationID: conversationID, Cursor: cur, Limit: limit}, &r)
	return r, err
}

// Subscribe subscribes to a conversation. With a loaded prior view it asks
// to resume from the view's cursor; the server may answer with a snapshot
// instead, which replaces the view.
func (c *Client) Subscribe(ctx context.Context, conversationID string, prior *protocol.View, opts ...SubscribeOption) (*Subscription, error) {
	sub := &Subscription{conversationID: conversationID, sig: make(chan struct{}, 1), done: make(chan struct{}), limit: DefaultQueueLimit, ephemeral: make(chan protocol.EphemeralFrame, ephemeralBuffer)}
	for _, o := range opts {
		o(sub)
	}
	req := protocol.SubscribeRequest{ConversationID: conversationID}
	if prior != nil && prior.Loaded() {
		sub.view = *prior
		cur := prior.Cursor
		req.Cursor = &cur
	}
	// Register before the request so no push can arrive unrouted.
	c.mu.Lock()
	c.subs[conversationID] = sub
	c.mu.Unlock()
	var res protocol.SubscribeResult
	if err := c.call(ctx, protocol.OpSubscribe, req, &res); err != nil {
		c.mu.Lock()
		delete(c.subs, conversationID)
		c.mu.Unlock()
		return nil, err
	}
	sub.mu.Lock()
	sub.upToDate = res.UpToDate
	switch {
	case res.Snapshot != nil:
		sub.view = protocol.View{}
		sub.view.ApplySnapshot(*res.Snapshot)
	case res.Resumed && res.Cursor != nil:
		sub.view.ApplyResume(*res.Cursor)
	}
	sub.mu.Unlock()
	return sub, nil
}

// Unsubscribe releases a subscription. It never cancels work.
func (c *Client) Unsubscribe(ctx context.Context, conversationID string) error {
	err := c.call(ctx, protocol.OpUnsubscribe, protocol.UnsubscribeRequest{ConversationID: conversationID}, nil)
	c.mu.Lock()
	if s := c.subs[conversationID]; s != nil {
		s.close()
		delete(c.subs, conversationID)
	}
	c.mu.Unlock()
	return err
}

// DefaultQueueLimit is the default bound on frames waiting for the consumer.
const DefaultQueueLimit = 4096

// SubscribeOption configures a subscription.
type SubscribeOption func(*Subscription)

// WithQueueLimit bounds the number of frames that may wait for the consumer. A
// consumer that falls further behind gets ErrSlowConsumer and resumes from its
// checkpoint, instead of the process growing without limit.
func WithQueueLimit(n int) SubscribeOption {
	return func(s *Subscription) { s.limit = max(n, 1) }
}

type entry struct {
	frame    *protocol.Frame // nil for a marker-only entry
	upToDate bool            // the journal's end was reached after this entry
	resnap   bool
}

// Subscription delivers the frames of one conversation in cursor order and
// applies them to its View. Consume it with Next or NextBatch; the cursor of
// the last frame handed out is the checkpoint (Checkpoint), which is safe to
// persist because it only advances as the consumer takes frames.
type Subscription struct {
	conversationID string
	limit          int

	mu       sync.Mutex
	view     protocol.View
	queue    []entry
	queued   int
	closed   bool
	overflow bool
	upToDate bool
	sig      chan struct{}
	done     chan struct{} // closed when the subscription ends

	// ephemeral carries live frames (progress). It is bounded: when the consumer is slow the
	// oldest frame is dropped, because an ephemeral frame is never worth blocking for.
	ephemeral chan protocol.EphemeralFrame

	// echoes remembers, for a bounded time and number, which of this client's
	// own commands the consumer has seen come back in the stream.
	echoes    map[string]time.Time
	echoOrder []string
	echoWait  map[string][]chan struct{}
}

const (
	echoTTL = 10 * time.Minute
	echoCap = 1024
)

// noteEchoLocked records that the command with this id was applied from the
// stream and wakes whoever awaits it. The caller holds s.mu.
func (s *Subscription) noteEchoLocked(id string, now time.Time) {
	if s.echoes == nil {
		s.echoes = map[string]time.Time{}
	}
	for len(s.echoOrder) > 0 && (len(s.echoOrder) >= echoCap || now.Sub(s.echoes[s.echoOrder[0]]) > echoTTL) {
		delete(s.echoes, s.echoOrder[0])
		s.echoOrder = s.echoOrder[1:]
	}
	s.echoes[id] = now
	s.echoOrder = append(s.echoOrder, id)
	for _, ch := range s.echoWait[id] {
		close(ch)
	}
	delete(s.echoWait, id)
}

// AwaitEcho blocks until the event produced by the command with this
// command_id has been applied to the view, that is, until it came back through
// the stream with the echo in unsigned.command_id. It is the equivalent of an
// optimistic client waiting for its own write to be confirmed. The echo is
// applied only when the consumer takes frames, so another goroutine must be
// consuming (Next, NextBatch or Follow); AwaitEcho does not consume. Echoes are
// remembered for ten minutes and at most 1024 of them, so call it soon after
// the command returns.
func (s *Subscription) AwaitEcho(ctx context.Context, commandID string) error {
	s.mu.Lock()
	if _, ok := s.echoes[commandID]; ok {
		s.mu.Unlock()
		return nil
	}
	if s.closed {
		s.mu.Unlock()
		return ErrClosed
	}
	ch := make(chan struct{})
	if s.echoWait == nil {
		s.echoWait = map[string][]chan struct{}{}
	}
	s.echoWait[commandID] = append(s.echoWait[commandID], ch)
	s.mu.Unlock()
	select {
	case <-ch:
		return nil
	case <-s.done:
		return ErrClosed
	case <-ctx.Done():
		return ctx.Err()
	}
}

// WaitUpToDate consumes frames until the subscription has caught up with the
// end of the journal, as a first load would ("preload"). It returns at once if
// the subscription is already up to date, for example right after a snapshot.
// It takes the frames itself, so do not run another consumer at the same time.
func (s *Subscription) WaitUpToDate(ctx context.Context) error {
	for !s.UpToDate() {
		if _, err := s.NextBatch(ctx, 256); err != nil {
			return err
		}
	}
	return nil
}

// View returns a copy of the current view.
func (s *Subscription) View() protocol.View {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.view
	v.State = make(map[protocol.StateKey]protocol.Event, len(s.view.State))
	maps.Copy(v.State, s.view.State)
	v.Timeline = append([]protocol.Event(nil), s.view.Timeline...)
	return v
}

// State returns the current state events of one type, in no particular order. Unlike View it
// does not copy the timeline.
func (s *Subscription) State(eventType string) []protocol.Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []protocol.Event
	for k, e := range s.view.State {
		if k.Type == eventType {
			out = append(out, e)
		}
	}
	return out
}

// Checkpoint is the cursor of the last frame the consumer has taken. Persist it
// to resume later; pass the view (or a view at this cursor) to Subscribe.
func (s *Subscription) Checkpoint() protocol.Cursor {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.view.Cursor
}

// UpToDate reports whether, at the frame the consumer last took, the server had
// no more events to send. It is false while the consumer is catching up.
func (s *Subscription) UpToDate() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.upToDate
}

func (s *Subscription) enqueue(env protocol.Envelope) {
	s.mu.Lock()
	switch env.Push {
	case protocol.PushResnapshot:
		s.queue = append(s.queue, entry{resnap: true})
	case protocol.PushEphemeral:
		var ef protocol.EphemeralFrame
		if !s.closed && json.Unmarshal(env.Body, &ef) == nil {
			select {
			case s.ephemeral <- ef:
			default:
				select { // full: drop the oldest, keep the newest
				case <-s.ephemeral:
				default:
				}
				select {
				case s.ephemeral <- ef:
				default:
				}
			}
		}
	case protocol.PushFrames:
		var fp protocol.FramesPush
		if json.Unmarshal(env.Body, &fp) == nil {
			for i := range fp.Frames {
				last := i == len(fp.Frames)-1
				fr := fp.Frames[i]
				s.queue = append(s.queue, entry{frame: &fr, upToDate: last && fp.UpToDate})
				s.queued++
			}
			if len(fp.Frames) == 0 && fp.UpToDate {
				s.queue = append(s.queue, entry{upToDate: true})
			}
		}
	}
	if s.queued > s.limit && !s.overflow {
		s.overflow = true
		s.queue, s.queued = nil, 0
	}
	s.mu.Unlock()
	s.wake()
}

func (s *Subscription) close() {
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		close(s.done)
		if s.ephemeral != nil {
			close(s.ephemeral)
		}
	}
	s.mu.Unlock()
	s.wake()
}

func (s *Subscription) wake() {
	select {
	case s.sig <- struct{}{}:
	default:
	}
}

// Next returns the next frame after applying it to the view. It returns
// ErrResnapshot when the server demands a snapshot, protocol.ErrGap when a
// frame skipped the sequence, ErrSlowConsumer when the bounded queue overflowed,
// and ErrClosed when the connection ended.
func (s *Subscription) Next(ctx context.Context) (protocol.Frame, error) {
	frames, err := s.NextBatch(ctx, 1)
	if err != nil {
		return protocol.Frame{}, err
	}
	return frames[0], nil
}

// NextBatch waits for at least one frame, then takes up to max frames that are
// already queued, applies them to the view in order and returns them. Handle
// the batch, then persist Checkpoint: that is the pull-based pattern, where the
// consumer sets the pace.
func (s *Subscription) NextBatch(ctx context.Context, limit int) ([]protocol.Frame, error) {
	if limit < 1 {
		limit = 1
	}
	var out []protocol.Frame
	for {
		s.mu.Lock()
		for len(out) < limit && len(s.queue) > 0 && !s.overflow {
			e := s.queue[0]
			s.queue = s.queue[1:]
			if e.resnap {
				s.mu.Unlock()
				return out, ErrResnapshot
			}
			if e.frame != nil {
				s.queued--
				applied, err := s.view.ApplyFrame(*e.frame)
				if err != nil {
					s.mu.Unlock()
					return out, err
				}
				if applied {
					out = append(out, *e.frame)
					if u := e.frame.Event.Unsigned; u != nil && u.CommandID != "" {
						s.noteEchoLocked(u.CommandID, time.Now())
					}
				}
			}
			s.upToDate = e.upToDate
		}
		overflow, closed := s.overflow, s.closed
		pending := len(s.queue) > 0
		s.mu.Unlock()

		switch {
		case overflow && len(out) == 0:
			return nil, ErrSlowConsumer
		case len(out) > 0 && (len(out) == limit || !pending):
			return out, nil
		case pending:
			continue
		case closed:
			if len(out) > 0 {
				return out, nil
			}
			return nil, ErrClosed
		}
		select {
		case <-s.sig:
		case <-ctx.Done():
			return out, ctx.Err()
		}
	}
}

// AnswerObligation answers an approval. The version and the digest are taken
// from the obligation in the subscription's view, so the answer is bound to
// what this client was shown, never to anything a surface carries. choice is
// protocol.AnswerApprove or protocol.AnswerReject. A STALE disposition means
// the obligation changed or was already answered.
func (c *Client) AnswerObligation(ctx context.Context, sub *Subscription, obligationID, choice string) (protocol.Receipt, error) {
	v := sub.View()
	oc, ok := v.Obligation(obligationID)
	if !ok {
		return protocol.Receipt{}, fmt.Errorf("client: obligation %q is not in the view", obligationID)
	}
	target, err := json.Marshal(protocol.AnswerObligationTarget{ObligationID: obligationID, ExpectedVersion: oc.Version})
	if err != nil {
		return protocol.Receipt{}, fmt.Errorf("marshal target: %w", err)
	}
	in := protocol.AnswerObligationContent{Answer: protocol.Answer{Kind: choice}}
	if oc.Target != nil {
		in.RequestDigest = oc.Target.EffectiveDigest
	}
	content, err := json.Marshal(in)
	if err != nil {
		return protocol.Receipt{}, fmt.Errorf("marshal content: %w", err)
	}
	return c.Command(ctx, protocol.Command{
		CommandID: protocol.NewID("cmd"), Type: protocol.CmdAnswerObligation,
		ConversationID: sub.conversationID, Target: target, Content: content,
	})
}

// SelectOption answers a choice obligation by tap: the answer names the option id and is
// bound to the version of the obligation in the subscription's view.
func (c *Client) SelectOption(ctx context.Context, sub *Subscription, obligationID, optionID string) (protocol.Receipt, error) {
	oc, ok := sub.View().Obligation(obligationID)
	if !ok {
		return protocol.Receipt{}, fmt.Errorf("client: obligation %q is not in the view", obligationID)
	}
	target, err := json.Marshal(protocol.AnswerObligationTarget{ObligationID: obligationID, ExpectedVersion: oc.Version})
	if err != nil {
		return protocol.Receipt{}, fmt.Errorf("marshal target: %w", err)
	}
	content, err := json.Marshal(protocol.AnswerObligationContent{Answer: protocol.Answer{Kind: protocol.AnswerSelect, OptionID: optionID}})
	if err != nil {
		return protocol.Receipt{}, fmt.Errorf("marshal content: %w", err)
	}
	return c.Command(ctx, protocol.Command{
		CommandID: protocol.NewID("cmd"), Type: protocol.CmdAnswerObligation,
		ConversationID: sub.conversationID, Target: target, Content: content,
	})
}

// ephemeralBuffer is how many ephemeral frames wait for a slow consumer.
const ephemeralBuffer = 64

// Ephemeral returns the live frames of this conversation (progress): frames sent while
// the client is subscribed, never replayed and not part of the view. The channel closes
// when the subscription ends. A consumer that does not read loses the oldest frames; an
// ephemeral frame is never a business fact.
func (s *Subscription) Ephemeral() <-chan protocol.EphemeralFrame { return s.ephemeral }

// ServerFeatures are the features the server of this connection advertised at Initialize, or none before it answered.
func (c *Client) ServerFeatures() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.features)
}
