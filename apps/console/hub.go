// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/client/dial"
)

// ConnectRequest describes one client connection (one tab in the UI).
type ConnectRequest struct {
	Name      string `json:"name"`
	Transport string `json:"transport"` // ws, grpc or sse
	URL       string `json:"url"`
	Token     string `json:"token"`
}

// SessionInfo is returned to the UI after a connection is made.
type SessionInfo struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Transport string `json:"transport"`
	Principal string `json:"principal"`
}

// ViewDTO is what the UI receives for one conversation of one session: the
// client SDK's projection plus connection status and the raw event log.
type ViewDTO struct {
	client.Conversation
	SessionID string   `json:"sessionId"`
	Status    string   `json:"status"`   // live, closed, resnapshot, gap, slow
	UpToDate  bool     `json:"upToDate"` // the server had no more events to send at the last frame taken
	Error     string   `json:"error,omitempty"`
	Events    []string `json:"events"` // raw event JSON in arrival order
}

type convSub struct {
	sub *client.Subscription
	log []string
}

type session struct {
	info SessionInfo
	req  ConnectRequest

	mu     sync.Mutex
	c      *client.Client
	subs   map[string]*convSub
	cancel context.CancelFunc
}

// Hub owns all client sessions of the console. It is bound to the Wails
// frontend; every exported method is callable from JavaScript.
type Hub struct {
	ctx  context.Context
	emit func(name string, data any)

	mu       sync.Mutex
	next     int
	sessions map[string]*session
	convs    map[string]bool

	embedded *embeddedServer // only with CONSOLE_EMBEDDED=1, and in tests
	live     ServerInfo      // the local stack, when there is no embedded server
}

// NewHub returns a Hub that publishes UI events through emit.
func NewHub(emit func(name string, data any)) *Hub {
	return &Hub{ctx: context.Background(), emit: emit, sessions: map[string]*session{}, convs: map[string]bool{}}
}

func (s *session) connect(ctx context.Context) error {
	c, err := dial.Client(ctx, dial.Options{Transport: s.req.Transport, URL: s.req.URL, Token: s.req.Token})
	if err != nil {
		return err
	}
	res, err := c.Initialize(ctx, protocol.InitializeRequest{
		Client:       protocol.ClientInfo{Name: "robotelos-console", Version: "0.1.0", Kind: "adapter"},
		Capabilities: protocol.EphemeralCapabilities(),
	})
	if err != nil {
		_ = c.Close()
		return fmt.Errorf("initialize: %w", err)
	}
	s.mu.Lock()
	s.c = c
	s.info.Principal = res.Principal
	s.mu.Unlock()
	return nil
}

// Connect opens a new client connection and returns its session.
func (h *Hub) Connect(req ConnectRequest) (SessionInfo, error) {
	h.mu.Lock()
	h.next++
	id := fmt.Sprintf("s%d", h.next)
	h.mu.Unlock()
	s := &session{
		info: SessionInfo{ID: id, Name: req.Name, Transport: req.Transport},
		req:  req,
		subs: map[string]*convSub{},
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	if err := s.connect(ctx); err != nil {
		cancel()
		return SessionInfo{}, err
	}
	h.mu.Lock()
	h.sessions[id] = s
	h.mu.Unlock()
	return s.info, nil
}

func (h *Hub) get(id string) (*session, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s, ok := h.sessions[id]
	if !ok {
		return nil, fmt.Errorf("unknown session %q", id)
	}
	return s, nil
}

// Disconnect closes a session's connection. It cancels no work on the server.
func (h *Hub) Disconnect(sessionID string) error {
	s, err := h.get(sessionID)
	if err != nil {
		return err
	}
	h.mu.Lock()
	delete(h.sessions, sessionID)
	h.mu.Unlock()
	s.cancel()
	s.mu.Lock()
	c := s.c
	s.mu.Unlock()
	return c.Close()
}

func (h *Hub) rememberConversation(id string) {
	h.mu.Lock()
	h.convs[id] = true
	list := make([]string, 0, len(h.convs))
	for c := range h.convs {
		list = append(list, c)
	}
	h.mu.Unlock()
	sort.Strings(list)
	h.emit("conversations", list)
}

// Conversations lists every conversation id any session created or opened.
func (h *Hub) Conversations() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	list := make([]string, 0, len(h.convs))
	for c := range h.convs {
		list = append(list, c)
	}
	sort.Strings(list)
	return list
}

// CreateConversation opens a direct conversation with an agent and subscribes to it.
func (h *Hub) CreateConversation(sessionID, agentID, title string) (string, error) {
	s, err := h.get(sessionID)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	c := s.c
	s.mu.Unlock()
	rcp, err := c.CreateConversation(context.Background(), protocol.NewID("cmd"), agentID, title)
	if err != nil {
		return "", err
	}
	if rcp.Disposition != protocol.Accepted {
		return "", fmt.Errorf("%s: %s", rcp.Disposition, rcpError(rcp))
	}
	h.rememberConversation(rcp.ConversationID)
	return rcp.ConversationID, h.Subscribe(sessionID, rcp.ConversationID)
}

func rcpError(r protocol.Receipt) string {
	if r.Error == nil {
		return ""
	}
	return r.Error.Error()
}

// Subscribe starts delivering a conversation to a session.
func (h *Hub) Subscribe(sessionID, conversationID string) error {
	s, err := h.get(sessionID)
	if err != nil {
		return err
	}
	s.mu.Lock()
	c := s.c
	_, already := s.subs[conversationID]
	s.mu.Unlock()
	if already {
		return nil
	}
	sub, err := c.Subscribe(context.Background(), conversationID, nil)
	if err != nil {
		return err
	}
	h.rememberConversation(conversationID)
	h.startPump(s, conversationID, sub, nil)
	return nil
}

func (h *Hub) startPump(s *session, convID string, sub *client.Subscription, prior []string) {
	cs := &convSub{sub: sub, log: prior}
	v := sub.View()
	if prior == nil { // a fresh subscription starts with what the snapshot contained
		state := make([]protocol.Event, 0, len(v.State))
		for _, e := range v.State {
			state = append(state, e)
		}
		sort.Slice(state, func(i, j int) bool {
			return state[i].CreatedAt < state[j].CreatedAt || (state[i].CreatedAt == state[j].CreatedAt && state[i].EventID < state[j].EventID)
		})
		for _, e := range state {
			cs.log = append(cs.log, rawEvent(e))
		}
		for _, e := range v.Timeline {
			cs.log = append(cs.log, rawEvent(e))
		}
	}
	s.mu.Lock()
	s.subs[convID] = cs
	s.mu.Unlock()
	h.emitView(s, convID, cs, "live", "")
	go h.pumpEphemeral(s, convID, sub)
	go func() {
		ctx := context.Background()
		for {
			// Take frames in batches and render once per batch: the consumer sets the pace.
			batch, err := sub.NextBatch(ctx, 64)
			if len(batch) > 0 {
				s.mu.Lock()
				for _, f := range batch {
					cs.log = append(cs.log, rawEvent(f.Event))
				}
				s.mu.Unlock()
				h.emitView(s, convID, cs, "live", "")
			}
			if err != nil {
				status := "closed"
				switch {
				case errors.Is(err, client.ErrResnapshot):
					status = "resnapshot"
				case errors.Is(err, protocol.ErrGap):
					status = "gap"
				case errors.Is(err, client.ErrSlowConsumer):
					status = "slow"
				}
				h.emitView(s, convID, cs, status, err.Error())
				return
			}
		}
	}()
}

func rawEvent(e protocol.Event) string {
	b, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return err.Error()
	}
	return string(b)
}

// Send submits a text message.
func (h *Hub) Send(sessionID, conversationID, text string) (protocol.Receipt, error) {
	s, err := h.get(sessionID)
	if err != nil {
		return protocol.Receipt{}, err
	}
	s.mu.Lock()
	c := s.c
	s.mu.Unlock()
	return c.SendText(context.Background(), conversationID, protocol.NewID("cmd"), text)
}

// Reconnect drops the session's connection and opens a new one, then resumes
// every subscription from its last cursor. Missed events arrive as frames.
func (h *Hub) Reconnect(sessionID string) error {
	s, err := h.get(sessionID)
	if err != nil {
		return err
	}
	s.mu.Lock()
	old := s.c
	type prior struct {
		conv string
		view protocol.View
		log  []string
	}
	var priors []prior
	for id, cs := range s.subs {
		priors = append(priors, prior{id, cs.sub.View(), append([]string(nil), cs.log...)})
	}
	s.mu.Unlock()
	_ = old.Close()
	if err := s.connect(context.Background()); err != nil {
		return err
	}
	s.mu.Lock()
	c := s.c
	s.mu.Unlock()
	for _, p := range priors {
		view := p.view
		sub, err := c.Subscribe(context.Background(), p.conv, &view)
		if err != nil {
			return fmt.Errorf("resume %s: %w", p.conv, err)
		}
		h.startPump(s, p.conv, sub, p.log)
	}
	return nil
}

func (h *Hub) emitView(s *session, convID string, cs *convSub, status, errText string) {
	s.mu.Lock()
	info, events := s.info, append([]string{}, cs.log...) // a reconnect writes both
	s.mu.Unlock()
	h.emit("view:"+info.ID, ViewDTO{
		Conversation: client.Project(convID, info.Principal, cs.sub.View()),
		SessionID:    info.ID, Status: status, Error: errText, UpToDate: cs.sub.UpToDate(), Events: events,
	})
}

// Answer answers an approval with "approve" or "reject". The digest and the
// version come from the obligation this session has in its view.
func (h *Hub) Answer(sessionID, conversationID, obligationID, choice string) (protocol.Receipt, error) {
	s, err := h.get(sessionID)
	if err != nil {
		return protocol.Receipt{}, err
	}
	s.mu.Lock()
	c := s.c
	cs := s.subs[conversationID]
	s.mu.Unlock()
	if cs == nil {
		return protocol.Receipt{}, fmt.Errorf("session %s is not subscribed to %s", sessionID, conversationID)
	}
	return c.AnswerObligation(context.Background(), cs.sub, obligationID, choice)
}

// Select answers a choice by tapping one option.
func (h *Hub) Select(sessionID, conversationID, obligationID, optionID string) (protocol.Receipt, error) {
	s, err := h.get(sessionID)
	if err != nil {
		return protocol.Receipt{}, err
	}
	s.mu.Lock()
	c := s.c
	cs := s.subs[conversationID]
	s.mu.Unlock()
	if cs == nil {
		return protocol.Receipt{}, fmt.Errorf("session %s is not subscribed to %s", sessionID, conversationID)
	}
	return c.SelectOption(context.Background(), cs.sub, obligationID, optionID)
}

// ProgressDTO is a live status line of a conversation. It is shown while it is fresh and
// is never part of the conversation.
type ProgressDTO struct {
	ConversationID string `json:"conversationId"`
	Key            string `json:"key"`
	Text           string `json:"text"`
}

// pumpEphemeral forwards the live frames of a subscription to the UI as "progress:<session>".
func (h *Hub) pumpEphemeral(s *session, convID string, sub *client.Subscription) {
	for f := range sub.Ephemeral() {
		if p, ok := f.Progress(); ok {
			h.emit("progress:"+s.info.ID, ProgressDTO{ConversationID: convID, Key: f.Key, Text: p.Text})
		}
	}
}

// SurfaceAction is the bridge from an A2UI action to a protocol command. A
// surface action is only an intent: it is mapped to a command here, and the
// authority checks stay on the server. Unknown actions are refused. A button of a
// widget (robotelos.surface_action) sends its action_id; the UI adds the surface_id
// and the revision it shows, and the press carries nothing else (ADR 0054).
func (h *Hub) SurfaceAction(sessionID, conversationID, name string, context map[string]any) (protocol.Receipt, error) {
	if name == protocol.CmdSurfaceAction {
		return h.press(sessionID, conversationID, context)
	}
	if name != protocol.CmdAnswerObligation {
		return protocol.Receipt{}, fmt.Errorf("unsupported surface action %q", name)
	}
	oblID, _ := context["obligation_id"].(string)
	if opt, _ := context["option_id"].(string); oblID != "" && opt != "" {
		return h.Select(sessionID, conversationID, oblID, opt)
	}
	choice, _ := context["choice"].(string)
	if oblID == "" || choice == "" {
		return protocol.Receipt{}, errors.New("surface action needs obligation_id and choice")
	}
	return h.Answer(sessionID, conversationID, oblID, choice)
}

// press sends the press of a widget's button: surface_id, revision and action_id, and nothing else of the context.
func (h *Hub) press(sessionID, conversationID string, values map[string]any) (protocol.Receipt, error) {
	surface, _ := values["surface_id"].(string)
	action, _ := values["action_id"].(string)
	revision, _ := values["revision"].(float64)
	if surface == "" || action == "" || revision < 1 || revision != float64(int(revision)) {
		return protocol.Receipt{}, errors.New("a press needs surface_id, revision and action_id")
	}
	s, err := h.get(sessionID)
	if err != nil {
		return protocol.Receipt{}, err
	}
	s.mu.Lock()
	c := s.c
	_, subscribed := s.subs[conversationID]
	s.mu.Unlock()
	if !subscribed {
		return protocol.Receipt{}, fmt.Errorf("session %s is not subscribed to %s", sessionID, conversationID)
	}
	return c.SurfaceAction(context.Background(), conversationID, protocol.NewID("cmd"), surface, int(revision), action)
}
