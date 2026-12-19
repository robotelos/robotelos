// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"sync"
)

// Mode says how a Cassette treats a model call.
type Mode int

const (
	// Live calls the model and records nothing.
	Live Mode = iota
	// Record calls the model and stores the answer.
	Record
	// Replay never calls the model: it answers from the recording, and a call with no
	// recording is an error. A recording made with another prompt, model or request is
	// a miss by construction, so a prompt change cannot pass on stale answers.
	Replay
)

// ErrNoRecording is returned in Replay mode when nothing was recorded for a request.
var ErrNoRecording = errors.New("evals: no recording for this request (the prompt, model or request changed: re-record)")

// Recording is one stored model interaction. It is stored at our model port, not at
// the HTTP layer, so no credential can end up in it.
type Recording struct {
	Key      string          `json:"key"`
	Task     string          `json:"task"`   // "narrator", "interpreter", ...
	Prompt   string          `json:"prompt"` // prompt id, version and hash
	Request  json.RawMessage `json:"request"`
	Response json.RawMessage `json:"response"`
}

// Cassette records or replays model calls, keyed by the prompt reference and a hash
// of the request. Exact matching is deliberate: it makes drift visible.
type Cassette struct {
	mu   sync.Mutex
	mode Mode
	path string
	byID map[string]Recording
}

// NewCassette opens a cassette. In Replay mode the file must exist.
func NewCassette(path string, mode Mode) (*Cassette, error) {
	c := &Cassette{mode: mode, path: path, byID: map[string]Recording{}}
	raw, err := os.ReadFile(path)
	switch {
	case err == nil:
		var rs []Recording
		if err := json.Unmarshal(raw, &rs); err != nil {
			return nil, fmt.Errorf("evals: read cassette %s: %w", path, err)
		}
		for _, r := range rs {
			c.byID[r.Key] = r
		}
	case errors.Is(err, os.ErrNotExist) && mode != Replay:
	default:
		return nil, fmt.Errorf("evals: open cassette %s: %w", path, err)
	}
	return c, nil
}

// Key is the identity of a request: task, prompt reference and request content.
func Key(task, prompt string, request any) (string, json.RawMessage, error) {
	raw, err := json.Marshal(request) // map keys are sorted, struct fields are in order
	if err != nil {
		return "", nil, fmt.Errorf("encode the request: %w", err)
	}
	sum := sha256.Sum256([]byte(task + "\x00" + prompt + "\x00" + string(raw)))
	return hex.EncodeToString(sum[:16]), raw, nil
}

// Do answers a request: from the recording in Replay mode, from live otherwise (and
// stores the answer in Record mode). Errors from live are never recorded.
func (c *Cassette) Do(task, prompt string, request any, live func() (json.RawMessage, error)) (json.RawMessage, error) {
	key, raw, err := Key(task, prompt, request)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.mode == Replay {
		r, ok := c.byID[key]
		if !ok {
			return nil, fmt.Errorf("%w: task %s, prompt %s", ErrNoRecording, task, prompt)
		}
		return r.Response, nil
	}
	resp, err := live()
	if err != nil {
		return nil, err
	}
	if c.mode == Record {
		c.byID[key] = Recording{Key: key, Task: task, Prompt: prompt, Request: raw, Response: resp}
	}
	return resp, nil
}

// Save writes the recordings, sorted by key so a re-recording gives a reviewable diff.
func (c *Cassette) Save() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	rs := make([]Recording, 0, len(c.byID))
	for _, r := range c.byID {
		rs = append(rs, r)
	}
	sort.Slice(rs, func(i, j int) bool { return rs[i].Key < rs[j].Key })
	raw, err := json.MarshalIndent(rs, "", "  ")
	if err != nil {
		return fmt.Errorf("encode the cassette: %w", err)
	}
	if err := os.WriteFile(c.path, append(raw, '\n'), 0o644); err != nil {
		return fmt.Errorf("write the cassette: %w", err)
	}
	return nil
}

// Len is the number of recordings.
func (c *Cassette) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.byID)
}
