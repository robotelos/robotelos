// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"slices"
	"sync"
)

// metricsRecorder keeps what a Sweeper and a Leftovers tell their metrics.
type metricsRecorder struct {
	mu      sync.Mutex
	looks   []bool
	visits  []VisitOutcome
	removed []bool
}

func (m *metricsRecorder) Looked(ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.looks = append(m.looks, ok)
}

func (m *metricsRecorder) Visited(outcome VisitOutcome) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.visits = append(m.visits, outcome)
}

func (m *metricsRecorder) Removed(ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.removed = append(m.removed, ok)
}

// heard returns what was told so far: the looks, the visits and the removals.
func (m *metricsRecorder) heard() (looks []bool, visits []VisitOutcome, removed []bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.looks), slices.Clone(m.visits), slices.Clone(m.removed)
}

// count returns how many looks had this answer.
func (m *metricsRecorder) count(ok bool) (n int) {
	looks, _, _ := m.heard()
	for _, look := range looks {
		if look == ok {
			n++
		}
	}
	return n
}
