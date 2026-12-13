// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package store defines the seam between the RoboCoP server core and wherever its
// conversations are kept: the journal, the membership projection, command
// receipts and pending agent approvals. memstore implements it in memory; a
// Postgres implementation follows. storetest holds the conformance suite that
// every implementation must pass.
//
// The model is one transaction per conversation. A command reads the
// conversation, appends events, saves its receipt and, if needed, a pending
// approval, and all of it commits together or not at all. Two transactions on
// the same conversation never overlap, so sequence numbers stay contiguous and
// a retried command finds the receipt of the first try.
package store

import (
	"context"
	"errors"
	"time"

	"github.com/robotelos/robotelos/protocol"
)

// ErrNotFound means the conversation does not exist.
var ErrNotFound = errors.New("store: conversation not found")

// ErrLeaseLost means the turn is no longer owned by this worker: its lease
// expired and another worker took it, or it is already done. The transaction
// that tried to complete it must not commit.
var ErrLeaseLost = errors.New("store: the turn is not owned by this worker any more")

// ErrReleaseBudgetSpent means the turn has been given back as often as its budget allows.
// The claim stays with the worker and expires like any other, which counts an attempt.
var ErrReleaseBudgetSpent = errors.New("store: the turn has used its release budget")

// ErrNoAccount means an operation that needs a tenant had none. Operations on
// an existing conversation use its home account; creating one needs the
// account in the context (see WithAccount).
var ErrNoAccount = errors.New("store: no account for this operation")

type accountKey struct{}

// WithAccount returns a context that names the account for an operation that
// has no conversation yet (create_conversation). A store that separates tenants
// uses it; one that does not ignores it.
func WithAccount(ctx context.Context, account string) context.Context {
	return context.WithValue(ctx, accountKey{}, account)
}

// AccountFrom returns the account set by WithAccount.
func AccountFrom(ctx context.Context) string {
	a, _ := ctx.Value(accountKey{}).(string)
	return a
}

// TurnKind says what an agent turn is.
type TurnKind string

// Turn kinds.
const (
	TurnReply  TurnKind = "reply"  // the agent answers a message
	TurnResume TurnKind = "resume" // the agent continues after an approval was answered
)

// ResumeData is what a resume turn needs beyond the conversation.
type ResumeData struct {
	Request       protocol.ApprovalRequest
	Approved      bool
	AnswerEventID string
}

// Turn is one unit of agent work, queued in the same transaction that caused it
// and claimed by a worker with a lease.
type Turn struct {
	ID             string
	ConversationID string
	Kind           TurnKind
	ParticipantID  string // the agent participant
	AgentID        string
	TriggerEventID string // the message or the answer that caused the turn
	// Subject is the principal that sent the message or answer that caused the turn. Empty when no principal did.
	Subject     string
	HistoryUpTo uint64 // messages up to this sequence are the agent's history
	Resume      *ResumeData
	// Traceparent is the W3C trace context of the command that caused the turn, so
	// the worker can link its trace to it. Empty if there was none.
	Traceparent string
	// RunID is the validated load run id of the request that queued the turn, so the turn span can
	// carry it. Empty if the request carried none. It is never a metric attribute or a log field.
	RunID string

	// Set by ClaimTurn.
	Owner    string
	Attempts int       // how many times it has been claimed, this claim included
	QueuedAt time.Time // when the turn was queued
}

// TurnStats describes the turn queue, for the queue gauges.
type TurnStats struct {
	Queued, Running int
	OldestQueued    time.Duration // age of the oldest turn waiting to be claimed
}

// StatsReader is implemented by stores that can report on the turn queue. The
// server uses it for metrics when the store has it.
type StatsReader interface {
	TurnStats(ctx context.Context) (TurnStats, error)
}

// Member is the projection of one participant state event, kept by the store so
// that authorization does not have to replay the journal.
type Member struct {
	Kind       string // member, agent, party, system
	Role       string // owner, participant, observer
	Membership string // invite, join, leave
	AgentID    string
	Owner      string
}

// StoredEvent is an event with its place in the journal and where it came from.
type StoredEvent struct {
	Seq       uint64 // 1-based position in the conversation's journal, contiguous
	Event     protocol.Event
	Origin    string // principal that issued the command; empty for server-originated events
	CommandID string
}

// ReceiptKey identifies a command: command_id is unique per (sender, conversation).
// Conversation is empty for create_conversation.
type ReceiptKey struct {
	Sender         string
	ConversationID string
	CommandID      string
}

// ReceiptRecord is a saved receipt with the digest of the payload that produced it.
type ReceiptRecord struct {
	Digest  string
	Receipt protocol.Receipt
}

// PendingApproval is an agent turn that waits for a human decision. It holds
// only what is needed to resume the turn, so that it can be persisted.
type PendingApproval struct {
	ObligationID  string
	ParticipantID string // the agent participant that asked
	AgentID       string
	Request       protocol.ApprovalRequest
	HistoryUpTo   uint64 // messages up to this sequence are the agent's history
	SurfaceID     string
}

// Reader is read access to one conversation.
type Reader interface {
	// SegmentEnded reports whether the conversation has reached the end of its
	// segment (ADR 0004): it takes no new messages and continues in a successor.
	SegmentEnded() bool
	// Head is the sequence of the last event, 0 for an empty conversation.
	Head() uint64
	Member(participantID string) (Member, bool)
	Members() map[string]Member
	// HasEvent reports whether an event of this conversation has this id.
	HasEvent(eventID string) bool
	// Event returns the event of this conversation with this id. An event of another
	// conversation is not found. A failed read is an error of the transaction, never a
	// silent "not found".
	Event(eventID string) (StoredEvent, bool)
	// HeardMarkers returns the robotelos.heard events related to a message by
	// robotelos.annotation: the latest of every sender (the one with the highest sequence),
	// in sequence order. The memory store scans every event of the conversation and PostgreSQL has
	// no event_type index for timeline events, so the cost grows with the length of the conversation.
	HeardMarkers(messageEventID string) []StoredEvent
	// HeardMarkersOf returns every robotelos.heard event related to a message by
	// robotelos.annotation, of every sender, in sequence order: HeardMarkers without the
	// reduction to the latest per sender. The bind rule (ADR 0038 M8) needs it, because a later
	// marker with played_ms 0 must not hide an earlier one of the same sender. It costs the same.
	HeardMarkersOf(messageEventID string) []StoredEvent
	// Range returns up to limit events with a sequence greater than after, in order.
	Range(after uint64, limit int) []StoredEvent
	// State returns the newest event of every (type, state_key) slot, in sequence order.
	State() []StoredEvent
	// Latest returns the newest event of one state slot.
	Latest(eventType, stateKey string) (StoredEvent, bool)
	// TimelineTail returns the last n timeline (non-state) events in order, and
	// the sequence of the first one if older timeline events exist (0 if not).
	TimelineTail(n int) (events []StoredEvent, olderBefore uint64)
	// Messages returns the robotelos.message events with a sequence up to upTo, in order.
	Messages(upTo uint64) []protocol.Event
}

// ReceiptReader is the read-only capability to recover a command receipt from
// the same snapshot used for membership and journal reads. Implementations
// expose it through Reader when a consistent authorization decision is needed.
type ReceiptReader interface {
	Receipt(key ReceiptKey) (ReceiptRecord, bool)
}

// Tx is a read-write transaction on one conversation. Reads see the
// transaction's own writes. If the function that received the Tx returns an
// error, everything it did is discarded.
type Tx interface {
	Reader
	// Append adds events to the journal with the next contiguous sequence
	// numbers and updates the membership and state projections. origin and
	// commandID are kept so that the sender of a command can be shown its echo.
	Append(origin, commandID string, events []protocol.Event) ([]StoredEvent, error)
	// Receipt looks up a saved receipt.
	Receipt(key ReceiptKey) (ReceiptRecord, bool)
	// PutReceipt saves a receipt. It becomes visible together with the events.
	PutReceipt(key ReceiptKey, rec ReceiptRecord)
	// PutPending remembers a pending approval; TakePending removes and returns it.
	PutPending(p PendingApproval)
	TakePending(obligationID string) (PendingApproval, bool)
	// EnqueueTurn queues agent work. It becomes claimable when the transaction
	// commits and not before. A second turn with the same conversation, trigger and
	// kind is ignored, so a retried command cannot queue the work twice.
	EnqueueTurn(t Turn)
	// CompleteTurn marks a claimed turn done. It returns ErrLeaseLost if the
	// worker no longer owns it. Call it in the transaction that commits the
	// turn's result, so the result and the completion are one step.
	CompleteTurn(turnID, owner string) error
}

// Store keeps conversations.
type Store interface {
	// Update runs fn in an exclusive transaction on one conversation. It returns
	// ErrNotFound if the conversation does not exist, and fn's error (after
	// discarding fn's writes) if fn fails.
	Update(ctx context.Context, conversationID string, fn func(Tx) error) error
	// Create makes a new conversation and runs fn in a transaction on it. If a
	// receipt for key already exists, nothing is created, fn is not run and the
	// existing record is returned: that is how a retried create_conversation finds
	// its first answer, even when two retries race.
	Create(ctx context.Context, key ReceiptKey, conversationID string, fn func(Tx) error) (existing *ReceiptRecord, err error)
	// View runs fn with read access to a conversation, without blocking other
	// readers. It returns ErrNotFound if the conversation does not exist.
	View(ctx context.Context, conversationID string, fn func(Reader) error) error
	// Wait blocks until the conversation has an event with a sequence greater
	// than after, or ctx ends. It returns ErrNotFound for an unknown conversation.
	Wait(ctx context.Context, conversationID string, after uint64) error
	// Receipt looks up a receipt without a transaction.
	Receipt(ctx context.Context, key ReceiptKey) (ReceiptRecord, bool, error)

	// ClaimTurn gives the oldest claimable turn to owner for lease, or nil if
	// there is none. A turn is claimable when it is queued, or when its lease
	// has expired (its worker is presumed dead); each claim counts an attempt.
	// Concurrent claimers never get the same turn. It works across accounts.
	ClaimTurn(ctx context.Context, owner string, lease time.Duration) (*Turn, error)
	// ExtendLease prolongs a claim. It returns ErrLeaseLost if the turn is no
	// longer owned by owner. The conversation is part of the turn's key, so the
	// statement stays on one shard (ADR 0003).
	ExtendLease(ctx context.Context, conversationID, turnID, owner string, lease time.Duration) error
	// ReleaseTurn gives a claimed turn back to the queue at once. The claim does not
	// count as an attempt. Use it when the worker could not start the agent because
	// of an infrastructure error. Each turn has a budget of maxReleases releases; past it
	// ReleaseTurn returns ErrReleaseBudgetSpent and the claim stays in place.
	ReleaseTurn(ctx context.Context, conversationID, turnID, owner string, maxReleases int) error
	// TurnWake returns a channel that is closed when turns may have been queued
	// after the call. Take it before ClaimTurn so no wake-up is missed.
	TurnWake() <-chan struct{}
}

// Interest is implemented by a store that tells other processes about commits by notification and
// lets a process say which conversations it waits for, so that a commit of any other conversation
// does not wake it. Watch returns when the interest is in force; release gives it back. A store
// without it wakes its waiters in the process, or polls, and needs no call.
type Interest interface {
	Watch(ctx context.Context, conversationID string) (release func(), err error)
}
