// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package participation reserves one assistant for an established human call.
// The call owner supplies trusted identities and consent events. SIP dialogs,
// provider resources, and durable agent work have their own owners.
//
// Trust boundary: the Principal passed to Reserve, Consent and ReplaceOther, the
// consent events and the announcement confirmation are trusted inputs from the
// call controller. This package does not authenticate them. Before any API
// exposes these operations, the controller must derive each of them from a
// verified grant, never from caller-supplied fields or SIP headers.
//
// Provider resources are named by the server: Reserve generates a random
// resource ID for each new activation, and every provider call uses it. The
// caller-chosen activation ID only identifies the intent and its receipt, so a
// caller cannot point creation or cleanup at a provider resource it does not own.
//
// The session writes each step to a [Record] before it acts, so that another
// process could clean up. One exception was agreed: taking the assistant out
// never waits for the record. An assistant counts as gone only when the settle
// time of the last command has passed and the provider does not show it then.
//
// The permission of an assistant ends by itself, after the time given to [New], when nobody renews it. [Keep] renews it for as
// long as an authority says yes, and takes the assistant out when the permission ends for any reason.
// Only the lab caller of the IMS core (voice/cmd/phone-caller) uses this package so
// far. The Record of this package is in memory and survives nothing; the one on PostgreSQL is in runtime/participation.
package participation

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"sync"
	"time"
	"unicode/utf8"
)

var (
	ErrDenied   = errors.New("participation: admission denied")
	ErrConflict = errors.New("participation: activation ID already bound")
	ErrBusy     = errors.New("participation: assistant resource still reserved")
	ErrStale    = errors.New("participation: activation is no longer current")
)

// Principal is a verified identity of an account, as the authenticated caller of the controller resolved it.
type Principal struct {
	Account string
	ID      string
}

// Scope is the provisioned binding for one established call. Human participant
// identities come from the trusted call owner, independently of SIP headers.
type Scope struct {
	Call  string
	Owner Principal
	Other Principal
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
	ID    string
	Scope Scope
	// Grant names the grant that permits the request: 1 to 255 characters that say nothing here. It is in no error and no log.
	Grant           string
	ConsentRevision uint64
}

type State string

const (
	Reserved State = "reserved"
	Active   State = "active"
	Closing  State = "closing"
	Ended    State = "ended"
)

// requestLimit bounds one request to the record or to the provider.
const requestLimit = 5 * time.Second

// assistantPrefix begins the name of each assistant's resource, of every installation.
const assistantPrefix = "rbt-"

// installationID has no dash, so that the names of one installation never begin like those of another.
var installationID = regexp.MustCompile(`^[a-z0-9]{1,32}$`)

// Session serializes in-process admission for one call. It starts with consent
// denied. Terminal receipts remain available for the lifetime of the call.
type Session struct {
	ctx         context.Context
	scope       Scope
	record      Record
	prefix      string        // of each resource name
	permission  time.Duration // how long one lasts from a request or a renewal on
	maxReceipts int
	// log records provider resource IDs whose state needs follow-up. The
	// controller slice will inject its logger; until then New uses slog.Default.
	log *slog.Logger

	// mu is taken for each audio frame. Nothing waits while it is held, and of the
	// record only AudioAllowed is asked.
	mu                             sync.Mutex
	ownerConsented, otherConsented bool
	revision                       uint64
	current                        *Activation
	receipts                       map[string]*Activation
}

// New binds a synthetic or provisioned scope at call establishment. The record
// is the one of this call. installation is part of the name of each provider
// resource: 1 to 32 characters a-z and 0-9. maxReceipts bounds process memory
// with an explicit refusal when the budget is exhausted. permission is how long an
// assistant may stay without a renewal.
func New(ctx context.Context, scope Scope, record Record, installation string, permission time.Duration, maxReceipts int) (*Session, error) {
	prefix, err := ResourcePrefix(installation)
	if err != nil || ctx == nil || record == nil ||
		scope.Call == "" || scope.Agent == "" || scope.Audience == "" ||
		!validPrincipal(scope.Owner) || !validPrincipal(scope.Other) ||
		scope.Owner == scope.Other || permission <= 0 || maxReceipts <= 0 {
		return nil, ErrDenied
	}
	return &Session{
		ctx: ctx, scope: scope, record: record, prefix: prefix, permission: permission, maxReceipts: maxReceipts,
		log: slog.Default(), receipts: make(map[string]*Activation),
	}, nil
}

func validPrincipal(principal Principal) bool {
	return principal.Account != "" && principal.ID != ""
}

// Consent applies a trusted participant event. Any change cancels the bound
// participation and fences pending callbacks. Cleanup still owns its reservation.
func (s *Session) Consent(principal Principal, allowed bool) (uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var current *bool
	switch principal {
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
// The replacement starts without consent and the existing permission ends.
func (s *Session) ReplaceOther(previous, next Principal, expectedRevision uint64) (uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx.Err() != nil || previous != s.scope.Other || expectedRevision != s.revision {
		return s.revision, ErrStale
	}
	if !validPrincipal(next) || next == s.scope.Owner || next == previous {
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

// Reserve checks the provisioned binding and both participants' consent, and
// stores the request. Only a newly reserved activation may allocate the provider
// resource. Exact retry returns the original receipt even after revocation or
// confirmed cleanup, and also while the first request is still being stored.
//
// When storing fails, the activation ends, and a retry asks the record again. An
// activation that the record knows from before is not fresh and never opens. Until
// it has ended it takes the place in the call, and the caller has to Remove it.
func (s *Session) Reserve(principal Principal, req Request) (activation *Activation, fresh bool, err error) {
	a, fresh, err := s.reserve(principal, req)
	if !fresh {
		return a, false, err
	}
	var stored Stored
	err = limited(a.ctx, func(ctx context.Context) (err error) {
		stored, err = s.record.Reserve(ctx, Entry{
			ID: req.ID, ResourceID: a.resourceID, Scope: req.Scope, Grant: req.Grant,
			ConsentRevision: req.ConsentRevision, Permission: s.permission,
		})
		return err
	})
	s.mu.Lock()
	defer s.mu.Unlock()
	a.busy, a.stored = false, true
	if err != nil {
		a.end()
		delete(s.receipts, req.ID)
		return nil, false, fmt.Errorf("participation: store the request: %w", err)
	}
	if !stored.Fresh {
		a.cancel()
		a.resourceID, a.atProvider = stored.ResourceID, true
		if stored.State == Ended {
			a.end()
		}
		return a, false, nil
	}
	a.lastsUntil(stored.PermissionUntil)
	return a, true, nil
}

// limited runs one request to the record or to the provider.
func limited(ctx context.Context, request func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, requestLimit)
	defer cancel()
	return request(ctx)
}

// reserve takes the place in the call. A fresh activation is busy until the record has answered.
func (s *Session) reserve(principal Principal, req Request) (activation *Activation, fresh bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if principal != s.scope.Owner || req.Scope.Owner != principal || req.Scope.Call != s.scope.Call || req.ID == "" || len(req.ID) > 128 ||
		req.Grant == "" || utf8.RuneCountInString(req.Grant) > 255 || !utf8.ValidString(req.Grant) {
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
	ctx, cancel := context.WithCancel(s.ctx)
	a := &Activation{session: s, request: req, resourceID: newResourceID(s.prefix), ctx: ctx, state: Reserved, busy: true}
	// The record gives the end that counts. Until then the request itself does not last longer than a permission.
	a.until = time.Now().Add(s.permission)
	a.timer = time.AfterFunc(s.permission, a.expire)
	a.cancel = func() { cancel(); a.timer.Stop() }
	s.current, s.receipts[req.ID] = a, a
	return a, true, nil
}

// ResourcePrefix returns what the name of each provider resource of an installation begins with. Only such a resource may
// be removed. The ID of an installation is 1 to 32 characters a-z and 0-9, anything else is an [ErrDenied].
func ResourcePrefix(installation string) (string, error) {
	if !installationID.MatchString(installation) {
		return "", fmt.Errorf("%w: the ID of an installation has 1 to 32 characters a-z and 0-9", ErrDenied)
	}
	return assistantPrefix + installation + "-", nil
}

// newResourceID returns a provider resource name that no caller can choose.
func newResourceID(prefix string) string {
	var b [16]byte
	_, _ = rand.Read(b[:]) // crypto/rand.Read never returns an error since Go 1.24.
	return prefix + hex.EncodeToString(b[:])
}

// Activation is a stable receipt and media lifetime scoped to one request.
type Activation struct {
	session *Session
	request Request
	ctx     context.Context
	cancel  context.CancelFunc // ends the permission for good, and its timer
	timer   *time.Timer        // calls expire at the end
	// The remaining fields are guarded by session.mu.
	resourceID string
	stored     bool // the record has answered, so the name is final
	announced  bool
	busy       bool // one of Reserve, AllocateResource, AttachMedia and Remove is at work
	atProvider bool // a create was sent that did not prove that it left nothing
	state      State
	until      time.Time // the end of the permission, on the steady and on the wall clock
}

// expire is called by the timer, which can be early when a renewal has just moved the end. It is also late after the process was
// suspended, so everything that needs the permission compares the end itself.
func (a *Activation) expire() {
	a.session.mu.Lock()
	defer a.session.mu.Unlock()
	if a.ctx.Err() == nil && a.permitted(time.Now()) {
		a.lastsUntil(a.until)
	}
}

// lastsUntil sets the end of the permission. It requires the session lock.
func (a *Activation) lastsUntil(end time.Time) {
	a.until = end
	a.timer.Reset(time.Until(end))
}

// permitted says whether the permission still runs. The first no is for good. It requires the session lock.
func (a *Activation) permitted(now time.Time) bool {
	if expired(a.until, now) {
		a.cancel()
	}
	return a.ctx.Err() == nil
}

// ResourceID names the provider resource of this activation. The server
// generates it at Reserve, and an exact retry returns the same ID. Use it for
// every provider call: create, attach, remove and existence checks. It is empty
// while the request is still being stored.
func (a *Activation) ResourceID() string {
	a.session.mu.Lock()
	defer a.session.mu.Unlock()
	if !a.stored {
		return ""
	}
	return a.resourceID
}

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
	return s.current == a && a.state == Reserved && a.permitted(time.Now()) && a.request.ConsentRevision == s.revision
}

// mayStep says whether the assistant may come one step closer. It requires the session lock.
func (a *Activation) mayStep() error {
	switch {
	case a.busy:
		return ErrBusy
	case !a.canOpen():
		return ErrStale
	case !a.announced:
		return ErrDenied
	}
	return nil
}

// openMedia opens the gate for the audio. Only AttachMedia calls it, after the
// record has stored the activation. It requires the session lock.
func (a *Activation) openMedia() (context.Context, error) {
	if err := a.mayStep(); err != nil {
		return nil, err
	}
	a.state = Active
	return a.ctx, nil
}

// Lifetime bounds provider preparation and cleanup handoff. It ends with the
// permission, also when no frame comes. Media may open only
// after AttachMedia returns successfully.
func (a *Activation) Lifetime() context.Context { return a.ctx }

// Stop closes the media lifetime. The reservation remains until Remove has succeeded.
func (a *Activation) Stop() {
	a.session.mu.Lock()
	defer a.session.mu.Unlock()
	a.cancel()
}

// end releases the reservation. It requires the session lock.
func (a *Activation) end() {
	a.cancel()
	a.state = Ended
	if a.session.current == a {
		a.session.current = nil
	}
}
