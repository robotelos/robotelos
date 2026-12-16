// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"
)

// MinWindow is the shortest window a run is judged over. A shorter run is padded with idle time,
// so that a rate has several exports to go by.
const MinWindow = time.Minute

// Window is the time a judged run is asked about.
type Window struct {
	Start    time.Time     `json:"start"`       // the start of the load
	End      time.Time     `json:"end"`         // the start plus the measured time, at least MinWindow
	Evaluate time.Time     `json:"evaluate_at"` // the time of the instant queries
	Range    time.Duration `json:"range_ns"`    // the range of the queries, whole seconds
}

// NewWindow is the window of a load that began at start and took measured. export is how long a
// metric may need to arrive. The queries are asked one export interval after the end and look
// back over the window and two export intervals, so they begin one before the start. The caller
// keeps the target quiet around the window.
func NewWindow(start time.Time, measured, export time.Duration) Window {
	length := max(measured, MinWindow)
	end := start.Add(length)
	return Window{
		Start: start, End: end, Evaluate: end.Add(export),
		Range: (length + 2*export + time.Second - 1).Truncate(time.Second),
	}
}

// ReadBaseline reads the baseline of the mock agent, <dir>/baselines/<env>/<suite>/<case>.json.
func ReadBaseline(dir, env, suite, caseName string) (*Baseline, error) {
	return ReadBaselineOf(dir, BaselineID{Environment: env, Suite: suite, Case: caseName, Agent: MockAgent})
}

// ReadBaselineOf reads the baseline of id, <dir>/baselines/<env>/<suite>[/<agent>]/<case>.json
// with the agent segment for an agent other than the mock. Without the file there is no baseline
// and no error. Every part must be usable as one path segment.
func ReadBaselineOf(dir string, id BaselineID) (*Baseline, error) {
	path, err := baselinePath(dir, id)
	if err != nil {
		return nil, fmt.Errorf("read baseline: %w", err)
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read baseline: %w", err)
	}
	var b Baseline
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&b); err != nil {
		return nil, fmt.Errorf("read baseline %s: %w", path, err)
	}
	return &b, nil
}
