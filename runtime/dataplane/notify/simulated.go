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
// evidence a provider with idempotency keys would give. It stands in for the real channels until the channel harmonisation layer exists
// (robotelos/robotelos#862), so that everything before the provider (planning, gates, read state, retries) runs for real. It is for
// local and dev environments: a person whose notification it accepts was not told anything.
type Simulated struct {
	// Name is the channel it stands in for, as destinations name it (for example "push" or "whatsapp").
	Name string
	// Log receives one line per accepted notification; nil uses slog.Default.
	Log *slog.Logger

	mu   sync.Mutex
	sent map[string]string // key → receipt
}

// Send implements Channel. It accepts the notification once per key: a second send of the same key returns the first receipt, as a
// provider that honours idempotency keys does.
func (s *Simulated) Send(ctx context.Context, n Notification) (string, error) {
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

// masked keeps the last three characters of an address, so that a log line tells destinations apart without naming them.
func masked(address string) string {
	if len(address) <= 3 {
		return strings.Repeat("*", len(address))
	}
	return strings.Repeat("*", len(address)-3) + address[len(address)-3:]
}
