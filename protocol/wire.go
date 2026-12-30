// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package protocol defines the wire types of the Robotelos Conversation Protocol
// (RoboCoP) and the reducer every client uses to build a view. It has no I/O and
// no dependency outside the standard library. See
// docs/architecture/protocol-v1-proposal.md for the specification.
package protocol

import (
	"encoding/json"
	"fmt"
)

// Versions supported by this implementation.
const (
	Version             = "1"
	ConversationVersion = 1
	DefaultEpoch        = "e1"
)

// First-party event types (proposal section 6.3).
const (
	TypeConversation = "robotelos.conversation"
	TypeParticipant  = "robotelos.participant"
	TypeMessage      = "robotelos.message"
	TypeOutcome      = "robotelos.outcome"
	// TypeHeard records how much of an agent message a listener heard (ADR 0038). The server writes it
	// from robotelos.mark_heard; it is related to the message by RelAnnotation.
	TypeHeard = "robotelos.heard"
	// TypeRead is how far a member has read the conversation (ADR 0053): a state event keyed by the member, written by the server from
	// robotelos.mark_read, that only moves forward. Every device of the member gets it, so they agree on what is new.
	TypeRead = "robotelos.read"
)

// First-party command types (proposal section 8.2).
const (
	CmdCreateConversation = "robotelos.create_conversation"
	CmdSubmitMessage      = "robotelos.submit_message"
	CmdUpdateParticipant  = "robotelos.update_participant"
	// CmdMarkHeard records how much of an agent message the sender heard (ADR 0038).
	CmdMarkHeard = "robotelos.mark_heard"
	// CmdMarkRead records that the sender has read the conversation up to an event (ADR 0053).
	CmdMarkRead = "robotelos.mark_read"
)

// Connection operations (proposal section 9).
const (
	OpInitialize  = "initialize"
	OpCommand     = "command"
	OpSubscribe   = "subscribe"
	OpReadAfter   = "read_after"
	OpGetReceipt  = "get_receipt"
	OpUnsubscribe = "unsubscribe"
	// OpRefreshAuth replaces the token of an open connection before it expires.
	OpRefreshAuth = "refresh_auth"
)

// Push kinds.
const (
	PushFrames     = "frames"
	PushResnapshot = "resnapshot_required"
)

// Receipt dispositions (proposal section 8.3).
const (
	Accepted = "ACCEPTED"
	Rejected = "REJECTED"
	Conflict = "CONFLICT"
	Stale    = "STALE"
)

// Stable error codes (proposal section 8.3).
const (
	CodeNotAuthenticated    = "not_authenticated"
	CodeNotAuthorized       = "not_authorized"
	CodeNotParticipant      = "not_participant"
	CodeInvalidCommand      = "invalid_command"
	CodePayloadTooLarge     = "payload_too_large"
	CodeUnsupportedVersion  = "unsupported_version"
	CodeCommandConflict     = "command_conflict"
	CodeUnknownConversation = "unknown_conversation"
	// CodeConversationEnded: the conversation reached the end of its segment and
	// continues in the successor named in Error.Successor.
	CodeConversationEnded = "conversation_ended"
	CodeUnknownTarget     = "unknown_target"
	CodeCursorExpired     = "cursor_expired"
	CodeEpochChanged      = "epoch_changed"
	// CodeLimitExceeded: the principal holds as many connections, or the connection follows as many
	// conversations, as the server allows. Close one first. Not retryable as it stands.
	CodeLimitExceeded = "limit_exceeded"
	// CodeRateLimited: the principal sends commands faster than the server allows. Retryable; the
	// error says in retry_after_ms how long to wait.
	CodeRateLimited = "rate_limited"
	CodeInternal    = "internal"
)

// Error is the protocol error. It is also a Go error.
type Error struct {
	Code      string `json:"code"`
	Message   string `json:"message,omitempty"`
	Retryable bool   `json:"retryable,omitempty"`
	// RetryAfterMs, when set on a retryable error, is how long the client should
	// wait at least before it tries again (for example after rate_limited).
	RetryAfterMs int `json:"retry_after_ms,omitempty"`
	// Successor is the conversation to continue in, on conversation_ended.
	Successor string `json:"successor,omitempty"`
}

func (e *Error) Error() string {
	if e.Message == "" {
		return e.Code
	}
	return e.Code + ": " + e.Message
}

// Request is a client-to-server message.
type Request struct {
	ID    string          `json:"id"`
	Op    string          `json:"op"`
	Body  json.RawMessage `json:"body,omitempty"`
	Trace *Trace          `json:"trace,omitempty"`
}

// Trace carries W3C trace context across the message layer, for transports with
// no headers of their own (WebSocket, SSE messages, in-memory). It is optional;
// a server that ignores it loses nothing but the link between traces.
// Baggage is a W3C Baggage string. A server reads only the member
// RunIDBaggageKey from it and ignores the rest.
type Trace struct {
	Traceparent string `json:"traceparent,omitempty"`
	Tracestate  string `json:"tracestate,omitempty"`
	Baggage     string `json:"baggage,omitempty"`
}

// Response answers a Request with the same ID.
type Response struct {
	ID     string          `json:"id"`
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *Error          `json:"error,omitempty"`
}

// Push is an unsolicited server-to-client message.
type Push struct {
	Push string          `json:"push"`
	Body json.RawMessage `json:"body"`
}

// Envelope decodes any message of the message layer. Exactly one of a
// request, a response or a push is meaningful, as told by Kind.
type Envelope struct {
	ID     string          `json:"id,omitempty"`
	Op     string          `json:"op,omitempty"`
	OK     *bool           `json:"ok,omitempty"`
	Push   string          `json:"push,omitempty"`
	Body   json.RawMessage `json:"body,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *Error          `json:"error,omitempty"`
	Trace  *Trace          `json:"trace,omitempty"`
}

// Kind classifies an envelope.
func (e Envelope) Kind() string {
	switch {
	case e.Push != "":
		return "push"
	case e.Op != "":
		return "request"
	case e.OK != nil:
		return "response"
	}
	return ""
}

// Relation references an earlier event of the same conversation.
type Relation struct {
	EventID string `json:"event_id"`
	RelType string `json:"rel_type"`
}

// Relation types defined for v1.
const (
	RelReply = "robotelos.reply"
	RelCause = "robotelos.cause"
	// RelAnnotation relates an event that adds a fact to an earlier event without changing it
	// (INV-21). Only the server writes it: a submit_message relation of this type is refused.
	RelAnnotation = "robotelos.annotation"
)

// Unsigned carries per-reader additions that are never part of an event's identity.
type Unsigned struct {
	CommandID string `json:"command_id,omitempty"`
}

// Event is a fact of a conversation (proposal section 6).
type Event struct {
	EventID        string          `json:"event_id"`
	ConversationID string          `json:"conversation_id"`
	Type           string          `json:"type"`
	Sender         string          `json:"sender"`
	CreatedAt      string          `json:"created_at"`
	Content        json.RawMessage `json:"content"`
	StateKey       *string         `json:"state_key,omitempty"`
	Relations      []Relation      `json:"relations,omitempty"`
	Unsigned       *Unsigned       `json:"unsigned,omitempty"`
	// Via is the path the sender's connection came by, as the server authenticated it (server.Principal.Via). It is
	// stored with the event and never sent to a client: it names the operator's gateway credential. Empty means that
	// the path is not known, never that it was direct. An event of an agent has none.
	Via string `json:"via,omitempty" jsonschema:"stored by the server only, never sent to a client"`
}

// IsState reports whether the event is a state event.
func (e Event) IsState() bool { return e.StateKey != nil }

// Cursor is a position in one view of one conversation.
type Cursor struct {
	ProjectionID string `json:"projection_id"`
	Epoch        string `json:"epoch"`
	Sequence     uint64 `json:"sequence"`
}

// Frame places an event at a position of a view.
type Frame struct {
	Type   string `json:"type"`
	Cursor Cursor `json:"cursor"`
	Event  Event  `json:"event"`
}

// TimelinePage is a bounded page of timeline events, newest last.
type TimelinePage struct {
	Events     []Event `json:"events"`
	OlderToken string  `json:"older_token,omitempty"`
}

// Snapshot is the current state plus a bounded page of the timeline.
type Snapshot struct {
	Type                string       `json:"type"`
	Cursor              Cursor       `json:"cursor"`
	ConversationVersion int          `json:"conversation_version"`
	State               []Event      `json:"state"`
	Timeline            TimelinePage `json:"timeline"`
}

// Command is a request to change a conversation (proposal section 8).
type Command struct {
	CommandID      string          `json:"command_id"`
	Type           string          `json:"type"`
	ConversationID string          `json:"conversation_id,omitempty"`
	Target         json.RawMessage `json:"target,omitempty"`
	Content        json.RawMessage `json:"content,omitempty"`
}

// FrameRef names the position that will carry a committed event.
type FrameRef struct {
	ProjectionID string `json:"projection_id"`
	Sequence     uint64 `json:"sequence"`
}

// Receipt is the durable answer to a command.
type Receipt struct {
	ReceiptID      string     `json:"receipt_id"`
	CommandID      string     `json:"command_id"`
	ConversationID string     `json:"conversation_id,omitempty"`
	Disposition    string     `json:"disposition"`
	Events         []string   `json:"events,omitempty"`
	Frames         []FrameRef `json:"frames,omitempty"`
	Error          *Error     `json:"error,omitempty"`
}

// Part is one piece of message content (A2A part model): exactly one of
// Text, Data, URL or Raw is set.
type Part struct {
	Text      *string         `json:"text,omitempty"`
	Data      json.RawMessage `json:"data,omitempty"`
	URL       string          `json:"url,omitempty"`
	Raw       []byte          `json:"raw,omitempty"`
	MediaType string          `json:"mediaType,omitempty"`
}

// TextPart returns a plain text part.
func TextPart(s string) Part { return Part{Text: &s} }

// Validate checks that exactly one content field is set.
func (p Part) Validate() error {
	n := 0
	if p.Text != nil {
		n++
	}
	if len(p.Data) > 0 {
		n++
	}
	if p.URL != "" {
		n++
	}
	if len(p.Raw) > 0 {
		n++
	}
	if n != 1 {
		return fmt.Errorf("a part must have exactly one of text, data, url or raw (has %d)", n)
	}
	return nil
}

// MessageContent is the content of a robotelos.message event.
type MessageContent struct {
	Parts    []Part    `json:"parts"`
	Mentions []string  `json:"mentions,omitempty"`
	Agent    *AgentRef `json:"agent,omitempty"`
	// Modality is how the message came in: "voice" when it was spoken. The server sets it from the
	// kind the sending connection declared at initialize (ModalityVoice); a message cannot carry it
	// in a command, and it is empty for text. An agent's binder records an answer taken from a spoken
	// message with source "voice".
	Modality string `json:"modality,omitempty"`
	// AsksApproval is true on an agent message that asks the person for an approval (ADR 0038 M14). It is a flag only and names no
	// approval or wait. The writer of the agent message sets it; a person cannot, because SubmitMessageContent has no such field.
	AsksApproval bool `json:"asks_approval,omitempty"`
	// AsksConfirmation lists one key per guessed value that an agent message asks the person to confirm (issue #522, part 3a): the key
	// is a digest of the question, the field and the guess (engine.ConfirmationKey), never the value. The writer of the agent message sets
	// it, only when the message asks for the value; a person cannot, because SubmitMessageContent has no such field.
	AsksConfirmation []string `json:"asks_confirmation,omitempty"`
}

// ModalityVoice is MessageContent.Modality of a spoken message, and the client kind that sends them.
const ModalityVoice = "voice"

// AgentRef identifies the agent and version that authored a message.
type AgentRef struct {
	AgentID string `json:"agent_id"`
	Version string `json:"version,omitempty"`
}

// ConversationContent is the content of a robotelos.conversation event.
type ConversationContent struct {
	Kind                string `json:"kind"`
	ConversationVersion int    `json:"conversation_version"`
	Title               string `json:"title,omitempty"`
	HomeAccount         string `json:"home_account"`
	// Channel is the transport the conversation was started over (ws, sse or grpc) and CallerClass how the caller
	// arrived (direct, or gateway when an end-user identity came with the gateway's credential). The server sets
	// both; a client cannot. A rollout's match can read them.
	Channel     string `json:"channel,omitempty"`
	CallerClass string `json:"caller_class,omitempty"`
	// Labels are the claims of the verified identity that created the conversation, as the server
	// recorded them (auth.JWTConfig.LabelClaims). A client cannot set them. A rollout's match is
	// evaluated over them when the conversation is first routed. A successor segment keeps them.
	Labels map[string]string `json:"labels,omitempty"`
	// Predecessor and Successor link the segments of a long conversation: a
	// segment has a bounded lifetime, and when it ends the server appends this
	// event again with Successor set. Members are carried over.
	Predecessor string `json:"predecessor,omitempty"`
	Successor   string `json:"successor,omitempty"`
}

// ParticipantContent is the content of a robotelos.participant event.
type ParticipantContent struct {
	Kind         string    `json:"kind"` // member, agent, party, system
	Role         string    `json:"role"` // owner, member, guest, observer; participant for an agent
	Membership   string    `json:"membership"`
	Display      string    `json:"display,omitempty"`
	Owner        string    `json:"owner,omitempty"`
	Agent        *AgentRef `json:"agent,omitempty"`
	Verification string    `json:"verification"`
	// OwnerVia is, for an agent, the path by which its owner added it (Event.Via). It stays when the content is
	// appended again, and like Event.Via it is never sent to a client. Empty for an agent added before it was recorded.
	OwnerVia string `json:"owner_via,omitempty" jsonschema:"stored by the server only, never sent to a client"`
}

// HeardMethodEstimate is the only method of a heard marker today: the listener's own playout counter.
// "aligned" (word timing) is reserved and refused.
const HeardMethodEstimate = "estimate"

// The values of HeardContent.SpokeBeforeEnd, a closed enum (ADR 0038 M14). A server refuses any other value.
const (
	SpokeYes     = "yes"     // a loud frame, a transcript or a busy recognizer fell between the playout start and its end plus a margin
	SpokeNo      = "no"      // that whole window was silent
	SpokeUnknown = "unknown" // the recognizer reports no busy state, or its stream failed
)

// FeatureHeardSpokeBeforeEnd is the server feature that says mark_heard takes spoke_before_end.
const FeatureHeardSpokeBeforeEnd = "heard_spoke_before_end"

// HeardContent is the content of a robotelos.heard event and of the robotelos.mark_heard command. The
// message the marker is about is the target of the command and the related event of the stored marker.
type HeardContent struct {
	Interrupted bool   `json:"interrupted"`
	PlayedMs    int    `json:"played_ms"`
	TotalMs     int    `json:"total_ms"`
	HeardText   string `json:"heard_text"`
	Method      string `json:"method"`
	// SpokeBeforeEnd says whether the listener spoke before the playout of the message ended: SpokeYes, SpokeNo or SpokeUnknown, or
	// empty for a marker of the old shape (ADR 0038 M14). A client sends it only to a server that advertised
	// FeatureHeardSpokeBeforeEnd.
	SpokeBeforeEnd string `json:"spoke_before_end,omitempty"`
}

// MarkHeardTarget is the target of robotelos.mark_heard: the agent message that was listened to.
type MarkHeardTarget struct {
	EventID string `json:"event_id"`
}

// MarkReadTarget is the target of robotelos.mark_read: the latest event the sender has read.
type MarkReadTarget struct {
	EventID string `json:"event_id"`
}

// ReadContent is the content of a robotelos.read event: the latest event its member has read, and that event's sequence in the
// conversation, which the server sets. Everything up to it, in the order of the timeline, is read.
type ReadContent struct {
	EventID string `json:"event_id"`
	Seq     uint64 `json:"seq"`
}

// OutcomeContent is the content of a robotelos.outcome event.
type OutcomeContent struct {
	Status string `json:"status"` // succeeded, failed, unknown
	Parts  []Part `json:"parts,omitempty"`
}

// CreateConversationContent is the content of robotelos.create_conversation.
type CreateConversationContent struct {
	Kind         string           `json:"kind"`
	Title        string           `json:"title,omitempty"`
	Participants []ParticipantRef `json:"participants"`
}

// ParticipantRef names an initial participant: for now an agent by id.
type ParticipantRef struct {
	AgentID string `json:"agent_id,omitempty"`
}

// UpdateParticipantTarget names the participant a robotelos.update_participant
// command is about. Empty (or no target) means the sender.
type UpdateParticipantTarget struct {
	ParticipantID string `json:"participant_id,omitempty"`
}

// UpdateParticipantContent is the content of robotelos.update_participant.
//
//   - invite:  an owner invites a member (target) with an optional role.
//   - join:    the invited member accepts (target is the sender); an owner may also
//     add an agent with AgentID (no target), or change the role of a joined
//     participant by sending join with Role.
//   - leave:   anyone may leave; an owner may remove another participant.
type UpdateParticipantContent struct {
	Membership string `json:"membership"` // invite, join, leave
	Role       string `json:"role,omitempty"`
	Display    string `json:"display,omitempty"` // a label for an invitee, until they join
	AgentID    string `json:"agent_id,omitempty"`
}

// SubmitMessageContent is the content of robotelos.submit_message.
type SubmitMessageContent struct {
	Parts     []Part     `json:"parts"`
	Mentions  []string   `json:"mentions,omitempty"`
	Relations []Relation `json:"relations,omitempty"`
}

// InitializeRequest opens a connection (proposal section 9.1).
type InitializeRequest struct {
	ProtocolVersions     []string        `json:"protocol_versions"`
	ConversationVersions []int           `json:"conversation_versions,omitempty"`
	Client               ClientInfo      `json:"client"`
	Capabilities         json.RawMessage `json:"capabilities,omitempty"`
}

// ClientInfo describes the connecting client.
type ClientInfo struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
	Kind    string `json:"kind,omitempty"`
}

// InitializeResult is the server's answer to initialize.
type InitializeResult struct {
	ProtocolVersion      string             `json:"protocol_version"`
	ConversationVersions []int              `json:"conversation_versions"`
	Server               ServerInfo         `json:"server"`
	Principal            string             `json:"principal"`
	Capabilities         ServerCapabilities `json:"capabilities"`
	Agreed               map[string]any     `json:"agreed"`
	Downgrades           []string           `json:"downgrades"`
	// SessionExpiresAt is when the connection ends unless the client sends
	// refresh_auth with a new token before then (RFC 3339). Empty means the
	// connection does not expire.
	SessionExpiresAt string `json:"session_expires_at,omitempty"`
}

// RefreshAuthRequest carries a new bearer token for an open connection. The token
// must identify the same principal as the one the connection started with.
type RefreshAuthRequest struct {
	Token string `json:"token"`
}

// RefreshAuthResult is the new end of the connection (RFC 3339), empty when the new
// token does not expire.
type RefreshAuthResult struct {
	SessionExpiresAt string `json:"session_expires_at,omitempty"`
}

// ServerInfo describes the server.
type ServerInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// ServerCapabilities lists what the server offers.
type ServerCapabilities struct {
	Limits   Limits   `json:"limits"`
	Features []string `json:"features"`
}

// Limits are the protocol limits in force (proposal section 5).
type Limits struct {
	MaxMessageBytes int `json:"max_message_bytes"`
	MaxEventBytes   int `json:"max_event_bytes"`
	MaxParts        int `json:"max_parts"`
	MaxMentions     int `json:"max_mentions"`
	MaxRelations    int `json:"max_relations"`
	PageSize        int `json:"page_size"`
}

// DefaultLimits are the v1 limits.
func DefaultLimits() Limits {
	return Limits{
		MaxMessageBytes: 1 << 20,
		MaxEventBytes:   64 << 10,
		MaxParts:        32,
		MaxMentions:     32,
		MaxRelations:    8,
		PageSize:        50,
	}
}

// SubscribeRequest subscribes to a conversation, optionally resuming.
type SubscribeRequest struct {
	ConversationID string  `json:"conversation_id"`
	Cursor         *Cursor `json:"cursor,omitempty"`
}

// SubscribeResult carries either a snapshot or an acknowledged resume.
type SubscribeResult struct {
	Snapshot *Snapshot `json:"snapshot,omitempty"`
	Resumed  bool      `json:"resumed,omitempty"`
	Cursor   *Cursor   `json:"cursor,omitempty"`
	// UpToDate is true when the snapshot or the resume point is the current
	// end of the journal; frames that follow will say so as well.
	UpToDate bool `json:"up_to_date,omitempty"`
	// ResnapshotReason is set when a resume was refused and a snapshot is returned instead.
	ResnapshotReason string `json:"resnapshot_reason,omitempty"`
}

// ReadAfterRequest reads frames after a cursor.
type ReadAfterRequest struct {
	ConversationID string `json:"conversation_id"`
	Cursor         Cursor `json:"cursor"`
	Limit          int    `json:"limit,omitempty"`
}

// ReadAfterResult carries frames or a resnapshot demand.
type ReadAfterResult struct {
	Frames []Frame `json:"frames,omitempty"`
	Cursor Cursor  `json:"cursor"`
	More   bool    `json:"more,omitempty"`
	// UpToDate is true when no events follow the returned cursor.
	UpToDate         bool   `json:"up_to_date,omitempty"`
	ResnapshotReason string `json:"resnapshot_reason,omitempty"`
}

// GetReceiptRequest recovers the receipt of a command.
type GetReceiptRequest struct {
	Command Command `json:"command"`
}

// UnsubscribeRequest releases a subscription. It never cancels work.
type UnsubscribeRequest struct {
	ConversationID string `json:"conversation_id"`
}

// FramesPush is the body of a "frames" push: one or more frames of one
// conversation in cursor order. It is a transport batch only; every frame keeps
// its own cursor. UpToDate is true when the last frame (or, for an empty batch,
// the cursor position the client already has) is the current end of the
// journal. A client persists a checkpoint from the last frame it has applied.
type FramesPush struct {
	ConversationID string  `json:"conversation_id"`
	Frames         []Frame `json:"frames"`
	UpToDate       bool    `json:"up_to_date,omitempty"`
}

// ResnapshotRequired is the body of a resnapshot_required push.
type ResnapshotRequired struct {
	ConversationID string `json:"conversation_id"`
	Reason         string `json:"reason"`
}
