// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package grant is the credential that lets a voice agent act in one conversation. Robotelos issues
// it when it dispatches an agent into a LiveKit room and puts it into the dispatch metadata; the
// worker verifies it before it accepts the job. It is signed, short lived, for one audience and
// can be used once, so whoever can create a dispatch at LiveKit cannot choose the tenant or the
// conversation: without a grant that Robotelos signed, the worker rejects the job.
//
// What a grant carries is what the agent may serve: the account, the conversation and the
// participant it acts for. LiveKit shows the dispatch metadata to the worker (and to holders of
// the API key), never to the other participants of the room; the attributes the worker accepts
// with carry no account.
package grant

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Audience is who a grant is for.
const Audience = "robotelos-voice-agent"

// Errors of Verify.
var (
	ErrInvalid  = errors.New("grant: not a valid grant")
	ErrExpired  = errors.New("grant: expired")
	ErrReplayed = errors.New("grant: already used")
)

const minSecret = 32

// Claims are what a grant carries.
type Claims struct {
	Account      string
	Conversation string
	Participant  string // the person the agent acts for (an opaque participant id)
	Language     string
}

// Issuer signs grants. The secret is shared with the verifying worker.
type Issuer struct {
	Secret []byte
	TTL    time.Duration // default two minutes
	Now    func() time.Time
}

func (i Issuer) now() time.Time {
	if i.Now != nil {
		return i.Now()
	}
	return time.Now()
}

type wire struct {
	jwt.RegisteredClaims
	Account      string `json:"acct"`
	Conversation string `json:"conv"`
	Language     string `json:"lang,omitempty"`
}

// Issue signs a grant.
func (i Issuer) Issue(c Claims) (string, error) {
	if len(i.Secret) < minSecret {
		return "", fmt.Errorf("grant: the secret must be at least %d bytes", minSecret)
	}
	if c.Account == "" || c.Conversation == "" || c.Participant == "" {
		return "", errors.New("grant: account, conversation and participant are required")
	}
	ttl := i.TTL
	if ttl <= 0 {
		ttl = 2 * time.Minute
	}
	var b [12]byte
	_, _ = rand.Read(b[:])
	now := i.now()
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, wire{
		Issuer: "robotelos", Subject: c.Participant, Audience: jwt.ClaimStrings{Audience},
		IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(ttl)), ID: hex.EncodeToString(b[:]),
		Account: c.Account, Conversation: c.Conversation, Language: c.Language,
	})
	s, err := tok.SignedString(i.Secret)
	if err != nil {
		return "", fmt.Errorf("grant: sign: %w", err)
	}
	return s, nil
}

// ReplayStore remembers which grants were used. Use reports whether this is the first use of the
// id; the record may be dropped once until has passed.
type ReplayStore interface {
	Use(id string, until, now time.Time) bool
}

// MemoryReplayStore is a ReplayStore for one process. Several workers need a shared store.
type MemoryReplayStore struct {
	mu   sync.Mutex
	used map[string]time.Time
}

// NewMemoryReplayStore returns an empty store.
func NewMemoryReplayStore() *MemoryReplayStore {
	return &MemoryReplayStore{used: map[string]time.Time{}}
}

// Use implements ReplayStore and drops the records of grants that have expired.
func (m *MemoryReplayStore) Use(id string, until, now time.Time) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, u := range m.used {
		if !u.After(now) {
			delete(m.used, k)
		}
	}
	if _, seen := m.used[id]; seen {
		return false
	}
	m.used[id] = until
	return true
}

// Len is the number of records, for tests.
func (m *MemoryReplayStore) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.used)
}

// Verifier checks grants.
type Verifier struct {
	Secret []byte
	Replay ReplayStore
	Now    func() time.Time
}

// Verify checks signature (HS256 only), audience, expiry and single use, and returns the claims.
func (v *Verifier) Verify(token string) (Claims, error) {
	now := time.Now
	if v.Now != nil {
		now = v.Now
	}
	var w wire
	parsed, err := jwt.ParseWithClaims(token, &w, func(*jwt.Token) (any, error) { return v.Secret, nil },
		jwt.WithValidMethods([]string{"HS256"}), jwt.WithAudience(Audience), jwt.WithTimeFunc(now), jwt.WithExpirationRequired())
	switch {
	case errors.Is(err, jwt.ErrTokenExpired):
		return Claims{}, ErrExpired
	case err != nil || !parsed.Valid:
		return Claims{}, ErrInvalid
	case w.ID == "" || w.Subject == "" || w.Account == "" || w.Conversation == "":
		return Claims{}, ErrInvalid
	}
	if v.Replay != nil && !v.Replay.Use(w.ID, w.ExpiresAt.Time, now()) {
		return Claims{}, ErrReplayed
	}
	return Claims{Account: w.Account, Conversation: w.Conversation, Participant: w.Subject, Language: w.Language}, nil
}
