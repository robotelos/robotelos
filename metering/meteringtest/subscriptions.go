// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package meteringtest

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/robotelos/robotelos/metering"
)

// Subscriptions implements metering.SubscriptionStore in memory with the rules of the metering service: one active subscription
// per customer, a change at the period end is scheduled, and a customer with a standalone entitlement cannot subscribe.
type Subscriptions struct {
	mu         sync.Mutex
	subs       map[string][]metering.Subscription
	standalone map[string]bool
	seq        int
	calls      int
	failSub    error
	lostAnswer error // the subscription is made, then the call fails: its outcome is unknown to the caller
	failRead   error
}

var _ metering.SubscriptionStore = (*Subscriptions)(nil)

// NewSubscriptions returns an empty store.
func NewSubscriptions() *Subscriptions {
	return &Subscriptions{subs: map[string][]metering.Subscription{}, standalone: map[string]bool{}}
}

// Calls is how many calls reached the store.
func (s *Subscriptions) Calls() int { s.mu.Lock(); defer s.mu.Unlock(); return s.calls }

// LoseSubscribeAnswer makes Subscribe create the subscription and then fail with err, as a timeout after the service accepted it.
func (s *Subscriptions) LoseSubscribeAnswer(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lostAnswer = err
}

// FailSubscribe makes Subscribe return err.
func (s *Subscriptions) FailSubscribe(err error) { s.mu.Lock(); defer s.mu.Unlock(); s.failSub = err }

// FailRead makes List return err.
func (s *Subscriptions) FailRead(err error) { s.mu.Lock(); defer s.mu.Unlock(); s.failRead = err }

func key(accountID string) string { return "acct:" + accountID }

// SetStandalone says whether the account has a standalone entitlement.
func (s *Subscriptions) SetStandalone(accountID string, on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.standalone[key(accountID)] = on
}

// Standalone reports whether the account has a standalone entitlement.
func (s *Subscriptions) Standalone(accountID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.standalone[key(accountID)]
}

// Current returns the active subscription of a customer, for tests.
func (s *Subscriptions) Current(_ context.Context, customerKey string) (metering.Subscription, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.subs[customerKey] {
		if x.Status == metering.SubscriptionActive {
			return x, true, nil
		}
	}
	return metering.Subscription{}, false, nil
}

func (s *Subscriptions) List(_ context.Context, customerKey string) ([]metering.Subscription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	if s.failRead != nil {
		return nil, s.failRead
	}
	return append([]metering.Subscription{}, s.subs[customerKey]...), nil
}

func (s *Subscriptions) next() string { s.seq++; return fmt.Sprintf("sub-%d", s.seq) }

func (s *Subscriptions) Subscribe(_ context.Context, customerKey, planKey string, version int) (metering.Subscription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	if s.failSub != nil {
		return metering.Subscription{}, s.failSub
	}
	if s.standalone[customerKey] {
		return metering.Subscription{}, metering.Errorf(metering.ErrConflict, "an entitlement exists for the feature")
	}
	if len(s.subs[customerKey]) > 0 {
		return metering.Subscription{}, metering.Errorf(metering.ErrConflict, "only one subscription at a time")
	}
	sub := metering.Subscription{ID: s.next(), PlanKey: planKey, PlanVersion: version, Status: metering.SubscriptionActive, ActiveFrom: time.Now()}
	s.subs[customerKey] = []metering.Subscription{sub}
	if s.lostAnswer != nil {
		err := s.lostAnswer
		s.lostAnswer = nil // once, as a real timeout is
		return metering.Subscription{}, err
	}
	return sub, nil
}

func (s *Subscriptions) find(id string) (string, int, bool) {
	for k, list := range s.subs {
		for i, x := range list {
			if x.ID == id {
				return k, i, true
			}
		}
	}
	return "", 0, false
}

func (s *Subscriptions) Change(_ context.Context, id, planKey string, version int, timing string) (metering.Subscription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	k, i, ok := s.find(id)
	if !ok {
		return metering.Subscription{}, metering.Errorf(metering.ErrNotFound, "no subscription %q", id)
	}
	n := metering.Subscription{ID: s.next(), PlanKey: planKey, PlanVersion: version, ActiveFrom: time.Now()}
	if timing == metering.TimingNow {
		n.Status = metering.SubscriptionActive
		s.subs[k] = []metering.Subscription{n}
		return n, nil
	}
	n.Status = metering.SubscriptionScheduled
	s.subs[k][i].ActiveTo = time.Now().Add(24 * time.Hour)
	s.subs[k] = append(s.subs[k], n)
	return n, nil
}

func (s *Subscriptions) Cancel(_ context.Context, id, timing string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	k, i, ok := s.find(id)
	if !ok {
		return metering.Errorf(metering.ErrNotFound, "no subscription %q", id)
	}
	if timing == metering.TimingNow {
		s.subs[k] = append(s.subs[k][:i], s.subs[k][i+1:]...)
		return nil
	}
	s.subs[k][i].ActiveTo = time.Now().Add(24 * time.Hour)
	return nil
}

func (s *Subscriptions) ReleaseStandalone(_ context.Context, customerKey string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	had := s.standalone[customerKey]
	delete(s.standalone, customerKey)
	return had, nil
}

func (s *Subscriptions) RestoreStandalone(_ context.Context, customerKey string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	if !strings.HasPrefix(customerKey, "acct:") {
		return metering.Errorf(metering.ErrInvalid, "not an account customer")
	}
	s.standalone[customerKey] = true
	return nil
}
