// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package reportstore

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"sync"
	"time"
)

// Memory is a store in memory, for tests.
type Memory struct {
	now  func() time.Time
	mu   sync.Mutex
	data map[string][]byte
}

// NewMemory makes an empty store that stamps reports with now.
func NewMemory(now func() time.Time) *Memory {
	return &Memory{now: now, data: map[string][]byte{}}
}

// Put implements Store.
func (m *Memory) Put(ctx context.Context, k Key, report []byte) (Meta, error) {
	if err := ctx.Err(); err != nil {
		return Meta{}, fmt.Errorf("reportstore: put: %w", err)
	}
	meta, err := prepare(k, report, m.now)
	if err != nil {
		return Meta{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[meta.ID] = slices.Clone(report)
	return meta, nil
}

// Get implements Store.
func (m *Memory) Get(ctx context.Context, id string) ([]byte, Meta, error) {
	if err := ctx.Err(); err != nil {
		return nil, Meta{}, fmt.Errorf("reportstore: get: %w", err)
	}
	if _, _, _, err := parseID(id); err != nil {
		return nil, Meta{}, err
	}
	m.mu.Lock()
	body, ok := m.data[id]
	m.mu.Unlock()
	if !ok {
		return nil, Meta{}, ErrNotFound
	}
	meta, err := check(id, body)
	if err != nil {
		return nil, Meta{}, err
	}
	return slices.Clone(body), meta, nil
}

// List implements Store.
func (m *Memory) List(ctx context.Context, k Key) ([]Meta, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("reportstore: list: %w", err)
	}
	if err := k.Validate(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	var ids []string
	for id := range m.data {
		if len(id) > len(k.prefix()) && id[:len(k.prefix())] == k.prefix() {
			ids = append(ids, id)
		}
	}
	m.mu.Unlock()
	sort.Sort(sort.Reverse(sort.StringSlice(ids)))
	out := make([]Meta, 0, len(ids))
	for _, id := range ids {
		_, meta, err := m.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, meta)
	}
	return out, nil
}

// Latest implements Store.
func (m *Memory) Latest(ctx context.Context, k Key) (Meta, []byte, error) {
	return latest(ctx, m, k)
}

func latest(ctx context.Context, s Store, k Key) (Meta, []byte, error) {
	l, err := s.List(ctx, k)
	if err != nil {
		return Meta{}, nil, err
	}
	if len(l) == 0 {
		return Meta{}, nil, ErrNotFound
	}
	body, meta, err := s.Get(ctx, l[0].ID)
	return meta, body, err
}
