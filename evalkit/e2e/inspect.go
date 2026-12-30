// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const (
	// inspectEvery is how long the runner waits between two reads of the state, and inspectLimit
	// how long it waits at most for the state to hold still: a run is finished a moment after the
	// last message, and a count read in that moment is not the end state.
	inspectEvery = 250 * time.Millisecond
	inspectLimit = 8 * time.Second
)

// fetchState reads the counts of a conversation from the inspection of the target, with the token
// of the run, until two reads in a row are the same. The counts become the state that the criteria
// "state_equals" are judged against.
func fetchState(ctx context.Context, base, token, conversation string) (map[string]string, error) {
	endpoint, err := url.JoinPath(base, "/v1/inspect/conversations/", url.PathEscape(conversation))
	if err != nil {
		return nil, fmt.Errorf("inspect: build the address: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, inspectLimit+10*time.Second)
	defer cancel()
	deadline := time.Now().Add(inspectLimit)
	var last map[string]string
	for {
		cur, err := readCounts(ctx, endpoint, token)
		if err != nil {
			return nil, err
		}
		if last != nil && maps.Equal(last, cur) || !time.Now().Before(deadline) {
			return cur, nil
		}
		last = cur
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("inspect: %w", ctx.Err())
		case <-time.After(inspectEvery):
		}
	}
}

func readCounts(ctx context.Context, endpoint, token string) (map[string]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("inspect: build the request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("inspect: ask the target: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("inspect: the target answered %d", resp.StatusCode)
	}
	var body struct {
		Counts map[string]int `json:"counts"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return nil, fmt.Errorf("inspect: read the answer: %w", err)
	}
	out := make(map[string]string, len(body.Counts))
	for k, v := range body.Counts {
		out[k] = strconv.Itoa(v)
	}
	return out, nil
}

// stateUser is the part of the scripted user that waits for a state.
type stateUser interface {
	SetState(map[string]int)
	StateHolds() bool
}

// awaitState reads the counts of the conversation until a branch that waits for a state has what it waits for, or until limit has passed or
// the run has less than a few seconds left. It leaves the last counts with the user; a state that never comes is not an error here: the
// branch does not fire, and a required branch that did not fire is a finding of the run.
func awaitState(ctx context.Context, base, token, conversation string, user stateUser, limit time.Duration) error {
	endpoint, err := url.JoinPath(base, "/v1/inspect/conversations/", url.PathEscape(conversation))
	if err != nil {
		return fmt.Errorf("inspect: build the address: %w", err)
	}
	deadline := time.Now().Add(limit)
	if end, ok := ctx.Deadline(); ok && end.Add(-stateReserve).Before(deadline) {
		deadline = end.Add(-stateReserve)
	}
	for {
		raw, err := readCounts(ctx, endpoint, token)
		if err != nil {
			return err
		}
		counts := make(map[string]int, len(raw))
		for k, v := range raw {
			if n, err := strconv.Atoi(v); err == nil {
				counts[k] = n
			}
		}
		user.SetState(counts)
		if user.StateHolds() || !time.Now().Before(deadline) {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("inspect: %w", ctx.Err())
		case <-time.After(inspectEvery):
		}
	}
}

// stateReserve is what a run keeps of its own time when it waits for a state: the stream that carries the replies lives as long as the run.
const stateReserve = 3 * time.Second

// workingKey is the count of the inspection that says what the system still has to do for the conversation without the person.
const workingKey = "runs_working"

// atRest is what a run with a simulated user waits for before it asks the user: the inspection reports nothing at work, and the
// quiet period has passed since the last message of the agent and the last time work was seen. It waits through awaitState.
type atRest struct {
	// drain takes the messages of the agent that have arrived, and says whether there was one.
	drain   func() bool
	quiet   time.Duration
	since   time.Time // when something last happened
	working int
	// missing says that the inspection does not report the work, so that rest can never be known; rested that it was reached.
	missing, rested bool
}

func (r *atRest) SetState(counts map[string]int) {
	n, ok := counts[workingKey]
	r.working, r.missing = n, !ok
}

func (r *atRest) StateHolds() bool {
	if r.drain() || r.working > 0 {
		r.since = time.Now()
	}
	r.rested = !r.missing && r.working == 0 && time.Since(r.since) >= r.quiet
	return r.missing || r.rested
}

// drain takes every message that is waiting, without waiting for one, and says whether there was one.
func drain(in <-chan string, take func(string)) bool {
	got := false
	for {
		select {
		case m, ok := <-in:
			if !ok {
				return got
			}
			take(m)
			got = true
		default:
			return got
		}
	}
}
