// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package notify

import (
	"context"
	"log/slog"
	"strings"
	"sync"
)

// Simulated is a channel that reaches nobody: it accepts every notification, logs it and remembers its key, so that Lookup gives the
// evidence a provider with idempotency keys would give, within this process. After a restart, or on another engine replica, a key it
// accepted is not found and is sent again: its once-only evidence holds for one process, so run one notifier with it. It stands in for the real channels until the channel harmonisation layer exists
// (robotelos/robotelos#862), so that everything before the provider (planning, gates, read state, retries) runs for real. It is for
// local and dev environments: a person whose notification it accepts was not told anything.
type Simulated struct {
	// Name is the channel it stands in for, as destinations name it (for example "push" or "whatsapp").
	Name string
	// Log receives one line per accepted notification; nil uses slog.Default.
	Log *slog.Logger
	// Fail, when set, is asked before each send: an error it returns is returned by Send and the notification is not accepted. Return
	// ErrNotSent for a send that certainly failed, any other error for one the provider may have taken; this plays retries and UNKNOWN.
	Fail func(Notification) error

	mu   sync.Mutex
	sent map[string]string // key → receipt
}

// Send implements Channel. It accepts the notification once per key: a second send of the same key returns the first receipt, as a
// provider that honours idempotency keys does.
func (s *Simulated) Send(ctx context.Context, n Notification) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", ErrNotSent
	}
	if s.Fail != nil {
		if err := s.Fail(n); err != nil {
			return "", err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if r, ok := s.sent[n.Key]; ok {
		return r, nil
	}
	if s.sent == nil {
		s.sent = map[string]string{}
	}
	receipt := "sim_" + n.Key
	s.sent[n.Key] = receipt
	log := s.Log
	if log == nil {
		log = slog.Default()
	}
	log.InfoContext(ctx, "notify: simulated delivery", "channel", s.Name, "address", masked(n.Address), "notification", n.Key,
		"template", n.Template, "conversation", n.ConversationID, "event", n.EventID)
	return receipt, nil
}

// Lookup implements Channel: what this process accepted is found; a key it never accepted was not sent.
func (s *Simulated) Lookup(_ context.Context, key string) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.sent[key]
	return r, ok, nil
}

// Sent is the number of notifications the channel accepted.
func (s *Simulated) Sent() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.sent)
}

// masked keeps the last characters of an address, at most three and never more than a third of it, so that a log line tells
// destinations apart without naming them.
func masked(address string) string {
	r := []rune(address)
	keep := min(3, len(r)/3)
	return strings.Repeat("*", len(r)-keep) + string(r[len(r)-keep:])
}
