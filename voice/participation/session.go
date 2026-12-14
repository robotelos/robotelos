// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package participation reserves one assistant for an established human call.
// The call owner supplies trusted identities and consent events. SIP dialogs,
// provider resources, and durable agent work have their own owners.
//
// Trust boundary: the Subject passed to Reserve, Consent and ReplaceOther, the
// consent events and the announcement confirmation are trusted inputs from the
// call controller. This package does not authenticate them. Before any API
// exposes these operations, the controller must derive each of them from a
// verified grant, never from caller-supplied fields or SIP headers.
//
// Provider resources are named by the server: Reserve generates a random
// resource ID for each new activation, and every provider call uses it. The
// caller-chosen activation ID only identifies the intent and its receipt, so a
// caller cannot point creation or cleanup at a provider resource it does not own.
package participation

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"sync"
	"time"
)

var (
	ErrDenied   = errors.New("participation: admission denied")
	ErrConflict = errors.New("participation: activation ID already bound")
	ErrBusy     = errors.New("participation: assistant resource still reserved")
	ErrStale    = errors.New("participation: activation is no longer current")
)

// Subject is the identity resolved by the authenticated caller of the controller.
type Subject struct {
	Tenant    string
	Principal string
}

// Scope is the provisioned binding for one established call. Human participant
// identities come from the trusted call owner, independently of SIP headers.
type Scope struct {
	Call  string
	Owner Subject
	Other Subject
	Agent string
	// Audience identifies the shared audience of the call: everyone who hears
	// the assistant. Reserve enforces it only by scope equality, so a request
	// for another audience is denied. Enforcing it in the conversation and in
	// caption sinks belongs to the controller slice, not to this package.
	Audience string
}

// Request is the immutable intent. ConsentRevision is the version that the
// caller saw when requesting activation.
type Request struct {
	ID              string
	Scope           Scope
	ConsentRevision uint64
}

type State string

const (
	Reserved State = "reserved"
	Active   State = "active"
	Closing  State = "closing"
	Ended    State = "ended"
)

// Session serializes in-process admission for one call. It starts with consent
// denied. Terminal receipts remain available for the lifetime of the call.
type Session struct {
	ctx         context.Context
	scope       Scope
	lease       time.Duration
	maxReceipts int
	// log records provider resource IDs whose state needs follow-up. The
	// controller slice will inject its logger; until then New uses slog.Default.
	log *slog.Logger

	mu                             sync.Mutex
	ownerConsented, otherConsented bool
	revision                       uint64
	current                        *Activation
	receipts                       map[string]*Activation
}

// New binds a synthetic or provisioned scope at call establishment. maxReceipts
// bounds process memory with an explicit refusal when the budget is exhausted.
func New(ctx context.Context, scope Scope, lease time.Duration, maxReceipts int) (*Session, error) {
	if ctx == nil || scope.Call == "" || scope.Agent == "" || scope.Audience == "" ||
		!validSubject(scope.Owner) || !validSubject(scope.Other) ||
		scope.Owner == scope.Other || lease <= 0 || maxReceipts <= 0 {
		return nil, ErrDenied
	}
	return &Session{ctx: ctx, scope: scope, lease: lease, maxReceipts: maxReceipts, log: slog.Default(), receipts: make(map[string]*Activation)}, nil
}

func validSubject(subject Subject) bool {
	return subject.Tenant != "" && subject.Principal != ""
}

// Consent applies a trusted participant event. Any change cancels the bound
// participation and fences pending callbacks. Cleanup still owns its reservation.
func (s *Session) Consent(subject Subject, allowed bool) (uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var current *bool
	switch subject {
	case s.scope.Owner:
		current = &s.ownerConsented
	case s.scope.Other:
		current = &s.otherConsented
	default:
		return s.revision, ErrDenied
	}
	if *current != allowed {
		*current = allowed
		s.revision++
		if s.current != nil {
			s.current.cancel()
		}
	}
	return s.revision, nil
}

// ReplaceOther applies a trusted membership change for the same logical call.
// The expected revision fences a delayed event, including an A-B-A change.
// The replacement starts without consent and the existing lease ends.
func (s *Session) ReplaceOther(previous, next Subject, expectedRevision uint64) (uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx.Err() != nil || previous != s.scope.Other || expectedRevision != s.revision {
		return s.revision, ErrStale
	}
	if !validSubject(next) || next == s.scope.Owner || next == previous {
		return s.revision, ErrDenied
	}
	s.scope.Other = next
	s.otherConsented = false
	s.revision++
	if s.current != nil {
		s.current.cancel()
	}
	return s.revision, nil
}

// Reserve checks the provisioned binding and both participants' consent. Only
// a newly reserved activation may allocate the provider resource. Exact retry
// returns the original receipt even after revocation or confirmed cleanup.
func (s *Session) Reserve(subject Subject, req Request) (activation *Activation, fresh bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if subject != s.scope.Owner || req.Scope.Owner != subject || req.Scope.Call != s.scope.Call || req.ID == "" || len(req.ID) > 128 {
		return nil, false, ErrDenied
	}
	if previous := s.receipts[req.ID]; previous != nil {
		if previous.request != req {
			return nil, false, ErrConflict
		}
		return previous, false, nil
	}
	if req.Scope != s.scope || s.ctx.Err() != nil || !s.ownerConsented || !s.otherConsented || req.ConsentRevision != s.revision {
		return nil, false, ErrDenied
	}
	if s.current != nil || len(s.receipts) >= s.maxReceipts {
		return nil, false, ErrBusy
	}
	ctx, cancel := context.WithTimeout(s.ctx, s.lease)
	a := &Activation{session: s, request: req, resourceID: newResourceID(), ctx: ctx, cancel: cancel, state: Reserved}
	s.current, s.receipts[req.ID] = a, a
	return a, true, nil
}

// newResourceID returns a provider resource name that no caller can choose.
func newResourceID() string {
	var b [16]byte
	_, _ = rand.Read(b[:]) // crypto/rand.Read never returns an error since Go 1.24.
	return "rbt-" + hex.EncodeToString(b[:])
}

// Activation is a stable receipt and media lifetime scoped to one request.
type Activation struct {
	session    *Session
	request    Request
	resourceID string
	ctx        context.Context
	cancel     context.CancelFunc
	// The remaining fields are guarded by session.mu.
	announced           bool
	allocating          bool
	allocated           bool
	allocationUncertain bool
	notCreated          bool // the provider proved the create left no resource
	attaching           bool
	removing            bool
	state               State
}

// ResourceID names the provider resource of this activation. The server
// generates it at Reserve, and an exact retry returns the same ID. Use it for
// every provider call: create, attach, remove and existence checks.
func (a *Activation) ResourceID() string { return a.resourceID }

func (a *Activation) State() State {
	s := a.session
	s.mu.Lock()
	defer s.mu.Unlock()
	if a.state != Ended && a.ctx.Err() != nil {
		return Closing
	}
	return a.state
}

// ConfirmAnnouncement records the controller's trusted delivery acknowledgment.
func (a *Activation) ConfirmAnnouncement() error {
	s := a.session
	s.mu.Lock()
	defer s.mu.Unlock()
	if !a.canOpen() {
		return ErrStale
	}
	a.announced = true
	return nil
}

// canOpen requires the session lock.
func (a *Activation) canOpen() bool {
	s := a.session
	return s.current == a && a.state == Reserved && a.ctx.Err() == nil && a.request.ConsentRevision == s.revision
}

// OpenMedia is called by the trusted controller after announcement and provider
// readiness. Its context expires on lease loss, consent change or human hang-up.
// The underlying transport and provider still own teardown acknowledgment.
func (a *Activation) OpenMedia() (context.Context, error) {
	s := a.session
	s.mu.Lock()
	defer s.mu.Unlock()
	if a.allocating || a.attaching {
		return nil, ErrBusy
	}
	return a.openMediaLocked()
}

func (a *Activation) openMediaLocked() (context.Context, error) {
	if !a.canOpen() {
		return nil, ErrStale
	}
	if !a.announced {
		return nil, ErrDenied
	}
	a.state = Active
	return a.ctx, nil
}

// Lifetime bounds provider preparation and cleanup handoff. Media may open only
// after OpenMedia returns successfully.
func (a *Activation) Lifetime() context.Context { return a.ctx }

// Stop closes the media lifetime. The reservation remains until confirmRemoved.
func (a *Activation) Stop() {
	a.session.mu.Lock()
	defer a.session.mu.Unlock()
	a.cancel()
}

// confirmRemoved releases the reservation only after the provider confirms that
// the assistant resource is absent. Repeated and stale confirmations are safe.
func (a *Activation) confirmRemoved() {
	s := a.session
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current != a {
		return
	}
	a.cancel()
	a.state = Ended
	s.current = nil
}
