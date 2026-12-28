// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package app

import (
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/robotelos/robotelos/ims/internal/isc"
)

// metrics holds the counters and writes them in the text format of Prometheus. The labels of isc.Event are closed
// sets, so the number of counters is bounded.
type metrics struct {
	mu         sync.Mutex
	messages   map[isc.Event]uint64
	readErrors uint64
}

func newMetrics() *metrics { return &metrics{messages: map[isc.Event]uint64{}} }

// Message counts one handled packet.
func (m *metrics) Message(event isc.Event) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.messages[event]++
}

// ReadError counts one failed read.
func (m *metrics) ReadError() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.readErrors++
}

func (m *metrics) text() string {
	m.mu.Lock()
	messages, readErrors := maps.Clone(m.messages), m.readErrors
	m.mu.Unlock()
	lines := make([]string, 0, len(messages))
	for event, count := range messages {
		lines = append(lines, fmt.Sprintf("robotelos_ims_as_messages_total{result=%q,direction=%q,method=%q} %d\n",
			event.Result, event.Direction, event.Method, count))
	}
	slices.Sort(lines)
	return "# HELP robotelos_ims_as_messages_total SIP packets by result, direction and method.\n" +
		"# TYPE robotelos_ims_as_messages_total counter\n" + strings.Join(lines, "") +
		"# HELP robotelos_ims_as_read_errors_total Failed reads of the SIP socket.\n" +
		"# TYPE robotelos_ims_as_read_errors_total counter\n" +
		fmt.Sprintf("robotelos_ims_as_read_errors_total %d\n", readErrors)
}

func (m *metrics) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	_, _ = io.WriteString(w, m.text())
}
